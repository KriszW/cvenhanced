// Package previewcv is the query behind GET /api/v1/cv/preview: the saved main CV (the sample
// while none is saved) as the renderer's self-contained HTML page, which the web app shows in a
// sandboxed srcdoc frame. The answer carries its own strict Content-Security-Policy, so the page
// opened on its own can run nothing and load nothing either.
package previewcv

import (
	"bytes"
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/cvsource"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// ContentSecurityPolicy of the preview: inline styles, data: fonts and images, nothing else.
const ContentSecurityPolicy = "default-src 'none'; style-src 'unsafe-inline'; font-src data:; img-src data:; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'; sandbox"

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	Options cvdoc.RenderOptions
}

// Handler answers previewMainCv.
type Handler struct {
	query cqrs.Handler[Input, []byte]
}

// New returns the handler.
func New(src cvsource.Source, renderer *cvdoc.Renderer) *Handler {
	return &Handler{query: cqrs.Query("candidate.preview_cv", func(ctx context.Context, in Input) ([]byte, error) {
		cur, err := src.Current(ctx, in.OwnerID)
		if err != nil {
			return nil, err
		}
		in.Options.Photo, err = src.PhotoToRender(ctx, in.OwnerID, cur.Document)
		if err != nil {
			return nil, err
		}
		rendered, err := renderer.HTML(ctx, cur.Document, in.Options)
		if err != nil {
			return nil, err
		}
		return rendered.HTML, nil
	})}
}

// Handle implements the previewMainCv operation.
func (h *Handler) Handle(ctx context.Context, req api.PreviewMainCvRequestObject) (api.PreviewMainCvResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID}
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
	csp, noStore := ContentSecurityPolicy, "no-store"
	return api.PreviewMainCv200TexthtmlResponse{
		Body:          bytes.NewReader(html),
		ContentLength: int64(len(html)),
		Headers:       api.PreviewMainCv200ResponseHeaders{ContentSecurityPolicy: &csp, CacheControl: &noStore},
	}, nil
}
