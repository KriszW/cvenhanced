// Package updateme is the command behind PATCH /api/v1/me: change the owner's display name and/or
// interface language. Audited as identity.owner.update with the fields before and after.
package updateme

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input; nil fields stay as they are.
type Input struct {
	OwnerID     uuid.UUID
	DisplayName *string
	Locale      *domain.Locale
}

// Handler answers updateMe.
type Handler struct {
	command cqrs.Handler[Input, struct{}]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time) *Handler {
	return &Handler{command: cqrs.Command("identity.update_me", func(ctx context.Context, in Input) (struct{}, error) {
		name, err := validate(in)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			before, err := tx.OwnerForUpdate(ctx)
			if err != nil {
				return err
			}
			if before.ID != in.OwnerID {
				return apierrors.LoginRequired.Err()
			}
			after := before
			if in.DisplayName != nil {
				after.DisplayName = name
			}
			if in.Locale != nil {
				after.Locale, after.LocaleSaved = *in.Locale, true
			}
			after.UpdatedAt = domain.Now(clock)
			if err := tx.UpdateOwner(ctx, after); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionOwnerUpdate, TargetType: store.TargetOwner, TargetID: after.ID.String(),
				Before: before.Snapshot(), After: after.Snapshot(),
			})
		})
	})}
}

// validate checks what the contract cannot: a name that is only spaces. It returns the name to
// store, trimmed.
func validate(in Input) (string, error) {
	var problems []apierrors.FieldError
	name := ""
	if in.DisplayName != nil {
		name = strings.TrimSpace(*in.DisplayName)
		switch {
		case name == "":
			problems = append(problems, apierrors.FieldError{Location: "body", Field: "/display_name", Reason: "must not be blank"})
		case utf8.RuneCountInString(name) > domain.MaxDisplayNameLength:
			problems = append(problems, apierrors.FieldError{Location: "body", Field: "/display_name", Reason: "is longer than 100 characters"})
		}
	}
	if in.Locale != nil && !in.Locale.Valid() {
		problems = append(problems, apierrors.FieldError{Location: "body", Field: "/locale", Reason: "is not a supported language"})
	}
	if in.DisplayName == nil && in.Locale == nil {
		problems = append(problems, apierrors.FieldError{Location: "body", Reason: "nothing to change"})
	}
	if len(problems) > 0 {
		return "", apierrors.Validation(problems...)
	}
	return name, nil
}

// Handle implements the updateMe operation.
func (h *Handler) Handle(ctx context.Context, req api.UpdateMeRequestObject) (api.UpdateMeResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID}
	if req.Body != nil {
		in.DisplayName = req.Body.DisplayName
		if req.Body.Locale != nil {
			l := domain.Locale(*req.Body.Locale)
			in.Locale = &l
		}
	}
	if _, err := h.command(ctx, in); err != nil {
		return nil, err
	}
	return api.UpdateMe204Response{}, nil
}
