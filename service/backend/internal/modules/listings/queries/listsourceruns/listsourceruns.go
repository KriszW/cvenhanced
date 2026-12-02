// Package listsourceruns is the query slice behind GET /api/v1/sources/{key}/runs: one page of a
// source's run history, newest first (start time, then id). Read-only on the pool. Guarded by
// listings.read.
package listsourceruns

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Reader lists runs (store.ListRuns on the pool).
type Reader func(ctx context.Context, key string, after *store.RunKey, limit int) ([]store.Run, error)

type input struct {
	key    string
	params api.ListSourceRunsParams
}

// Handler implements the listSourceRuns operation.
type Handler struct {
	query cqrs.Handler[input, api.RunList]
}

// New builds the slice.
func New(read Reader, cat views.Catalog) Handler {
	return Handler{query: cqrs.Query("listings.listsourceruns", func(ctx context.Context, in input) (api.RunList, error) {
		if _, ok := cat.Info(in.key); !ok {
			return api.RunList{}, apierrors.SourceNotFound.Err()
		}
		pageSize, err := views.PageSize(in.params.Limit)
		if err != nil {
			return api.RunList{}, err
		}
		var after *store.RunKey
		if in.params.Before != nil {
			t, id, err := views.DecodeTimeCursor(*in.params.Before)
			parsed, perr := uuid.Parse(id)
			if err != nil || perr != nil {
				return api.RunList{}, views.BadCursor()
			}
			after = &store.RunKey{StartedAt: t, ID: parsed}
		}
		rows, err := read(ctx, in.key, after, pageSize+1)
		if err != nil {
			return api.RunList{}, err
		}
		out := api.RunList{Items: make([]api.Run, 0, min(len(rows), pageSize))}
		if len(rows) > pageSize {
			rows = rows[:pageSize]
			last := rows[len(rows)-1]
			cursor := views.EncodeTimeCursor(last.StartedAt, last.ID.String())
			out.NextCursor = &cursor
		}
		for _, r := range rows {
			out.Items = append(out.Items, views.Run(r))
		}
		return out, nil
	})}
}

// ListSourceRuns answers the operation.
func (h Handler) ListSourceRuns(ctx context.Context, req api.ListSourceRunsRequestObject) (api.ListSourceRunsResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	out, err := h.query(ctx, input{key: req.Key, params: req.Params})
	if err != nil {
		return nil, err
	}
	return api.ListSourceRuns200JSONResponse(out), nil
}
