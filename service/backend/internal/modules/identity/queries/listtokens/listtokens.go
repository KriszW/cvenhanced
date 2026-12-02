// Package listtokens is the query behind GET /api/v1/tokens: the owner's personal access tokens,
// newest first, revoked ones included, paged by cursor. It never returns a hash or a secret.
package listtokens

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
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
	Items      []domain.Token
	NextCursor *string
}

// Handler answers listTokens.
type Handler struct {
	query cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("identity.list_tokens", func(ctx context.Context, in Input) (Output, error) {
		rows, err := s.ListTokens(ctx, in.OwnerID, in.Page.Before, in.Page.Limit+1)
		if err != nil {
			return Output{}, err
		}
		items, next := paging.Page(rows, in.Page.Limit, func(t domain.Token) paging.Cursor {
			return paging.Cursor{Time: t.CreatedAt, ID: t.ID}
		})
		return Output{Items: items, NextCursor: next}, nil
	})}
}

// Handle implements the listTokens operation.
func (h *Handler) Handle(ctx context.Context, req api.ListTokensRequestObject) (api.ListTokensResponseObject, error) {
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
	items := make([]api.Token, 0, len(out.Items))
	for _, t := range out.Items {
		items = append(items, ToAPI(t))
	}
	return api.ListTokens200JSONResponse{Items: items, NextCursor: out.NextCursor}, nil
}

// ToAPI is the answer for one token: never its hash.
func ToAPI(t domain.Token) api.Token {
	return api.Token{
		Id:            t.ID,
		Name:          t.Name,
		DisplayPrefix: t.DisplayPrefix,
		CreatedAt:     t.CreatedAt,
		LastUsedAt:    t.LastUsedAt,
		RevokedAt:     t.RevokedAt,
	}
}
