// Package processimport is the background command that turns a pending CV import (a PDF or DOCX)
// into a draft: it claims the oldest pending import (a lease, so two workers or two instances never
// work on one), reads the stored file's text again, asks the AI to structure it
// (importing.Structure, with the check against the text) and stores the draft with its flags, or
// the reason it failed. Safe to run twice and alongside another instance: the claim skips locked
// rows, and the result is written only while the claim is still this worker's and the import is
// still pending (a discarded one stays discarded). An import claimed MaxAttempts times fails.
// Audited as candidate.cv.import.process (no actor: the service did it).
package processimport

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/importing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// processTimeout bounds one import's work (the AI call with its retries), below the lease.
const processTimeout = 4 * time.Minute

// Deps are what the command needs.
type Deps struct {
	Store   store.Store
	Blobs   blobstore.Store
	AI      ai.Client
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
	Logger  *zap.Logger
}

// Processor processes pending imports.
type Processor struct {
	d    Deps
	next cqrs.Handler[struct{}, bool]
}

// New returns the processor.
func New(d Deps) *Processor {
	if d.Logger == nil {
		d.Logger = zap.NewNop()
	}
	p := &Processor{d: d}
	p.next = cqrs.Command("candidate.process_import", func(ctx context.Context, _ struct{}) (bool, error) { return p.step(ctx) })
	return p
}

// Next processes the oldest pending import; false when there was none to claim.
func (p *Processor) Next(ctx context.Context) (bool, error) { return p.next(ctx, struct{}{}) }

// Run processes pending imports until none is left (or ctx ends).
func (p *Processor) Run(ctx context.Context) error {
	for {
		ok, err := p.Next(ctx)
		if err != nil || !ok {
			return err
		}
	}
}

type result struct {
	draft cvdoc.Document
	flags []domain.Flag
	stats domain.TextStats
	// failure is the catalogue name of why it failed ("" on success).
	failure string
}

func (p *Processor) step(ctx context.Context) (bool, error) {
	now := domain.Now(p.d.Clock)
	var claimed domain.Import
	err := p.d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		claimed, err = tx.ClaimImport(ctx, now, now.Add(domain.Lease))
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	res := result{failure: apierrors.Internal.Name}
	if claimed.Attempts <= domain.MaxAttempts {
		res = p.process(ctx, claimed)
	}
	if ctx.Err() != nil {
		p.release(claimed)
		return false, ctx.Err()
	}
	return true, p.finish(ctx, claimed, res)
}

// process reads the file and asks the AI.
func (p *Processor) process(ctx context.Context, imp domain.Import) result {
	ctx, cancel := context.WithTimeout(ctx, processTimeout)
	defer cancel()
	blob, err := p.d.Blobs.Open(ctx, imp.BlobKey)
	if err != nil {
		p.d.Logger.Warn("the file of a pending import cannot be read", zap.String("import_id", imp.ID.String()), zap.Error(err))
		return result{failure: apierrors.CvImportUnreadable.Name}
	}
	data, err := io.ReadAll(io.LimitReader(blob, domain.MaxImportBytes+1))
	_ = blob.Close()
	if err != nil {
		return result{failure: apierrors.CvImportUnreadable.Name}
	}
	var text importing.Text
	switch imp.Format {
	case domain.FormatPDF:
		text, err = importing.ExtractPDF(ctx, data)
	case domain.FormatDOCX:
		text, err = importing.ExtractDOCX(data)
	default:
		err = importing.ErrUnsupported
	}
	switch {
	case errors.Is(err, importing.ErrNoText):
		return result{failure: apierrors.CvImportNoText.Name}
	case err != nil:
		return result{failure: apierrors.CvImportUnreadable.Name}
	}
	doc, flags, err := importing.Structure(ctx, p.d.AI, text, p.d.NewID)
	if err != nil {
		if entry, ok := ai.Code(err); ok {
			return result{failure: entry.Name}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return result{failure: apierrors.AITimeout.Name}
		}
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			return result{failure: apierrors.Internal.Name} // the service is stopping: step gives the claim back
		}
		p.d.Logger.Error("structuring an import failed", zap.String("import_id", imp.ID.String()), zap.Error(err))
		return result{failure: apierrors.Internal.Name}
	}
	return result{draft: doc, flags: flags, stats: text.Stats()}
}

// finish stores the result while the claim is still this worker's and the import still pending.
func (p *Processor) finish(ctx context.Context, claimed domain.Import, res result) error {
	written := false
	var final domain.Import
	err := p.d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.ImportForUpdate(ctx, claimed.OwnerID, claimed.ID)
		if err != nil {
			return err
		}
		if cur.Status != domain.ImportPending || !sameTime(cur.LeaseUntil, claimed.LeaseUntil) {
			return nil
		}
		now := domain.Now(p.d.Clock)
		cur.LeaseUntil, cur.CompletedAt = nil, &now
		if res.failure != "" {
			cur.Status, cur.Error = domain.ImportFailed, res.failure
		} else {
			draft, stats := res.draft, res.stats
			cur.Status, cur.Draft, cur.Flags, cur.TextStats = domain.ImportReady, &draft, res.flags, &stats
		}
		if err := tx.UpdateImport(ctx, cur); err != nil {
			return err
		}
		written, final = true, cur
		return tx.Audit(ctx, audit.Entry{
			Action: store.ActionImportProcess, TargetType: store.TargetImport, TargetID: cur.ID.String(),
			Before: map[string]any{"status": string(domain.ImportPending)},
			After:  map[string]any{"status": string(cur.Status), "error": cur.Error, "flags": len(cur.Flags), "attempts": cur.Attempts},
		})
	})
	if err != nil || !written {
		return err
	}
	p.d.Metrics.Import(ctx, string(final.Format), string(final.Status))
	for _, f := range final.Flags {
		p.d.Metrics.ImportFlag(ctx, string(f.Code))
	}
	if final.Status == domain.ImportFailed {
		p.d.Logger.Warn("a CV import failed", zap.String("import_id", final.ID.String()), zap.String("reason", final.Error))
	}
	return nil
}

// release gives a claim back when the service stops mid-way, so the next start takes it at once
// and the attempt does not count.
func (p *Processor) release(claimed domain.Import) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := p.d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.ImportForUpdate(ctx, claimed.OwnerID, claimed.ID)
		if err != nil {
			return err
		}
		if cur.Status != domain.ImportPending || !sameTime(cur.LeaseUntil, claimed.LeaseUntil) {
			return nil
		}
		cur.LeaseUntil = nil
		cur.Attempts--
		return tx.UpdateImport(ctx, cur)
	})
	if err != nil {
		p.d.Logger.Warn("could not give back the claim of an import", zap.String("import_id", claimed.ID.String()), zap.Error(err))
	}
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
