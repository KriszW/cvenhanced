// Package notifications is the optional in-app inbox with an outbox for external channels
// (general rules, section 11).
//
// Every user-facing message is a row in the inbox (the source of truth). Producers call
// Notifier.Notify inside their command's transaction, so a rolled-back command notifies nobody and
// a committed one always does. For every external channel the user has switched on for that
// notification type, Notify also writes an outbox row; the delivery job (on package jobs) sends
// them through the channel's Sender with retries and backoff. The inbox is always on.
//
// The package ships no concrete channel (email, push, Discord): a service registers Senders.
package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	notificationsstore "github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const instrumentationName = "github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"

// DBTX is a pool, a connection or a transaction.
type DBTX = notificationsstore.DBTX

// Type is a kind of notification, e.g. "dispenser.bottle_low". DefaultChannels are the external
// channels on for users who haven't chosen; users switch channels per type with SetPreference.
type Type struct {
	Name            string
	DefaultChannels []string
}

// Notification is what a producer sends to one user.
type Notification struct {
	UserID string
	Type   string
	Title  string
	Body   string
	// Link is a same-origin path the notification opens, e.g. /dispensers/3.
	Link string
	// Data is extra JSON for the frontend or the sender (nil for none).
	Data any
	// DedupeKey makes Notify idempotent per user: a second notification with the same key is
	// ignored (no inbox row, no delivery). Use it when the producer may run twice.
	DedupeKey string
}

// Notifier writes notifications. It is safe for concurrent use.
type Notifier struct {
	types    map[string]Type
	channels []string // channels that have a Sender, sorted
	now      func() time.Time
	tracer   trace.Tracer
	created  metric.Int64Counter
	queued   metric.Int64Counter
}

// NewNotifier knows the notification types and the channels that can deliver.
func NewNotifier(types []Type, senders []Sender, now func() time.Time) (*Notifier, error) {
	n := &Notifier{types: map[string]Type{}, now: now, tracer: otel.Tracer(instrumentationName)}
	for _, t := range types {
		if t.Name == "" {
			return nil, errors.New("notifications: a type needs a name")
		}
		if _, dup := n.types[t.Name]; dup {
			return nil, fmt.Errorf("notifications: type %q registered twice", t.Name)
		}
		n.types[t.Name] = t
	}
	for _, s := range senders {
		if s.Channel() == "" || slices.Contains(n.channels, s.Channel()) {
			return nil, fmt.Errorf("notifications: sender channel %q empty or registered twice", s.Channel())
		}
		n.channels = append(n.channels, s.Channel())
	}
	slices.Sort(n.channels)
	meter := otel.Meter(instrumentationName)
	n.created, _ = meter.Int64Counter(telemetry.MetricName("notifications_created"),
		metric.WithDescription("Committed inbox notifications, by type"))
	n.queued, _ = meter.Int64Counter(telemetry.MetricName("notifications_deliveries_queued"),
		metric.WithDescription("Committed outbox rows, by type and channel"))
	return n, nil
}

// Notify writes the notifications in tx, which must be the producing command's transaction
// (database.InTx). It returns the inbox ids (uuid.Nil for one skipped by its DedupeKey).
func (n *Notifier) Notify(ctx context.Context, tx pgx.Tx, notes ...Notification) (ids []uuid.UUID, err error) {
	ctx, span := n.tracer.Start(ctx, "notifications notify", trace.WithAttributes(attribute.Int("notifications.count", len(notes))))
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		span.End()
	}()

	q := notificationsstore.New(tx)
	now := n.now()
	for _, note := range notes {
		t, ok := n.types[note.Type]
		if !ok {
			return nil, fmt.Errorf("notifications: unknown type %q", note.Type)
		}
		if note.UserID == "" || note.Title == "" {
			return nil, fmt.Errorf("notifications: %s needs a user and a title", note.Type)
		}
		if note.Link != "" && !isLocalPath(note.Link) {
			return nil, fmt.Errorf("notifications: %s link must be a same-origin path", note.Type)
		}
		data := []byte("{}")
		if note.Data != nil {
			if data, err = json.Marshal(note.Data); err != nil {
				return nil, fmt.Errorf("notifications: encode %s data: %w", note.Type, err)
			}
		}
		id, err := uuid.NewV7()
		if err != nil {
			return nil, err
		}
		_, err = q.InsertNotification(ctx, notificationsstore.InsertNotificationParams{
			ID: pgUUID(id), UserID: note.UserID, Type: note.Type, Title: note.Title, Body: note.Body,
			Link: text(note.Link), Data: data, DedupeKey: text(note.DedupeKey),
		})
		if errors.Is(err, pgx.ErrNoRows) { // the dedupe key was used before
			ids = append(ids, uuid.Nil)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("notifications: insert %s: %w", note.Type, err)
		}

		channels, err := n.enabledChannels(ctx, q, note.UserID, t)
		if err != nil {
			return nil, err
		}
		for _, channel := range channels {
			if err := q.InsertDelivery(ctx, notificationsstore.InsertDeliveryParams{
				NotificationID: pgUUID(id), Channel: channel, NextAttemptAt: timestamp(now),
			}); err != nil {
				return nil, fmt.Errorf("notifications: queue %s/%s: %w", note.Type, channel, err)
			}
		}
		ids = append(ids, id)

		typeName := note.Type
		database.AfterCommit(ctx, func() {
			n.created.Add(ctx, 1, metric.WithAttributes(attribute.String("type", typeName)))
			for _, channel := range channels {
				n.queued.Add(ctx, 1, metric.WithAttributes(attribute.String("type", typeName), attribute.String("channel", channel)))
			}
		})
	}
	return ids, nil
}

// enabledChannels are the channels with a Sender that the user has on for t (their preference,
// else the type's default).
func (n *Notifier) enabledChannels(ctx context.Context, q *notificationsstore.Queries, userID string, t Type) ([]string, error) {
	if len(n.channels) == 0 {
		return nil, nil
	}
	prefs, err := q.TypePreferences(ctx, notificationsstore.TypePreferencesParams{UserID: userID, Type: t.Name})
	if err != nil {
		return nil, fmt.Errorf("notifications: read preferences: %w", err)
	}
	var out []string
	for _, channel := range n.channels {
		if channelEnabled(t, channel, prefs) {
			out = append(out, channel)
		}
	}
	return out, nil
}

func channelEnabled(t Type, channel string, prefs []notificationsstore.TypePreferencesRow) bool {
	for _, p := range prefs {
		if p.Channel == channel {
			return p.Enabled
		}
	}
	return slices.Contains(t.DefaultChannels, channel)
}

func isLocalPath(p string) bool {
	return len(p) > 0 && p[0] == '/' && (len(p) == 1 || (p[1] != '/' && p[1] != '\\'))
}

func pgUUID(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func timestamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }
