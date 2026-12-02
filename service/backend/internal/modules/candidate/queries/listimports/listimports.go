// Package listimports is the query behind GET /api/v1/cv/imports: the owner's CV imports, newest
// first, paged by cursor.
package listimports

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	Page    paging.Request
}

// Output is one page.
type Output struct {
	Items      []domain.ImportSummary
	NextCursor *string
}

// Handler answers listCvImports.
type Handler struct {
	query cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("candidate.list_imports", func(ctx context.Context, in Input) (Output, error) {
		rows, err := s.ListImports(ctx, in.OwnerID, in.Page.Before, in.Page.Limit+1)
		if err != nil {
			return Output{}, err
		}
		items, next := paging.Page(rows, in.Page.Limit, func(r domain.ImportSummary) paging.Cursor {
			return paging.Cursor{Time: r.CreatedAt, ID: r.ID}
		})
		return Output{Items: items, NextCursor: next}, nil
	})}
}

// Handle implements the listCvImports operation.
func (h *Handler) Handle(ctx context.Context, req api.ListCvImportsRequestObject) (api.ListCvImportsResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	page, err := paging.Parse(req.Params.Limit, req.Params.Before)
	if err != nil {
		return nil, err
	}
	out, err := h.query(ctx, Input{OwnerID: ownerID, Page: page})
	if err != nil {
		return nil, err
	}
	items := make([]api.CvImportSummary, 0, len(out.Items))
	for _, r := range out.Items {
		items = append(items, api.CvImportSummary{Id: r.ID, Format: api.CvImportFormat(r.Format), FileName: r.FileName,
			Status: api.CvImportStatus(r.Status), Flags: int32(r.Flags), CreatedAt: r.CreatedAt}) //nolint:gosec // a flag count fits
	}
	return api.ListCvImports200JSONResponse{Items: items, NextCursor: out.NextCursor}, nil
}
