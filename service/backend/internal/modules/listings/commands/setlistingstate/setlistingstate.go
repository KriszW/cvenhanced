// Package setlistingstate is the command slice behind PUT /api/v1/listings/{id}/state: the caller
// marks a listing saved, applied or dismissed (none clears the mark) with an optional note (A-18,
// D-29). The caller's own data: a signed-in caller, no permission (x-own-data). One transaction
// with its audit record (listings.listing_state.set, state and note before and after); setting
// what is already set changes and audits nothing. Answers the caller's state of the listing.
package setlistingstate

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Action is the audit action.
const Action = "listings.listing_state.set"

// MaxNoteRunes is the longest note (the contract's maxLength).
const MaxNoteRunes = 500

// Apply is the rule of a change: the new state and note (trimmed); the state's time moves only
// when the state changes and is cleared for none. changed is false when nothing would change.
func Apply(before store.Mark, state, note string, now time.Time) (after store.Mark, changed bool) {
	after = before
	after.State, after.Note = state, strings.TrimSpace(note)
	if state != before.State {
		if state == store.StateNone {
			after.SetAt = nil
		} else {
			after.SetAt = &now
		}
	}
	return after, after.State != before.State || after.Note != before.Note
}

type input struct {
	id   uuid.UUID
	body api.DiscoverListingStateUpdate
}

// Handler implements the setDiscoverListingState operation.
type Handler struct {
	command cqrs.Handler[input, store.Mark]
}

// New builds the slice on w.
func New(w store.Writer) Handler {
	return Handler{command: cqrs.Command("listings.setlistingstate", func(ctx context.Context, in input) (store.Mark, error) {
		user := auth.Current(ctx)
		if user == nil || user.Id == "" {
			return store.Mark{}, apierrors.LoginRequired.Err()
		}
		if !in.body.State.Valid() {
			return store.Mark{}, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "state",
				Reason: "not a listing state"})
		}
		note := ""
		if in.body.Note != nil {
			note = *in.body.Note
		}
		if utf8.RuneCountInString(note) > MaxNoteRunes {
			return store.Mark{}, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "note",
				Reason: "the note is too long"})
		}
		var out store.Mark
		err := w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			exists, err := store.ListingExists(ctx, tx, in.id)
			if err != nil {
				return err
			}
			if !exists {
				return apierrors.DiscoverListingNotFound.Err()
			}
			before, err := store.LockMark(ctx, tx, user.Id, in.id)
			if err != nil {
				return err
			}
			after, changed := Apply(before, string(in.body.State), note, w.Now())
			out = after
			if !changed {
				return nil
			}
			if err := store.SaveMark(ctx, tx, user.Id, in.id, after); err != nil {
				return err
			}
			return w.Record(ctx, tx, audit.Entry{Action: Action, TargetType: "listing", TargetID: in.id.String(),
				Before: snapshot(before), After: snapshot(after)})
		})
		return out, err
	})}
}

type mark struct {
	State string `json:"state"`
	Note  string `json:"note"`
}

func snapshot(m store.Mark) mark { return mark{State: m.State, Note: m.Note} }

// SetDiscoverListingState answers the operation.
func (h Handler) SetDiscoverListingState(ctx context.Context, req api.SetDiscoverListingStateRequestObject) (api.SetDiscoverListingStateResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	m, err := h.command(ctx, input{id: req.Id, body: *req.Body})
	if err != nil {
		return nil, err
	}
	out := api.DiscoverListingStateView{State: api.DiscoverListingState(m.State)}
	if m.Note != "" {
		note := m.Note
		out.Note = &note
	}
	if m.SetAt != nil {
		t := m.SetAt.UTC()
		out.StateSetAt = &t
	}
	return api.SetDiscoverListingState200JSONResponse(out), nil
}
