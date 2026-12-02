// Package exportcv is the query behind GET /api/v1/cv/export: the saved main CV (the sample
// while none is saved) as a PDF (printed by Gotenberg from the preview's HTML) or a DOCX, as a
// download named "<name> - CV.<ext>".
package exportcv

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

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	Format  api.CvExportFormat
	Options cvdoc.RenderOptions
}

// Handler answers exportMainCv.
type Handler struct {
	query cqrs.Handler[Input, cvdoc.File]
}

// New returns the handler.
func New(src cvsource.Source, renderer *cvdoc.Renderer) *Handler {
	return &Handler{query: cqrs.Query("candidate.export_cv", func(ctx context.Context, in Input) (cvdoc.File, error) {
		cur, err := src.Current(ctx, in.OwnerID)
		if err != nil {
			return cvdoc.File{}, err
		}
		in.Options.Photo, err = src.PhotoToRender(ctx, in.OwnerID, cur.Document)
		if err != nil {
			return cvdoc.File{}, err
		}
		switch in.Format {
		case api.Pdf:
			return renderer.PDF(ctx, cur.Document, in.Options)
		case api.Docx:
			return renderer.DOCX(ctx, cur.Document, in.Options)
		}
		return cvdoc.File{}, apierrors.Validation(apierrors.FieldError{Location: "query", Field: "format", Reason: "must be pdf or docx"})
	})}
}

// Handle implements the exportMainCv operation.
func (h *Handler) Handle(ctx context.Context, req api.ExportMainCvRequestObject) (api.ExportMainCvResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID, Format: req.Params.Format}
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
	headers := api.ExportMainCv200ResponseHeaders{ContentDisposition: &disposition}
	if in.Format == api.Docx {
		return api.ExportMainCv200ApplicationvndOpenxmlformatsOfficedocumentWordprocessingmlDocumentResponse{
			Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)), Headers: headers}, nil
	}
	return api.ExportMainCv200ApplicationpdfResponse{Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)), Headers: headers}, nil
}
