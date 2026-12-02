// Package exportcoverletter is the query behind GET /api/v1/tailorings/{id}/cover-letter/export:
// the cover letter in the tailored CV's styling, as a PDF or a DOCX named
// "<name> - <company> - <listing title> - <Cover letter>.<ext>", dated today.
package exportcoverletter

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/rendering"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
	Format  rendering.Format
}

// Handler answers exportCoverLetter.
type Handler struct {
	query cqrs.Handler[Input, cvdoc.File]
}

// New returns the handler.
func New(s store.Store, r rendering.Renderer, clock func() time.Time) *Handler {
	return &Handler{query: cqrs.Query("tailoring.export_cover_letter", func(ctx context.Context, in Input) (cvdoc.File, error) {
		t, err := s.Tailoring(ctx, in.OwnerID, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return cvdoc.File{}, apierrors.TailoringNotFound.Err()
		}
		if err != nil {
			return cvdoc.File{}, err
		}
		if _, err := rendering.Ready(t); err != nil {
			return cvdoc.File{}, err
		}
		letter, err := s.CoverLetter(ctx, in.OwnerID, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return cvdoc.File{}, apierrors.CoverLetterNotReady.Err()
		}
		if err != nil {
			return cvdoc.File{}, err
		}
		return r.Letter(ctx, t, letter, in.Format, clock().UTC().Format(time.DateOnly))
	})}
}

// Handle implements the exportCoverLetter operation.
func (h *Handler) Handle(ctx context.Context, req api.ExportCoverLetterRequestObject) (api.ExportCoverLetterResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID, ID: req.Id, Format: rendering.Format(req.Params.Format)}
	f, err := h.query(ctx, in)
	if err != nil {
		return nil, err
	}
	disposition := cvdoc.ContentDisposition(f.Filename)
	headers := api.ExportCoverLetter200ResponseHeaders{ContentDisposition: &disposition}
	if in.Format == rendering.DOCX {
		return api.ExportCoverLetter200ApplicationvndOpenxmlformatsOfficedocumentWordprocessingmlDocumentResponse{
			Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)), Headers: headers}, nil
	}
	return api.ExportCoverLetter200ApplicationpdfResponse{Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)), Headers: headers}, nil
}
