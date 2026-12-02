// Package saveremindersettings is the command behind PUT /api/v1/jobs/reminder-settings: the owner
// says when reminders come (on or off, the days before a deadline, the follow-up, the time zone).
// The settings are checked (an unknown time zone is VALIDATION_FAILED on /time_zone) and stored
// largest day first; saving the same settings again changes nothing. Audited as
// jobs.reminder_settings.update with the settings before and after. The reminder job is woken
// afterwards, so a reminder the new settings make due comes at once.
package saveremindersettings

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID  uuid.UUID
	Settings domain.ReminderSettings
}

// Deps are the command's dependencies.
type Deps struct {
	Store store.Store
	Clock func() time.Time
	// Kick wakes the reminder job (nil: nothing to wake).
	Kick func()
}

// Handler answers saveReminderSettings.
type Handler struct {
	command cqrs.Handler[Input, bool]
	kick    func()
}

// record is what the audit log records of the settings.
type record struct {
	Enabled            bool   `json:"enabled"`
	DeadlineDaysBefore []int  `json:"deadline_days_before"`
	FollowUpAfterDays  *int   `json:"follow_up_after_days"`
	TimeZone           string `json:"time_zone"`
	Default            bool   `json:"default,omitempty"`
}

func recordOf(s domain.ReminderSettings, isDefault bool) record {
	return record{Enabled: s.Enabled, DeadlineDaysBefore: s.DeadlineDaysBefore, FollowUpAfterDays: s.FollowUpAfterDays,
		TimeZone: s.TimeZone, Default: isDefault}
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{kick: d.Kick, command: cqrs.Command("jobs.save_reminder_settings", func(ctx context.Context, in Input) (bool, error) {
		settings, err := domain.CheckReminderSettings(in.Settings)
		if err != nil {
			return false, apimap.Error(err)
		}
		changed := false
		err = d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			before, saved, err := tx.ReminderSettingsForUpdate(ctx, in.OwnerID)
			if err != nil {
				return err
			}
			if saved && before.Equal(settings) {
				return nil
			}
			if err := tx.SaveReminderSettings(ctx, in.OwnerID, settings, domain.Now(d.Clock)); err != nil {
				return err
			}
			changed = true
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionReminderSettingsUpdate, TargetType: store.TargetReminderSettings, TargetID: in.OwnerID.String(),
				Before: recordOf(before, !saved), After: recordOf(settings, false),
			})
		})
		return changed, err
	})}
}

// Handle implements the saveReminderSettings operation.
func (h *Handler) Handle(ctx context.Context, req api.SaveReminderSettingsRequestObject) (api.SaveReminderSettingsResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	changed, err := h.command(ctx, Input{OwnerID: ownerID, Settings: apimap.ReminderSettingsIn(*req.Body)})
	if err != nil {
		return nil, err
	}
	if changed && h.kick != nil {
		h.kick()
	}
	return api.SaveReminderSettings204Response{}, nil
}
