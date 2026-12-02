package storetest

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/google/uuid"
)

// Notifications returns the committed inbox notifications.
func (m *Memory) Notifications() []Notification {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.notifications)
}

// Reminders returns the committed reminders.
func (m *Memory) Reminders() []domain.Reminder {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.reminders)
}

// ReminderSettings implements store.Store.
func (m *Memory) ReminderSettings(_ context.Context, ownerID uuid.UUID) (domain.ReminderSettings, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return domain.ReminderSettings{}, false, m.fail
	}
	return settingsOf(m.settings, ownerID)
}

func settingsOf(all map[uuid.UUID]domain.ReminderSettings, ownerID uuid.UUID) (domain.ReminderSettings, bool, error) {
	s, ok := all[ownerID]
	if !ok {
		return domain.DefaultReminderSettings(), false, nil
	}
	s.DeadlineDaysBefore = slices.Clone(s.DeadlineDaysBefore)
	return s, true, nil
}

// ReminderCandidates implements store.Store.
func (m *Memory) ReminderCandidates(_ context.Context, deadlineFrom time.Time) ([]store.ReminderCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	from := domain.DateIn(deadlineFrom, time.UTC)
	var out []store.ReminderCandidate
	for _, l := range m.listings {
		deadline := l.Status == domain.StatusSaved && l.Deadline != nil && !l.Deadline.Before(from)
		applied := l.Status == domain.StatusApplied && l.AppliedAt != nil
		if deadline || applied {
			out = append(out, store.ReminderCandidate{OwnerID: l.OwnerID, ListingID: l.ID, Status: l.Status, Deadline: l.Deadline, AppliedAt: l.AppliedAt})
		}
	}
	slices.SortFunc(out, func(a, b store.ReminderCandidate) int { return slices.Compare(a.ListingID[:], b.ListingID[:]) })
	return out, nil
}

// HasReminder implements store.Store.
func (m *Memory) HasReminder(_ context.Context, listingID uuid.UUID, kind string, dueOn time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return false, m.fail
	}
	return hasReminder(m.reminders, listingID, kind, dueOn), nil
}

func hasReminder(reminders []domain.Reminder, listingID uuid.UUID, kind string, dueOn time.Time) bool {
	return slices.ContainsFunc(reminders, func(o domain.Reminder) bool {
		return o.ListingID == listingID && o.Kind == kind && o.DueOn.Equal(dueOn)
	})
}

func (t *memTx) ReminderSettings(_ context.Context, ownerID uuid.UUID) (domain.ReminderSettings, bool, error) {
	return settingsOf(t.settings, ownerID)
}

func (t *memTx) ReminderSettingsForUpdate(ctx context.Context, ownerID uuid.UUID) (domain.ReminderSettings, bool, error) {
	return t.ReminderSettings(ctx, ownerID)
}

func (t *memTx) SaveReminderSettings(_ context.Context, ownerID uuid.UUID, s domain.ReminderSettings, _ time.Time) error {
	s.DeadlineDaysBefore = slices.Clone(s.DeadlineDaysBefore)
	t.settings[ownerID] = s
	return nil
}

func (t *memTx) ClaimListingForReminders(_ context.Context, ownerID, id uuid.UUID) (domain.Listing, error) {
	return find(t.listings, ownerID, id)
}

func (t *memTx) InsertReminder(_ context.Context, r domain.Reminder) (bool, error) {
	if hasReminder(t.reminders, r.ListingID, r.Kind, r.DueOn) {
		return false, nil
	}
	t.reminders = append(t.reminders, r)
	return true, nil
}

func (t *memTx) SetReminderNotification(_ context.Context, reminderID, notificationID uuid.UUID) error {
	for i := range t.reminders {
		if t.reminders[i].ID == reminderID {
			t.reminders[i].NotificationID = notificationID
			return nil
		}
	}
	return store.ErrNotFound
}

// Notify keeps the base's rules that matter to a producer: a known type, a user and a title, a
// same-origin link, and a dedupe key used once per user (then uuid.Nil).
func (t *memTx) Notify(_ context.Context, notes ...notifications.Notification) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(notes))
	for _, n := range notes {
		if !slices.Contains(domain.NotificationTypes, n.Type) || n.UserID == "" || n.Title == "" {
			return nil, errors.New("storetest: invalid notification")
		}
		if n.Link != "" && (n.Link[0] != '/' || (len(n.Link) > 1 && n.Link[1] == '/')) {
			return nil, errors.New("storetest: the link must be a same-origin path")
		}
		if n.DedupeKey != "" && slices.ContainsFunc(t.notifications, func(o Notification) bool {
			return o.UserID == n.UserID && o.DedupeKey == n.DedupeKey
		}) {
			ids = append(ids, uuid.Nil)
			continue
		}
		id := uuid.Must(uuid.NewV7())
		t.notifications = append(t.notifications, Notification{ID: id, Notification: n})
		ids = append(ids, id)
	}
	return ids, nil
}
