// Package previewtailoring is the query behind GET /api/v1/tailorings/{id}/preview: the tailored
// CV as the renderer's self-contained HTML page, for the web app's sandboxed srcdoc frame, with
// its own strict Content-Security-Policy (as the main CV's preview).
package previewtailoring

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
	Options cvdoc.RenderOptions
}

// Handler answers previewTailoring.
type Handler struct {
	query cqrs.Handler[Input, []byte]
}

// New returns the handler.
func New(s store.Store, r rendering.Renderer) *Handler {
	return &Handler{query: cqrs.Query("tailoring.preview_tailoring", func(ctx context.Context, in Input) ([]byte, error) {
		t, err := s.Tailoring(ctx, in.OwnerID, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, apierrors.TailoringNotFound.Err()
		}
		if err != nil {
			return nil, err
		}
		return r.HTML(ctx, t, in.Options)
	})}
}

// Handle implements the previewTailoring operation.
func (h *Handler) Handle(ctx context.Context, req api.PreviewTailoringRequestObject) (api.PreviewTailoringResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID, ID: req.Id}
	if req.Params.Template != nil {
		in.Options.Template = *req.Params.Template
	}
	if req.Params.Accent != nil {
		in.Options.Accent = *req.Params.Accent
	}
	html, err := h.query(ctx, in)
	if err != nil {
		return nil, err
	}
	csp, noStore := rendering.ContentSecurityPolicy, "no-store"
	return api.PreviewTailoring200TexthtmlResponse{
		Body: bytes.NewReader(html), ContentLength: int64(len(html)),
		Headers: api.PreviewTailoring200ResponseHeaders{ContentSecurityPolicy: &csp, CacheControl: &noStore},
	}, nil
}
