// Package getimport is the query behind GET /api/v1/cv/imports/{id}: an import with its draft,
// flags and text statistics, and which draft items the main CV has already (what a merge would
// leave out). The uploaded file is never sent back.
package getimport

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/importing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID  uuid.UUID
	ImportID uuid.UUID
}

// Output is the import and the ids of its draft items the main CV has.
type Output struct {
	Import     domain.Import
	Duplicates []uuid.UUID
}

// Handler answers getCvImport.
type Handler struct {
	query cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("candidate.get_import", func(ctx context.Context, in Input) (Output, error) {
		imp, err := s.Import(ctx, in.OwnerID, in.ImportID)
		if errors.Is(err, store.ErrNotFound) {
			return Output{}, apierrors.CvImportNotFound.Err()
		}
		if err != nil {
			return Output{}, err
		}
		out := Output{Import: imp}
		if imp.Draft == nil || imp.Status != domain.ImportReady {
			return out, nil
		}
		var current *cvdoc.Document
		cv, err := s.MainCV(ctx, in.OwnerID)
		switch {
		case err == nil:
			current = &cv.Document
		case !errors.Is(err, store.ErrNotFound):
			return Output{}, err
		}
		out.Duplicates = importing.Duplicates(current, *imp.Draft)
		return out, nil
	})}
}

// Handle implements the getCvImport operation.
func (h *Handler) Handle(ctx context.Context, req api.GetCvImportRequestObject) (api.GetCvImportResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.query(ctx, Input{OwnerID: ownerID, ImportID: req.Id})
	if err != nil {
		return nil, err
	}
	return api.GetCvImport200JSONResponse(apimap.Import(out.Import, out.Duplicates)), nil
}
