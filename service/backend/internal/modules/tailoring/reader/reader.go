// Package reader implements the tailoring module's query contract (contracts.Tailoring) for the
// other modules: autofill attaches the listing's tailored CV and its cover letter (D-15).
package reader

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/rendering"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Reader is the tailoring module's side of contracts.Tailoring.
type Reader struct {
	current cqrs.Handler[key, contracts.TailoredCV]
	pdf     cqrs.Handler[key, cvdoc.File]
	letter  cqrs.Handler[key, cvdoc.File]
}

type key struct{ owner, id uuid.UUID }

var _ contracts.Tailoring = (*Reader)(nil)

// New returns the reader; clock dates the cover letters it renders.
func New(s store.Store, r rendering.Renderer, clock func() time.Time) *Reader {
	return &Reader{
		current: cqrs.Query("tailoring.contract_current_tailoring", func(ctx context.Context, k key) (contracts.TailoredCV, error) {
			t, err := s.LatestReady(ctx, k.owner, k.id)
			if errors.Is(err, store.ErrNotFound) {
				return contracts.TailoredCV{}, contracts.ErrNoTailoring
			}
			if err != nil {
				return contracts.TailoredCV{}, err
			}
			out := contracts.TailoredCV{ID: t.ID, ListingID: t.ListingID, Document: *t.Document, Language: t.Language,
				Revision: t.Revision, UpdatedAt: t.UpdatedAt}
			letter, err := s.CoverLetter(ctx, k.owner, t.ID)
			switch {
			case errors.Is(err, store.ErrNotFound):
			case err != nil:
				return contracts.TailoredCV{}, err
			case letter.Content != nil:
				out.CoverLetter = &contracts.TailoredCoverLetter{Language: letter.Language, Revision: letter.Revision,
					UpdatedAt: letter.UpdatedAt, Filename: rendering.LetterFilename(*t.Document, t, letter.Language, rendering.PDF)}
			}
			return out, nil
		}),
		pdf: cqrs.Query("tailoring.contract_export_pdf", func(ctx context.Context, k key) (cvdoc.File, error) {
			t, err := readyTailoring(ctx, s, k)
			if err != nil {
				return cvdoc.File{}, err
			}
			return r.Export(ctx, t, rendering.PDF, cvdoc.RenderOptions{})
		}),
		letter: cqrs.Query("tailoring.contract_export_cover_letter_pdf", func(ctx context.Context, k key) (cvdoc.File, error) {
			t, err := readyTailoring(ctx, s, k)
			if err != nil {
				return cvdoc.File{}, err
			}
			letter, err := s.CoverLetter(ctx, k.owner, t.ID)
			if errors.Is(err, store.ErrNotFound) || (err == nil && letter.Content == nil) {
				return cvdoc.File{}, contracts.ErrNoCoverLetter
			}
			if err != nil {
				return cvdoc.File{}, err
			}
			return r.Letter(ctx, t, letter, rendering.PDF, clock().UTC().Format(time.DateOnly))
		}),
	}
}

// readyTailoring is one of the owner's tailorings when it is ready, else ErrNoTailoring.
func readyTailoring(ctx context.Context, s store.Store, k key) (domain.Tailoring, error) {
	t, err := s.Tailoring(ctx, k.owner, k.id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (t.Status != domain.StatusReady || t.Document == nil)) {
		return domain.Tailoring{}, contracts.ErrNoTailoring
	}
	return t, err
}

// CurrentTailoring implements contracts.Tailoring.
func (r *Reader) CurrentTailoring(ctx context.Context, ownerID, listingID uuid.UUID) (contracts.TailoredCV, error) {
	return r.current(ctx, key{owner: ownerID, id: listingID})
}

// ExportPDF implements contracts.Tailoring.
func (r *Reader) ExportPDF(ctx context.Context, ownerID, tailoringID uuid.UUID) (cvdoc.File, error) {
	return r.pdf(ctx, key{owner: ownerID, id: tailoringID})
}

// ExportCoverLetterPDF implements contracts.Tailoring.
func (r *Reader) ExportCoverLetterPDF(ctx context.Context, ownerID, tailoringID uuid.UUID) (cvdoc.File, error) {
	return r.letter(ctx, key{owner: ownerID, id: tailoringID})
}
