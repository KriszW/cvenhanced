// Package store is the inbox module's storage: the shared base's notification tables (migration
// source `notifications`, written by producers through the base's Notify), read and marked through
// the base's *notifications.Inbox. Two reads the base's Inbox does not offer are queries of this
// package over the base's documented columns, read only: the unread-only list and whether a
// notification is the owner's. Store is implemented by Postgres (production) and by
// storetest.Memory (handler tests).
package store

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/domain"
	"github.com/google/uuid"
)

// Store reads outside a transaction and opens transactions for commands.
type Store interface {
	// List returns up to limit of the owner's notifications older than before (uuid.Nil: from the
	// newest), newest first; unreadOnly keeps the unread ones.
	List(ctx context.Context, ownerID uuid.UUID, before uuid.UUID, unreadOnly bool, limit int) (domain.Page, error)
	// UnreadCount is how many of the owner's notifications are unread.
	UnreadCount(ctx context.Context, ownerID uuid.UUID) (int64, error)
	// InTx runs fn in one transaction: commit when it returns nil, roll back otherwise.
	InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
}

// Tx is a command's transaction: its change and its audit record commit together.
type Tx interface {
	// MarkRead marks one of the owner's notifications read; false when it was read already or is
	// not the owner's.
	MarkRead(ctx context.Context, ownerID, id uuid.UUID) (bool, error)
	// Exists reports whether the notification is the owner's.
	Exists(ctx context.Context, ownerID, id uuid.UUID) (bool, error)
	// MarkAllRead marks every unread notification of the owner read and returns how many.
	MarkAllRead(ctx context.Context, ownerID uuid.UUID) (int64, error)
	// Audit writes the command's audit record in this transaction.
	Audit(ctx context.Context, entry audit.Entry) error
}

// Audit actions and target types of the inbox module.
const (
	ActionNotificationRead    = "inbox.notification.read"
	ActionNotificationReadAll = "inbox.notification.read_all"

	TargetNotification = "inbox.notification"
	TargetInbox        = "inbox"
)
