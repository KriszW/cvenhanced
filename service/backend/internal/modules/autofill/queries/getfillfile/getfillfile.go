// Package getfillfile is the query behind GET /api/v1/autofill/files/{kind}: the PDF a fill plan
// attaches to an application form's upload field. tailored_cv is a ready tailored CV (the plan's
// tailoring, or the listing's newest ready one) and cover_letter the written cover letter of one,
// both rendered by the tailoring module through contracts.Tailoring; main_cv is the saved main CV
// (never the editor's sample) rendered here with cvdoc. Nothing to attach is
// AUTOFILL_FILE_NOT_FOUND.
package getfillfile

import (
	"bytes"
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID     uuid.UUID
	Kind        domain.FileKind
	ListingID   *uuid.UUID
	TailoringID *uuid.UUID
}

// Deps are what the query reads.
type Deps struct {
	Candidate contracts.Candidate
	Tailoring contracts.Tailoring
	Renderer  *cvdoc.Renderer
}

// Handler answers getFillFile.
type Handler struct {
	query cqrs.Handler[Input, cvdoc.File]
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{query: cqrs.Query("autofill.get_fill_file", func(ctx context.Context, in Input) (cvdoc.File, error) {
		switch in.Kind {
		case domain.FileTailoredCV:
			return fromTailoring(ctx, d, in, d.Tailoring.ExportPDF)
		case domain.FileCoverLetter:
			return fromTailoring(ctx, d, in, d.Tailoring.ExportCoverLetterPDF)
		case domain.FileMainCV:
			return mainCV(ctx, d, in.OwnerID)
		}
		return cvdoc.File{}, apierrors.Validation(apierrors.FieldError{Location: "path", Field: "kind", Reason: "is not a file kind"})
	})}
}

// fromTailoring exports a file of the tailoring in.TailoringID, else of the listing's newest ready
// tailoring.
func fromTailoring(ctx context.Context, d Deps, in Input, export func(ctx context.Context, ownerID, tailoringID uuid.UUID) (cvdoc.File, error)) (cvdoc.File, error) {
	id := in.TailoringID
	if id == nil {
		if in.ListingID == nil {
			return cvdoc.File{}, apierrors.Validation(apierrors.FieldError{Location: "query", Field: "listing_id",
				Reason: "is required for " + string(in.Kind) + " without tailoring_id"})
		}
		t, err := d.Tailoring.CurrentTailoring(ctx, in.OwnerID, *in.ListingID)
		if errors.Is(err, contracts.ErrNoTailoring) {
			return cvdoc.File{}, apierrors.AutofillFileNotFound.Err()
		}
		if err != nil {
			return cvdoc.File{}, err
		}
		id = &t.ID
	}
	f, err := export(ctx, in.OwnerID, *id)
	if errors.Is(err, contracts.ErrNoTailoring) || errors.Is(err, contracts.ErrNoCoverLetter) {
		return cvdoc.File{}, apierrors.AutofillFileNotFound.Err()
	}
	return f, err
}

func mainCV(ctx context.Context, d Deps, ownerID uuid.UUID) (cvdoc.File, error) {
	cv, err := d.Candidate.CurrentCV(ctx, ownerID)
	if errors.Is(err, contracts.ErrNoMainCV) {
		return cvdoc.File{}, apierrors.AutofillFileNotFound.Err()
	}
	if err != nil {
		return cvdoc.File{}, err
	}
	doc := cv.Document
	var opts cvdoc.RenderOptions
	if doc.Layout.PhotoVisible && doc.Basics.PhotoID != nil {
		photo, err := d.Candidate.CVPhoto(ctx, ownerID, *doc.Basics.PhotoID)
		switch {
		case err == nil:
			opts.Photo = &photo
		case !errors.Is(err, contracts.ErrPhotoNotFound):
			return cvdoc.File{}, err
		}
	}
	return d.Renderer.PDF(ctx, doc, opts)
}

// Handle implements the getFillFile operation.
func (h *Handler) Handle(ctx context.Context, req api.GetFillFileRequestObject) (api.GetFillFileResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	f, err := h.query(ctx, Input{OwnerID: ownerID, Kind: domain.FileKind(req.Kind), ListingID: req.Params.ListingId,
		TailoringID: req.Params.TailoringId})
	if err != nil {
		return nil, err
	}
	disposition := cvdoc.ContentDisposition(f.Filename)
	return api.GetFillFile200ApplicationpdfResponse{Body: bytes.NewReader(f.Data), ContentLength: int64(len(f.Data)),
		Headers: api.GetFillFile200ResponseHeaders{ContentDisposition: &disposition}}, nil
}
