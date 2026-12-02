// Package getremindersettings is the query behind GET /api/v1/jobs/reminder-settings: when the
// owner's reminders come (domain.DefaultReminderSettings while none are saved).
package getremindersettings

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Handler answers getReminderSettings.
type Handler struct {
	query cqrs.Handler[uuid.UUID, domain.ReminderSettings]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("jobs.get_reminder_settings", func(ctx context.Context, ownerID uuid.UUID) (domain.ReminderSettings, error) {
		settings, _, err := s.ReminderSettings(ctx, ownerID)
		return settings, err
	})}
}

// Handle implements the getReminderSettings operation.
func (h *Handler) Handle(ctx context.Context, _ api.GetReminderSettingsRequestObject) (api.GetReminderSettingsResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	settings, err := h.query(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return api.GetReminderSettings200JSONResponse(apimap.ReminderSettings(settings)), nil
}
