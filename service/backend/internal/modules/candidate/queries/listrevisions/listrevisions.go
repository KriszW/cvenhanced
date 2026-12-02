// Package listrevisions is the query behind GET /api/v1/cv/revisions: the earlier versions of the
// main CV, most recently replaced first, paged by cursor.
package listrevisions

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
	Items      []domain.RevisionSummary
	NextCursor *string
}

// Handler answers listCvRevisions.
type Handler struct {
	query cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("candidate.list_revisions", func(ctx context.Context, in Input) (Output, error) {
		rows, err := s.ListRevisions(ctx, in.OwnerID, in.Page.Before, in.Page.Limit+1)
		if err != nil {
			return Output{}, err
		}
		items, next := paging.Page(rows, in.Page.Limit, func(r domain.RevisionSummary) paging.Cursor {
			return paging.Cursor{Time: r.ReplacedAt, ID: r.ID}
		})
		return Output{Items: items, NextCursor: next}, nil
	})}
}

// Handle implements the listCvRevisions operation.
func (h *Handler) Handle(ctx context.Context, req api.ListCvRevisionsRequestObject) (api.ListCvRevisionsResponseObject, error) {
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
	items := make([]api.CvRevision, 0, len(out.Items))
	for _, r := range out.Items {
		items = append(items, api.CvRevision{Id: r.ID, Revision: int32(r.Revision), Name: r.Name, Headline: r.Headline, //nolint:gosec // a revision fits
			TemplateId: r.TemplateID, SavedAt: r.SavedAt, ReplacedAt: r.ReplacedAt})
	}
	return api.ListCvRevisions200JSONResponse{Items: items, NextCursor: out.NextCursor}, nil
}
