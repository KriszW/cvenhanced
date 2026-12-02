package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	notificationsstore "github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Paging limits for Inbox.
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// Item is one inbox entry.
type Item struct {
	ID        uuid.UUID       `json:"id"`
	Type      string          `json:"type"`
	Title     string          `json:"title"`
	Body      string          `json:"body"`
	Link      string          `json:"link,omitempty"`
	Data      json.RawMessage `json:"data"`
	CreatedAt time.Time       `json:"createdAt"`
	ReadAt    *time.Time      `json:"readAt,omitempty"`
}

// Page is one page of a user's inbox, newest first. Next is the cursor for the following page
// (uuid.Nil at the end).
type Page struct {
	Items []Item    `json:"items"`
	Next  uuid.UUID `json:"next"`
}

// Preference is a user's effective setting for one type and external channel.
type Preference struct {
	Type    string `json:"type"`
	Channel string `json:"channel"`
	Enabled bool   `json:"enabled"`
	// Default is true when the user hasn't chosen and the type's default applies.
	Default bool `json:"default"`
}

// Inbox reads and changes a user's own notifications. Services expose it through their own
// routes (spec-first); every method is scoped to one user id, the signed-in caller.
type Inbox struct {
	notifier *Notifier
	now      func() time.Time
}

func NewInbox(notifier *Notifier) *Inbox { return &Inbox{notifier: notifier, now: notifier.now} }

// List returns up to limit notifications older than before (uuid.Nil: from the newest).
func (i *Inbox) List(ctx context.Context, db DBTX, userID string, before uuid.UUID, limit int) (Page, error) {
	if limit <= 0 {
		limit = DefaultPageSize
	}
	limit = min(limit, MaxPageSize)
	cursor := pgtype.UUID{}
	if before != uuid.Nil {
		cursor = pgUUID(before)
	}
	rows, err := notificationsstore.New(db).ListInbox(ctx, notificationsstore.ListInboxParams{UserID: userID, Before: cursor, MaxItems: int32(limit) + 1})
	if err != nil {
		return Page{}, fmt.Errorf("notifications: list inbox: %w", err)
	}
	page := Page{Items: make([]Item, 0, min(len(rows), limit))}
	for n, row := range rows {
		if n == limit {
			page.Next = page.Items[limit-1].ID
			break
		}
		item := Item{ID: uuid.UUID(row.ID.Bytes), Type: row.Type, Title: row.Title, Body: row.Body, Link: row.Link.String,
			Data: json.RawMessage(row.Data), CreatedAt: row.CreatedAt.Time.UTC()}
		if row.ReadAt.Valid {
			readAt := row.ReadAt.Time.UTC()
			item.ReadAt = &readAt
		}
		page.Items = append(page.Items, item)
	}
	return page, nil
}

// UnreadCount is the badge number.
func (i *Inbox) UnreadCount(ctx context.Context, db DBTX, userID string) (int64, error) {
	n, err := notificationsstore.New(db).UnreadCount(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("notifications: unread count: %w", err)
	}
	return n, nil
}

// MarkRead marks the user's own notifications read (others' ids are ignored) and returns how many
// changed.
func (i *Inbox) MarkRead(ctx context.Context, tx pgx.Tx, userID string, ids ...uuid.UUID) (int64, error) {
	pgIDs := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		pgIDs = append(pgIDs, pgUUID(id))
	}
	n, err := notificationsstore.New(tx).MarkRead(ctx, notificationsstore.MarkReadParams{Now: timestamp(i.now()), UserID: userID, Ids: pgIDs})
	if err != nil {
		return 0, fmt.Errorf("notifications: mark read: %w", err)
	}
	return n, nil
}

// MarkAllRead marks every unread notification of the user read.
func (i *Inbox) MarkAllRead(ctx context.Context, tx pgx.Tx, userID string) (int64, error) {
	n, err := notificationsstore.New(tx).MarkAllRead(ctx, notificationsstore.MarkAllReadParams{Now: timestamp(i.now()), UserID: userID})
	if err != nil {
		return 0, fmt.Errorf("notifications: mark all read: %w", err)
	}
	return n, nil
}

// Preferences lists the user's effective setting for every registered type and delivering channel.
func (i *Inbox) Preferences(ctx context.Context, db DBTX, userID string) ([]Preference, error) {
	rows, err := notificationsstore.New(db).UserPreferences(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("notifications: preferences: %w", err)
	}
	names := make([]string, 0, len(i.notifier.types))
	for name := range i.notifier.types {
		names = append(names, name)
	}
	slices.Sort(names)
	var out []Preference
	for _, name := range names {
		t := i.notifier.types[name]
		for _, channel := range i.notifier.channels {
			p := Preference{Type: name, Channel: channel, Enabled: slices.Contains(t.DefaultChannels, channel), Default: true}
			for _, row := range rows {
				if row.Type == name && row.Channel == channel {
					p.Enabled, p.Default = row.Enabled, false
				}
			}
			out = append(out, p)
		}
	}
	return out, nil
}

// SetPreference switches one external channel for one type. The inbox can't be switched off.
func (i *Inbox) SetPreference(ctx context.Context, tx pgx.Tx, userID, typeName, channel string, enabled bool) error {
	if _, ok := i.notifier.types[typeName]; !ok {
		return fmt.Errorf("notifications: unknown type %q", typeName)
	}
	if !slices.Contains(i.notifier.channels, channel) {
		return fmt.Errorf("notifications: unknown channel %q", channel)
	}
	err := notificationsstore.New(tx).UpsertPreference(ctx, notificationsstore.UpsertPreferenceParams{
		UserID: userID, Type: typeName, Channel: channel, Enabled: enabled, Now: timestamp(i.now()),
	})
	if err != nil {
		return fmt.Errorf("notifications: set preference: %w", err)
	}
	return nil
}
