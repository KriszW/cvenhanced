//go:build integration

package alerts_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/discord"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/match"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

const owner = "00000000-0000-7000-8000-000000000001"

// fakeFeed is the listings contract in memory: listings in discovery order, the cursor their index.
type fakeFeed struct {
	mu       sync.Mutex
	listings []listing.Listing
	reads    atomic.Int64
}

func (f *fakeFeed) add(l ...listing.Listing) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listings = append(f.listings, l...)
}

func (f *fakeFeed) DiscoveredAfter(_ context.Context, cursor string, limit int) (listing.Page, error) {
	f.reads.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	from := 0
	if cursor != "" {
		if _, err := fmt.Sscanf(cursor, "at:%d", &from); err != nil {
			return listing.Page{}, listing.ErrBadCursor
		}
	}
	to := min(from+limit, len(f.listings))
	page := listing.Page{Cursor: cursor, Listings: append([]listing.Listing(nil), f.listings[from:to]...)}
	if to > from {
		page.Cursor = fmt.Sprintf("at:%d", to)
	}
	return page, nil
}

func (f *fakeFeed) SearchProfile(context.Context) ([]listing.Term, error) {
	return []listing.Term{
		{Term: "golang", Kind: listing.KindSkill, Skill: "Go"},
		{Term: "backend developer", Kind: listing.KindRole},
	}, nil
}

func (f *fakeFeed) AvailableSkills() []string {
	return []string{"Go", "PostgreSQL", "Docker", "Kubernetes", "TypeScript", "React"}
}

func (f *fakeFeed) CanonicalSkill(term string) (string, bool) {
	switch term {
	case "golang", "go", "Go":
		return "Go", true
	default:
		return "", false
	}
}

func newListing(title string, seed bool) listing.Listing {
	budapest, _ := geo.LookupCity("Budapest", "HU")
	return listing.Listing{
		ID: uuid.Must(uuid.NewV7()), Title: title, Company: "Acme", WorkMode: listing.WorkModeHybrid,
		Cities:   []listing.Place{{Name: "Budapest", Country: "HU", Point: &budapest.Point}},
		Sources:  []listing.Source{{Key: "remoteok", Name: "Remote OK", URL: "https://remoteok.com/remote-jobs/1"}},
		PostedAt: time.Now().UTC().Add(-time.Hour), DiscoveredAt: time.Now().UTC(), Seed: seed,
	}
}

type harness struct {
	db       *dbtest.DB
	feed     *fakeFeed
	notifier *notifications.Notifier
	matcher  *match.Matcher
	now      func() time.Time
}

// setUp migrates a database with the base's notifications and this module, stores the default
// filter and starts matching at the (empty) feed's end.
func setUp(t *testing.T, senders ...notifications.Sender) *harness {
	t.Helper()
	db := dbtest.New(t, notifications.Migrations(), alerts.Migrations())
	h := &harness{db: db, feed: &fakeFeed{}, now: func() time.Time { return time.Now().UTC() }}
	var err error
	h.notifier, err = notifications.NewNotifier(notice.Types(), senders, func() time.Time { return h.now() })
	if err != nil {
		t.Fatal(err)
	}
	h.matcher = match.New(db.Pool, h.feed, h.notify, owner, 0, h.now)
	f, err := filter.Normalize(filter.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := store.SeedFilter(ctx, db.Pool, f, h.now()); err != nil {
		t.Fatal(err)
	}
	if err := h.matcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *harness) notify(ctx context.Context, tx pgx.Tx, notes ...notifications.Notification) error {
	_, err := h.notifier.Notify(ctx, tx, notes...)
	return err
}

func (h *harness) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := h.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (h *harness) cursor(t *testing.T) string {
	t.Helper()
	var position string
	if err := h.db.Pool.QueryRow(context.Background(), `SELECT position FROM alerts.match_cursor`).Scan(&position); err != nil {
		t.Fatal(err)
	}
	return position
}

// Matches go to the inbox with one pending discord delivery; filtered listings and seeded ones
// (A-09) do not; a second run finds nothing new.
func TestMatchingNotifiesEachMatchOnceAndSkipsSeededListings(t *testing.T) {
	sender := &fakeSender{}
	h := setUp(t, sender)
	match1, match2 := newListing("Backend Developer", false), newListing("Senior Golang Engineer", false)
	h.feed.add(match1, newListing("Java Developer", false), newListing("Backend Developer (seeded)", true), match2)

	ctx := context.Background()
	for range 2 {
		if err := h.matcher.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := h.count(t, `SELECT count(*) FROM notification WHERE type = $1 AND user_id = $2`, notice.Type, owner); n != 2 {
		t.Fatalf("%d notifications, want 2", n)
	}
	if n := h.count(t, `SELECT count(*) FROM notification_delivery WHERE channel = 'discord' AND status = 'pending'`); n != 2 {
		t.Errorf("%d pending discord deliveries, want 2", n)
	}
	for _, l := range []listing.Listing{match1, match2} {
		if n := h.count(t, `SELECT count(*) FROM notification WHERE dedupe_key = $1 AND link = $2`, l.ID.String(), notice.Link(l.ID)); n != 1 {
			t.Errorf("listing %s: %d notifications with its id as dedupe key", l.Title, n)
		}
	}
	var raw []byte
	if err := h.db.Pool.QueryRow(ctx, `SELECT data FROM notification WHERE dedupe_key = $1`, match2.ID.String()).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var snap notice.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil || snap.MatchedBy != string(filter.TitleSkill) || snap.Area != "Budapest" {
		t.Errorf("snapshot %+v (%v)", snap, err)
	}
	if h.cursor(t) != "at:4" {
		t.Errorf("cursor %q, want at:4", h.cursor(t))
	}
}

// Matching starts at the feed's end the first time: what was discovered before alerts existed is
// not notified (D-11).
func TestTheFirstStartBeginsAtTheFeedsEnd(t *testing.T) {
	db := dbtest.New(t, notifications.Migrations(), alerts.Migrations())
	feed := &fakeFeed{}
	feed.add(newListing("Backend Developer", false), newListing("Backend Developer", false))
	now := func() time.Time { return time.Now().UTC() }
	m := match.New(db.Pool, feed, func(context.Context, pgx.Tx, ...notifications.Notification) error {
		t.Error("notified a listing from before the first start")
		return nil
	}, owner, 0, now)
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Run(ctx); err != nil {
		t.Fatal(err)
	}
	// A second start keeps the position.
	feed.add(newListing("Backend Developer", false))
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	var position string
	if err := db.Pool.QueryRow(ctx, `SELECT position FROM alerts.match_cursor`).Scan(&position); err != nil || position != "at:2" {
		t.Errorf("position %q (%v), want at:2", position, err)
	}
}

// Runs twice (general rules §7): two runs at once, as two instances or the previous release beside
// this one, notify every match exactly once and leave the cursor at the end.
func TestMatchingRunsTwice(t *testing.T) {
	h := setUp(t, &fakeSender{})
	for i := range 450 {
		h.feed.add(newListing(fmt.Sprintf("Backend Developer %d", i), false))
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- h.matcher.Run(context.Background())
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	// A run that found the cursor taken did nothing; one more run finishes whatever is left.
	if err := h.matcher.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := h.count(t, `SELECT count(*) FROM notification`); n != 450 {
		t.Errorf("%d notifications, want 450", n)
	}
	if n := h.count(t, `SELECT count(DISTINCT dedupe_key) FROM notification`); n != 450 {
		t.Errorf("%d distinct listings notified, want 450", n)
	}
	if h.cursor(t) != "at:450" {
		t.Errorf("cursor %q", h.cursor(t))
	}
}

// The cursor moves in the transaction that writes the notifications: a failure after the
// notifications were written leaves neither, and the next run notifies them once.
func TestTheCursorAndTheNotificationsCommitTogether(t *testing.T) {
	h := setUp(t, &fakeSender{})
	h.feed.add(newListing("Backend Developer", false), newListing("Golang Developer", false))
	failing := match.New(h.db.Pool, h.feed, func(ctx context.Context, tx pgx.Tx, notes ...notifications.Notification) error {
		if err := h.notify(ctx, tx, notes...); err != nil {
			return err
		}
		return errors.New("crash after notifying")
	}, owner, 0, h.now)
	if err := failing.Run(context.Background()); err == nil {
		t.Fatal("the failing run reported success")
	}
	if n := h.count(t, `SELECT count(*) FROM notification`); n != 0 {
		t.Errorf("%d notifications survived the failed run", n)
	}
	if n := h.count(t, `SELECT count(*) FROM notification_delivery`); n != 0 {
		t.Errorf("%d deliveries survived the failed run", n)
	}
	if h.cursor(t) != "" {
		t.Errorf("the cursor moved to %q", h.cursor(t))
	}
	if err := h.matcher.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := h.count(t, `SELECT count(*) FROM notification`); n != 2 {
		t.Errorf("%d notifications after the retry, want 2", n)
	}
}

// A changed filter applies to listings matched after the change (D-11).
func TestAFilterChangeAppliesToLaterListings(t *testing.T) {
	h := setUp(t, &fakeSender{})
	ctx := context.Background()
	h.feed.add(newListing("Senior Backend Developer", false))
	if err := h.matcher.Run(ctx); err != nil {
		t.Fatal(err)
	}
	f, _, err := store.GetFilter(ctx, h.db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	f.Exclusions = []string{"senior"}
	if err := pgx.BeginFunc(ctx, h.db.Pool, func(tx pgx.Tx) error { return store.SaveFilter(ctx, tx, f, h.now()) }); err != nil {
		t.Fatal(err)
	}
	h.feed.add(newListing("Senior Backend Developer", false))
	if err := h.matcher.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if n := h.count(t, `SELECT count(*) FROM notification`); n != 1 {
		t.Errorf("%d notifications, want 1 (the second came after the exclusion)", n)
	}
}

// fakeSender records deliveries (the matching tests never send).
type fakeSender struct{ sent atomic.Int64 }

func (s *fakeSender) Channel() string { return notice.Channel }

func (s *fakeSender) Send(context.Context, notifications.Delivery) error {
	s.sent.Add(1)
	return nil
}

// The base's outbox with this module's retry options and the real Discord sender: "not
// configured" for days, or Discord rate limiting for days, never fails a delivery; the webhook
// file, once created, is used at the next attempt within the hour, without a restart. A permanent
// answer fails it at once.
func TestDeliveryWaitsForTheWebhookAndOnlyPermanentAnswersFail(t *testing.T) {
	var mode atomic.Value
	mode.Store("ok")
	var posts atomic.Int64
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		posts.Add(1)
		switch mode.Load() {
		case "limited":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"retry_after": 3600}`))
		case "gone":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer fake.Close()

	dir := t.TempDir()
	db := dbtest.New(t, notifications.Migrations(), alerts.Migrations())
	ctx := context.Background()
	clock := time.Now().UTC()
	now := func() time.Time { return clock }
	sender := discord.New(discord.Config{SecretsDir: dir, MessagesPerMinute: 6000, Now: now}, messages.English(),
		func(ctx context.Context, at time.Time, result string) error {
			return store.RecordAttempt(ctx, db.Pool, at, result)
		})
	notifier, err := notifications.NewNotifier(notice.Types(), []notifications.Sender{sender}, now)
	if err != nil {
		t.Fatal(err)
	}
	dispatcher := notifications.NewDispatcher(alerts.Delivery, db.Pool, notifier, []notifications.Sender{sender}, zap.NewNop())

	queue := func() uuid.UUID {
		l := newListing("Backend Developer", false)
		r := filter.Result{Matched: true, Reason: filter.TitleRole}
		err := pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
			_, err := notifier.Notify(ctx, tx, notice.Notification(owner, notice.New(l, r)))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return l.ID
	}
	state := func(id uuid.UUID) (status string, attempts int, lastError string) {
		t.Helper()
		err := db.Pool.QueryRow(ctx, `SELECT d.status, d.attempts, coalesce(d.last_error, '') FROM notification_delivery d
			JOIN notification n ON n.id = d.notification_id WHERE n.dedupe_key = $1`, id.String()).Scan(&status, &attempts, &lastError)
		if err != nil {
			t.Fatal(err)
		}
		return status, attempts, lastError
	}
	// days runs the dispatcher once an hour (the retry cap) for that many days of the fake clock.
	days := func(n int) {
		for range n * 24 {
			clock = clock.Add(time.Hour + time.Minute)
			if err := dispatcher.Run(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}

	waiting := queue()
	days(5)
	if status, attempts, code := state(waiting); status != "pending" || code != discord.ResultNotConfigured || attempts < 100 {
		t.Fatalf("after 5 days without a webhook: %s after %d attempts (%s), want pending not_configured", status, attempts, code)
	}
	if posts.Load() != 0 {
		t.Fatalf("%d requests without a webhook", posts.Load())
	}

	// The user creates the file: the next attempt (within the hour) sends it.
	if err := os.WriteFile(filepath.Join(dir, discord.WebhookKey), []byte(fake.URL), 0o600); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Hour + time.Minute)
	if err := dispatcher.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := state(waiting); status != "sent" {
		t.Fatalf("after the webhook file appeared: %s, want sent", status)
	}

	mode.Store("gone")
	gone := queue()
	clock = clock.Add(time.Minute)
	if err := dispatcher.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if status, attempts, code := state(gone); status != "failed" || attempts != 1 || code != discord.ResultWebhookNotFound {
		t.Errorf("a webhook Discord does not know: %s after %d attempts (%s), want failed webhook_not_found", status, attempts, code)
	}

	mode.Store("limited")
	limited := queue()
	days(3)
	if status, attempts, code := state(limited); status != "pending" || code != discord.ResultRateLimited || attempts < 50 {
		t.Fatalf("rate limited for 3 days: %s after %d attempts (%s), want pending rate_limited", status, attempts, code)
	}

	at, result, err := store.LastAttempt(ctx, db.Pool)
	if err != nil || at.IsZero() || result != discord.ResultRateLimited {
		t.Errorf("last attempt %v %q (%v)", at, result, err)
	}
	counts, err := store.DeliveryCounts(ctx, db.Pool, notice.Type, notice.Channel)
	if err != nil || counts.Sent != 1 || counts.Pending != 1 || counts.Failed != 1 {
		t.Errorf("counts %+v (%v)", counts, err)
	}
}

// TestAlertInboxIsolatedFromReminders proves the alerts inbox store helpers read and mark only
// alerts.listing_matched rows even when jobs reminders share the notification table for the same user.
func TestAlertInboxIsolatedFromReminders(t *testing.T) {
	db := dbtest.New(t, notifications.Migrations(), alerts.Migrations())
	ctx := context.Background()
	now := func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC) }
	types := append(notice.Types(), notifications.Type{Name: "jobs.reminder.deadline"})
	notifier, err := notifications.NewNotifier(types, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	l := newListing("Go Developer", false)
	var alertID, reminderID uuid.UUID
	err = pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		gotA, err := notifier.Notify(ctx, tx, notice.Notification(owner, notice.New(l, filter.Result{Matched: true, Reason: filter.TitleRole})))
		if err != nil {
			return err
		}
		alertID = gotA[0]
		gotR, err := notifier.Notify(ctx, tx, notifications.Notification{
			UserID: owner, Type: "jobs.reminder.deadline", Title: "Deadline soon", Link: "/jobs",
		})
		if err != nil {
			return err
		}
		reminderID = gotR[0]
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	page, err := store.ListInbox(ctx, db.Pool, owner, notice.Type, uuid.Nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != alertID {
		t.Fatalf("ListInbox returned %d items, want only alert %s", len(page.Items), alertID)
	}
	unread, err := store.UnreadInboxCount(ctx, db.Pool, owner, notice.Type)
	if err != nil || unread != 1 {
		t.Fatalf("UnreadInboxCount = %d (%v), want 1", unread, err)
	}

	err = pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		n, err := store.MarkAllInboxRead(ctx, tx, owner, notice.Type, now())
		if err != nil {
			return err
		}
		if n != 1 {
			t.Errorf("MarkAllInboxRead affected %d rows, want 1", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var reminderRead *time.Time
	if err := db.Pool.QueryRow(ctx, `SELECT read_at FROM notification WHERE id = $1`, reminderID).Scan(&reminderRead); err != nil {
		t.Fatal(err)
	}
	if reminderRead != nil {
		t.Errorf("reminder %s was unexpectedly marked read: %v", reminderID, reminderRead)
	}
}
