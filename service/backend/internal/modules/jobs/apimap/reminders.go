package apimap

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
)

// ReminderSettings is the answer for the owner's reminder settings.
func ReminderSettings(s domain.ReminderSettings) api.ReminderSettings {
	out := api.ReminderSettings{Enabled: s.Enabled, DeadlineDaysBefore: make([]int32, 0, len(s.DeadlineDaysBefore)), TimeZone: s.TimeZone}
	for _, d := range s.DeadlineDaysBefore {
		out.DeadlineDaysBefore = append(out.DeadlineDaysBefore, int32(d)) //nolint:gosec // 0-30 (domain.CheckReminderSettings)
	}
	if s.FollowUpAfterDays != nil {
		n := int32(*s.FollowUpAfterDays) //nolint:gosec // 1-60 (domain.CheckReminderSettings)
		out.FollowUpAfterDays = &n
	}
	return out
}

// ReminderSettingsIn is the domain form of a request's settings (not yet checked).
func ReminderSettingsIn(s api.ReminderSettings) domain.ReminderSettings {
	out := domain.ReminderSettings{Enabled: s.Enabled, DeadlineDaysBefore: make([]int, 0, len(s.DeadlineDaysBefore)), TimeZone: s.TimeZone}
	for _, d := range s.DeadlineDaysBefore {
		out.DeadlineDaysBefore = append(out.DeadlineDaysBefore, int(d))
	}
	if s.FollowUpAfterDays != nil {
		n := int(*s.FollowUpAfterDays)
		out.FollowUpAfterDays = &n
	}
	return out
}
