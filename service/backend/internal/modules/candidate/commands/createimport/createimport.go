// Package createimport is the command behind POST /api/v1/cv/imports: a CV file is uploaded (D-06).
// Its type is read from the content; a JSON Resume is mapped to a draft at once (no AI); a PDF or
// DOCX has its text extracted here, so a damaged file or one without text (a scan) is refused at
// once, and is then structured by the AI in the background (processimport): the import is pending.
// Without an AI provider a PDF or DOCX is refused (AI_NOT_CONFIGURED) and nothing is stored. The
// file goes to the blob store for 7 days (deleteimportfiles), the import row stays. Audited as
// candidate.cv.import.create (format, size and status, never the file's name or content).
package createimport

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/importing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// FormField is the multipart field that carries the file.
const FormField = "file"

// extractTimeout bounds reading the text of an upload.
const extractTimeout = 30 * time.Second

// maxFileName is the longest file name kept.
const maxFileName = 200

// Input is the command's input.
type Input struct {
	OwnerID  uuid.UUID
	FileName string
	Data     []byte
}

// Deps are what the command needs.
type Deps struct {
	Store   store.Store
	Blobs   blobstore.Store
	AI      ai.Client
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
	Logger  *zap.Logger
	// Kick wakes the background worker after a pending import is stored.
	Kick func()
}

// Handler answers createCvImport.
type Handler struct {
	command cqrs.Handler[Input, domain.Import]
	kick    func()
}

// New returns the handler.
func New(d Deps) *Handler {
	logger := d.Logger
	if logger == nil {
		logger = zap.NewNop()
	}
	kick := d.Kick
	if kick == nil {
		kick = func() {}
	}
	return &Handler{kick: kick, command: cqrs.Command("candidate.create_import", func(ctx context.Context, in Input) (domain.Import, error) {
		if len(in.Data) > domain.MaxImportBytes {
			d.Metrics.Import(ctx, "unknown", "too_large")
			return domain.Import{}, apierrors.CvImportTooLarge.WithDetails(map[string]any{"max_bytes": domain.MaxImportBytes})
		}
		format, err := importing.Detect(in.Data)
		if err != nil {
			d.Metrics.Import(ctx, "unknown", "unsupported")
			return domain.Import{}, apierrors.CvImportUnsupported.Err()
		}
		now := domain.Now(d.Clock)
		imp := domain.Import{ID: d.NewID(), OwnerID: in.OwnerID, Format: format, FileName: in.FileName, FileSize: len(in.Data),
			Status: domain.ImportPending, Flags: []domain.Flag{}, CreatedAt: now}
		imp.BlobKey = domain.ImportBlobKey(in.OwnerID, imp.ID)
		if err := read(ctx, d, &imp, in.Data); err != nil {
			return domain.Import{}, err
		}

		// The file first: a record never names a missing file. A failed transaction removes it again.
		if err := d.Blobs.Put(ctx, imp.BlobKey, bytes.NewReader(in.Data)); err != nil {
			return domain.Import{}, err
		}
		err = d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if err := tx.InsertImport(ctx, imp); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionImportCreate, TargetType: store.TargetImport, TargetID: imp.ID.String(),
				After: map[string]any{"format": string(imp.Format), "bytes": imp.FileSize, "status": string(imp.Status), "flags": len(imp.Flags)},
			})
		})
		if err != nil {
			if derr := d.Blobs.Delete(context.WithoutCancel(ctx), imp.BlobKey); derr != nil {
				logger.Warn("could not remove the file of an import that was not saved", zap.String("blob_key", imp.BlobKey), zap.Error(derr))
			}
			return domain.Import{}, err
		}
		d.Metrics.Import(ctx, string(imp.Format), string(imp.Status))
		for _, f := range imp.Flags {
			d.Metrics.ImportFlag(ctx, string(f.Code))
		}
		return imp, nil
	})}
}

// read checks the upload before anything is stored: a JSON Resume becomes the draft (ready), the
// text of a PDF or DOCX is read once to refuse a damaged file or one without text, and an AI
// provider must be there to structure it.
func read(ctx context.Context, d Deps, imp *domain.Import, data []byte) error {
	format := string(imp.Format)
	if imp.Format == domain.FormatJSONResume {
		doc, flags, err := importing.FromJSONResume(data, d.NewID)
		if err != nil {
			d.Metrics.Import(ctx, format, "unreadable")
			return apierrors.CvImportUnreadable.Err()
		}
		imp.Status, imp.Draft, imp.Flags = domain.ImportReady, &doc, flags
		at := imp.CreatedAt
		imp.CompletedAt = &at
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, extractTimeout)
	defer cancel()
	var text importing.Text
	var err error
	if imp.Format == domain.FormatPDF {
		text, err = importing.ExtractPDF(ctx, data)
	} else {
		text, err = importing.ExtractDOCX(data)
	}
	switch {
	case errors.Is(err, importing.ErrNoText):
		d.Metrics.Import(ctx, format, "no_text")
		return apierrors.CvImportNoText.Err()
	case err != nil:
		d.Metrics.Import(ctx, format, "unreadable")
		return apierrors.CvImportUnreadable.Err()
	}
	if !d.AI.Configured() {
		d.Metrics.Import(ctx, format, "not_configured")
		return apierrors.AINotConfigured.Err()
	}
	stats := text.Stats()
	imp.TextStats = &stats
	return nil
}

// Handle implements the createCvImport operation: it reads the "file" part, at most one byte over
// the limit, and wakes the worker for a pending import.
func (h *Handler) Handle(ctx context.Context, req api.CreateCvImportRequestObject) (api.CreateCvImportResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	var (
		data []byte
		name string
	)
	if req.Body != nil {
		for {
			part, err := req.Body.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "the form could not be read"})
			}
			if part.FormName() != FormField {
				_ = part.Close()
				continue
			}
			name = part.FileName()
			data, err = io.ReadAll(io.LimitReader(part, domain.MaxImportBytes+1))
			_ = part.Close()
			if err != nil {
				return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/" + FormField, Reason: "the file could not be read"})
			}
			break
		}
	}
	if data == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/" + FormField, Reason: "a file is required"})
	}
	imp, err := h.command(ctx, Input{OwnerID: ownerID, FileName: CleanFileName(name), Data: data})
	if err != nil {
		return nil, err
	}
	if imp.Status == domain.ImportPending {
		h.kick()
	}
	return api.CreateCvImport202JSONResponse(apimap.Import(imp, nil)), nil
}

// CleanFileName keeps a file name for display: control characters out, at most 200 characters,
// "upload" when there is none.
func CleanFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if utf8.RuneCountInString(name) > maxFileName {
		name = string([]rune(name)[:maxFileName])
	}
	if name == "" {
		return "upload"
	}
	return name
}
