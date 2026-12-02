// Package listtemplates is the query behind GET /api/v1/cv/templates: the CV templates (D-08) in
// display order, with the message keys of their names and descriptions, and the accent names.
package listtemplates

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// Handler answers listCvTemplates.
type Handler struct {
	query cqrs.Handler[struct{}, api.CvTemplateList]
}

// columns per template.
var columns = map[cvdoc.TemplateID]int32{cvdoc.TemplateModernTwoColumn: 2}

// New returns the handler.
func New() *Handler {
	return &Handler{query: cqrs.Query("candidate.list_templates", func(context.Context, struct{}) (api.CvTemplateList, error) {
		out := api.CvTemplateList{Items: []api.CvTemplate{}, Accents: append([]cvdoc.Accent(nil), cvdoc.Accents...)}
		for _, id := range cvdoc.Templates {
			cols := columns[id]
			if cols == 0 {
				cols = 1
			}
			out.Items = append(out.Items, api.CvTemplate{
				Id: id, NameKey: "templates." + string(id) + ".name", DescriptionKey: "templates." + string(id) + ".description",
				Columns: cols, SupportsPhoto: true,
			})
		}
		return out, nil
	})}
}

// Handle implements the listCvTemplates operation.
func (h *Handler) Handle(ctx context.Context, _ api.ListCvTemplatesRequestObject) (api.ListCvTemplatesResponseObject, error) {
	if _, ok := domain.OwnerIDFrom(ctx); !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.query(ctx, struct{}{})
	if err != nil {
		return nil, err
	}
	return api.ListCvTemplates200JSONResponse(out), nil
}
