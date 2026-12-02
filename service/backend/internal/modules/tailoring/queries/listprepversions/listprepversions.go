// Package listprepversions is the query behind GET
// /api/v1/tailorings/{id}/interview-prep/versions: the versions of a tailoring's interview
// preparation, newest first, paged by cursor.
package listprepversions

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
	Page    paging.Request
}

// Handler answers listInterviewPrepVersions.
type Handler struct {
	query cqrs.Handler[Input, api.InterviewPrepVersionPage]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("tailoring.list_interview_prep_versions", func(ctx context.Context, in Input) (api.InterviewPrepVersionPage, error) {
		if _, err := s.Tailoring(ctx, in.OwnerID, in.ID); errors.Is(err, store.ErrNotFound) {
			return api.InterviewPrepVersionPage{}, apierrors.TailoringNotFound.Err()
		} else if err != nil {
			return api.InterviewPrepVersionPage{}, err
		}
		rows, err := s.ListPrepVersions(ctx, in.OwnerID, in.ID, in.Page.Before, in.Page.Limit+1)
		if err != nil {
			return api.InterviewPrepVersionPage{}, err
		}
		items, next := paging.Page(rows, in.Page.Limit, func(v domain.PrepVersion) paging.Cursor {
			return paging.Cursor{Time: v.CreatedAt, ID: v.ID}
		})
		out := api.InterviewPrepVersionPage{Items: make([]api.InterviewPrepVersion, 0, len(items)), NextCursor: next}
		for _, v := range items {
			out.Items = append(out.Items, apimap.PrepVersion(v))
		}
		return out, nil
	})}
}

// Handle implements the listInterviewPrepVersions operation.
func (h *Handler) Handle(ctx context.Context, req api.ListInterviewPrepVersionsRequestObject) (api.ListInterviewPrepVersionsResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	page, err := paging.Parse(req.Params.Limit, req.Params.Before)
	if err != nil {
		return nil, err
	}
	out, err := h.query(ctx, Input{OwnerID: ownerID, ID: req.Id, Page: page})
	if err != nil {
		return nil, err
	}
	return api.ListInterviewPrepVersions200JSONResponse(out), nil
}
