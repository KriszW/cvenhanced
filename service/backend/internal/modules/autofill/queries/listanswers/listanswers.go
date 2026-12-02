// Package listanswers is the query behind GET /api/v1/autofill/answers: the owner's active saved
// answers, newest first, filtered by words of the question or the answer (case- and
// accent-insensitive), paged by cursor.
package listanswers

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/textsearch"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	Words   []string
	Page    paging.Request
}

// Output is one page.
type Output struct {
	Items      []domain.Answer
	NextCursor *string
}

// Handler answers listAnswers.
type Handler struct {
	query cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("autofill.list_answers", func(ctx context.Context, in Input) (Output, error) {
		rows, err := s.ListAnswers(ctx, in.OwnerID, in.Words, in.Page.Before, in.Page.Limit+1)
		if err != nil {
			return Output{}, err
		}
		items, next := paging.Page(rows, in.Page.Limit, func(a domain.Answer) paging.Cursor {
			return paging.Cursor{Time: a.CreatedAt, ID: a.ID}
		})
		return Output{Items: items, NextCursor: next}, nil
	})}
}

// Handle implements the listAnswers operation.
func (h *Handler) Handle(ctx context.Context, req api.ListAnswersRequestObject) (api.ListAnswersResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	page, err := paging.Parse(req.Params.Limit, req.Params.Before)
	if err != nil {
		return nil, err
	}
	in := Input{OwnerID: ownerID, Page: page}
	if req.Params.Q != nil {
		in.Words = textsearch.Words(*req.Params.Q)
	}
	out, err := h.query(ctx, in)
	if err != nil {
		return nil, err
	}
	items := make([]api.Answer, 0, len(out.Items))
	for _, a := range out.Items {
		items = append(items, apimap.Answer(a))
	}
	return api.ListAnswers200JSONResponse{Items: items, NextCursor: out.NextCursor}, nil
}
