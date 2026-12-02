// Package exporttailoring is the query behind GET /api/v1/tailorings/{id}/export: the tailored CV
// as a PDF (printed by Gotenberg from the preview's HTML) or a DOCX, named
// "<name> - <company> - <listing title>.<ext>".
package exporttailoring

import (
	"bytes"
	"context"
	"errors"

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
	Options cvdoc.RenderOptions
}

// Handler answers exportTailoring.
type Handler struct {
	query cqrs.Handler[Input, cvdoc.File]
}

// New returns the handler.
func New(s store.Store, r rendering.Renderer) *Handler {
	return &Handler{query: cqrs.Query("tailoring.export_tailoring", func(ctx context.Context, in Input) (cvdoc.File, error) {
		t, err := s.Tailoring(ctx, in.OwnerID, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return cvdoc.File{}, apierrors.TailoringNotFound.Err()
		}
		if err != nil {
			return cvdoc.File{}, err
		}
		return r.Export(ctx, t, in.Format, in.Options)
	})}
}

// Handle implements the exportTailoring operation.
func (h *Handler) Handle(ctx context.Context, req api.ExportTailoringRequestObject) (api.ExportTailoringResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID, ID: req.Id, Format: rendering.Format(req.Params.Format)}
	if req.Params.Template != nil {
		in.Options.Template = *req.Params.Template
	}
	if req.Params.Accent != nil {
		in.Options.Accent = *req.Params.Accent
	}
	f, err := h.query(ctx, in)
	if err != nil {
		return nil, err
	}
	disposition := cvdoc.ContentDisposition(f.Filename)
	headers := api.ExportTailoring200ResponseHeaders{ContentDisposition: &disposition}
	if in.Format == rendering.DOCX {
		return api.ExportTailoring200ApplicationvndOpenxmlformatsOfficedocumentWordprocessingmlDocumentResponse{
			Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)), Headers: headers}, nil
	}
	return api.ExportTailoring200ApplicationpdfResponse{Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)), Headers: headers}, nil
}
