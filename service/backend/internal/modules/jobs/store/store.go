// Package store is the jobs module's storage, shared by its slices: listings and their status
// history, the reminder settings and the reminders created, in schema `jobs`; the audit records and
// the inbox notifications of its commands (through the shared base, in the same transaction).
// Store is implemented by Postgres (production) and by storetest.Memory (handler tests).
package store

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// ErrNotFound is returned when a looked-up listing does not exist (or is not the owner's).
var ErrNotFound = errors.New("not found")

// ErrDuplicate is returned when a write would give the owner a second listing with the same
// dedupe key. In PostgreSQL it ends the transaction: the caller retries or refuses.
var ErrDuplicate = errors.New("duplicate listing address")

// Filter narrows a list.
type Filter struct {
	// Statuses keeps listings in one of them; empty = every status.
	Statuses []domain.Status
	// Words must all appear in the folded title and company (textsearch.Words).
	Words []string
}

// Store reads outside a transaction and opens transactions for commands.
type Store interface {
	// Listing returns one of the owner's listings; ErrNotFound when it is not theirs.
	Listing(ctx context.Context, ownerID, id uuid.UUID) (domain.Listing, error)
	// History returns a listing's status changes, oldest first.
	History(ctx context.Context, ownerID, listingID uuid.UUID) ([]domain.StatusChange, error)
	// ListSummaries returns up to limit of the owner's listings, newest first (created_at, id),
	// after the cursor when one is given.
	ListSummaries(ctx context.Context, ownerID uuid.UUID, f Filter, before *paging.Cursor, limit int) ([]domain.Summary, error)
	// FindByKeys returns the owner's listing saved under one of the address keys (prefer's match
	// first, then the oldest); ErrNotFound when none.
	FindByKeys(ctx context.Context, ownerID uuid.UUID, keys []string, prefer string) (domain.Summary, error)
	// ReminderSettings returns the owner's reminder settings; saved false (and the defaults) while
	// the owner saved none.
	ReminderSettings(ctx context.Context, ownerID uuid.UUID) (settings domain.ReminderSettings, saved bool, err error)
	// ReminderCandidates lists every listing that may have a reminder due: saved ones with a
	// deadline on or after deadlineFrom, and applied ones; ordered by id.
	ReminderCandidates(ctx context.Context, deadlineFrom time.Time) ([]ReminderCandidate, error)
	// HasReminder reports whether the listing has a reminder of the kind for the day already.
	HasReminder(ctx context.Context, listingID uuid.UUID, kind string, dueOn time.Time) (bool, error)
	// InTx runs fn in one transaction: commit when it returns nil, roll back otherwise.
	InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
}

// ReminderCandidate is what the reminder job needs to see whether one of the owner's listings
// has a reminder due (read without a lock: the job reads the listing again under one).
type ReminderCandidate struct {
	OwnerID   uuid.UUID
	ListingID uuid.UUID
	Status    domain.Status
	Deadline  *time.Time
	AppliedAt *time.Time
}

// Tx is a command's transaction: its changes and its audit record commit together.
type Tx interface {
	// ListingForUpdate returns one of the owner's listings, locked; ErrNotFound when not theirs.
	ListingForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Listing, error)
	// FindByKeysForUpdate is FindByKeys inside the transaction, the listing locked; the listing
	// exclude (uuid.Nil: none) is never returned.
	FindByKeysForUpdate(ctx context.Context, ownerID uuid.UUID, keys []string, prefer string, exclude uuid.UUID) (domain.Listing, error)
	// InsertListing stores a new listing; ErrDuplicate when its dedupe key is taken.
	InsertListing(ctx context.Context, l domain.Listing) error
	// UpdateListing writes every field of the listing; ErrDuplicate when its new dedupe key is
	// another listing's.
	UpdateListing(ctx context.Context, l domain.Listing) error
	// InsertStatusChange records one entry of the status history.
	InsertStatusChange(ctx context.Context, c domain.StatusChange) error
	// SaveReminderSettings stores the owner's reminder settings (created or replaced).
	SaveReminderSettings(ctx context.Context, ownerID uuid.UUID, s domain.ReminderSettings, now time.Time) error
	// ReminderSettings is Store.ReminderSettings inside the transaction.
	ReminderSettings(ctx context.Context, ownerID uuid.UUID) (settings domain.ReminderSettings, saved bool, err error)
	// ReminderSettingsForUpdate is ReminderSettings with the saved row locked.
	ReminderSettingsForUpdate(ctx context.Context, ownerID uuid.UUID) (settings domain.ReminderSettings, saved bool, err error)
	// ClaimListingForReminders locks one of the owner's listings for the reminder job; a listing
	// another transaction holds is skipped (SKIP LOCKED): ErrNotFound, like one that is gone.
	ClaimListingForReminders(ctx context.Context, ownerID, id uuid.UUID) (domain.Listing, error)
	// InsertReminder records a reminder; false when the listing has one of that kind for that
	// day already (the idempotency key), and then nothing is written.
	InsertReminder(ctx context.Context, r domain.Reminder) (bool, error)
	// SetReminderNotification records the inbox notification a reminder created.
	SetReminderNotification(ctx context.Context, reminderID, notificationID uuid.UUID) error
	// Notify writes inbox notifications in this transaction (the shared base's Notify): they are
	// there when the transaction commits and never when it rolls back. It returns their ids
	// (uuid.Nil for one whose dedupe key was used before).
	Notify(ctx context.Context, notes ...notifications.Notification) ([]uuid.UUID, error)
	// Audit writes the command's audit record in this transaction.
	Audit(ctx context.Context, entry audit.Entry) error
}

// Audit actions and the target type of the jobs module.
const (
	ActionListingCreate = "jobs.listing.create"
	ActionListingMerge  = "jobs.listing.merge"
	ActionListingUpdate = "jobs.listing.update"
	ActionListingStatus = "jobs.listing.status"
	ActionListingRefine = "jobs.listing.refine"

	ActionReminderSettingsUpdate = "jobs.reminder_settings.update"
	ActionReminderCreate         = "jobs.reminder.create"

	TargetListing          = "jobs.listing"
	TargetReminderSettings = "jobs.reminder_settings"
	TargetReminder         = "jobs.reminder"
)
