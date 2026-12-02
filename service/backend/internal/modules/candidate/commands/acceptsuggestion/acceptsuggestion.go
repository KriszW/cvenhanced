// Package acceptsuggestion is the command behind POST /api/v1/cv/suggestions/{id}/items/{n}/accept:
// the owner's final text (the proposal with its placeholders filled, or their own wording) is
// written into the field the suggestion is about, through the same revision-checked save as the
// editor (the previous CV is kept as a revision). The field must still hold the text the
// suggestion was made for, and no placeholder of the proposal may be left. While no CV is saved,
// the sample is saved with the change (as a photo upload does). Audited as
// candidate.cv.suggestion.accept (revision numbers, the run, the item and field, never the text).
package acceptsuggestion

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/suggesting"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID  uuid.UUID
	RunID    uuid.UUID
	N        int
	Text     string
	Revision int
}

// Output is the CV's new revision.
type Output struct {
	Revision  int
	UpdatedAt time.Time
}

// Handler answers acceptCvSuggestion.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, newID func() uuid.UUID, m metrics.Metrics) *Handler {
	return &Handler{command: cqrs.Command("candidate.accept_suggestion", func(ctx context.Context, in Input) (Output, error) {
		var out Output
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			run, err := tx.SuggestionRunForUpdate(ctx, in.OwnerID, in.RunID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.CvSuggestionsNotFound.Err()
			}
			if err != nil {
				return err
			}
			if in.N < 0 || in.N >= len(run.Items) {
				return apierrors.CvSuggestionsNotFound.Err()
			}
			item := run.Items[in.N]
			if item.State != domain.SuggestionOpen {
				return apierrors.CvSuggestionClosed.WithDetails(map[string]any{"state": item.State})
			}
			doc := cvdoc.Sample()
			cur, err := tx.MainCVForUpdate(ctx, in.OwnerID)
			switch {
			case err == nil:
				doc = cur.Document
			case !errors.Is(err, store.ErrNotFound):
				return err
			}
			if cur.Revision != in.Revision {
				return store.ErrStale{Current: cur.Revision}
			}
			switch err := suggesting.Accept(&doc, item, in.Text); {
			case errors.Is(err, suggesting.ErrNotApplicable):
				return apierrors.CvSuggestionNotApplicable.Err()
			case errors.Is(err, suggesting.ErrOutdated), errors.Is(err, suggesting.ErrNoField):
				return apierrors.CvSuggestionOutdated.Err()
			case errors.Is(err, suggesting.ErrPlaceholder):
				return apierrors.CvSuggestionPlaceholder.Err()
			case err != nil:
				return err
			}
			doc.Normalise()
			if errs := cvdoc.Validate(&doc, ""); len(errs) > 0 {
				return apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/text", Reason: errs[0].Reason})
			}
			expected := in.Revision
			now := domain.Now(clock)
			res, err := store.Replace(ctx, tx, store.Change{OwnerID: in.OwnerID, Document: doc, Expected: &expected, Now: now, NewID: newID})
			if err != nil {
				return err
			}
			text := in.Text
			item.State, item.FinalText, item.DecidedAt = domain.SuggestionAccepted, &text, &now
			run.Items[in.N] = item
			if err := tx.UpdateSuggestionRun(ctx, run); err != nil {
				return err
			}
			out = Output{Revision: res.CV.Revision, UpdatedAt: res.CV.UpdatedAt}
			after := map[string]any{"revision": res.CV.Revision, "run_id": run.ID.String(), "n": in.N, "field": item.Field,
				"source": item.Source, "kind": item.Kind}
			if item.ItemID != nil {
				after["item_id"] = item.ItemID.String()
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionSuggestionAccept, TargetType: store.TargetMainCV, TargetID: in.OwnerID.String(),
				Before: map[string]any{"revision": res.Previous},
				After:  after,
			})
		})
		var stale store.ErrStale
		if errors.As(err, &stale) {
			details := map[string]any{}
			if stale.Current >= 0 {
				details["current_revision"] = stale.Current
			}
			return Output{}, apierrors.CvRevisionConflict.WithDetails(details)
		}
		if err != nil {
			return Output{}, err
		}
		m.CVSaved(ctx, metrics.KindSuggestion)
		m.SuggestionDecided(ctx, domain.SuggestionAccepted)
		return out, nil
	})}
}

// Handle implements the acceptCvSuggestion operation.
func (h *Handler) Handle(ctx context.Context, req api.AcceptCvSuggestionRequestObject) (api.AcceptCvSuggestionResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "a text and a revision are required"})
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, RunID: req.Id, N: int(req.N), Text: req.Body.Text, Revision: int(req.Body.Revision)})
	if err != nil {
		return nil, err
	}
	return api.AcceptCvSuggestion200JSONResponse{Revision: int32(out.Revision), UpdatedAt: out.UpdatedAt}, nil //nolint:gosec // a revision fits
}
