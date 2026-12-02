// Package exportprep is the query behind GET /api/v1/tailorings/{id}/interview-prep/export: the
// newest ready interview preparation (or the one of `version`) as a PDF or a DOCX named
// "<name> - <company> - <listing title> - <Interview preparation>.<ext>", rendered by cvdoc.
package exportprep

import (
	"bytes"
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/rendering"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
	Format  rendering.Format
	// Version nil: the newest ready one.
	Version *int
}

// Handler answers exportInterviewPrep.
type Handler struct {
	query cqrs.Handler[Input, cvdoc.File]
}

// New returns the handler.
func New(s store.Store, r rendering.Renderer) *Handler {
	return &Handler{query: cqrs.Query("tailoring.export_interview_prep", func(ctx context.Context, in Input) (cvdoc.File, error) {
		t, err := s.Tailoring(ctx, in.OwnerID, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return cvdoc.File{}, apierrors.TailoringNotFound.Err()
		}
		if err != nil {
			return cvdoc.File{}, err
		}
		var p domain.InterviewPrep
		if in.Version != nil {
			p, err = s.PrepVersion(ctx, in.OwnerID, in.ID, *in.Version)
		} else {
			p, err = s.LatestReadyPrep(ctx, in.OwnerID, in.ID)
			if errors.Is(err, store.ErrNotFound) {
				// None ready: is there one at all?
				if _, latestErr := s.LatestPrep(ctx, in.OwnerID, in.ID); latestErr == nil {
					return cvdoc.File{}, apierrors.InterviewPrepNotReady.Err()
				}
			}
		}
		if errors.Is(err, store.ErrNotFound) {
			return cvdoc.File{}, apierrors.InterviewPrepNotFound.Err()
		}
		if err != nil {
			return cvdoc.File{}, err
		}
		return r.InterviewPrep(ctx, t, p, in.Format)
	})}
}

// Handle implements the exportInterviewPrep operation.
func (h *Handler) Handle(ctx context.Context, req api.ExportInterviewPrepRequestObject) (api.ExportInterviewPrepResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID, ID: req.Id, Format: rendering.Format(req.Params.Format)}
	if req.Params.Version != nil {
		v := int(*req.Params.Version)
		in.Version = &v
	}
	f, err := h.query(ctx, in)
	if err != nil {
		return nil, err
	}
	disposition := cvdoc.ContentDisposition(f.Filename)
	headers := api.ExportInterviewPrep200ResponseHeaders{ContentDisposition: &disposition}
	if in.Format == rendering.DOCX {
		return api.ExportInterviewPrep200ApplicationvndOpenxmlformatsOfficedocumentWordprocessingmlDocumentResponse{
			Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)), Headers: headers}, nil
	}
	return api.ExportInterviewPrep200ApplicationpdfResponse{Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)), Headers: headers}, nil
}
