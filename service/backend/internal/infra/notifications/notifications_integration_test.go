//go:build integration

package notifications_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications/notificationstest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

const (
	bottleLow = "dispenser.bottle_low" // email on by default
	refilled  = "dispenser.refilled"   // inbox only by default
)

type env struct {
	db         *dbtest.DB
	email      *notificationstest.Sender
	push       *notificationstest.Sender
	notifier   *notifications.Notifier
	inbox      *notifications.Inbox
	dispatcher *notifications.Dispatcher
	logs       *observer.ObservedLogs
	offset     atomic.Int64
}

func newEnv(t *testing.T, cfg notifications.DeliveryConfig) *env {
	t.Helper()
	return newEnvWithClock(t, cfg, nil)
}

// newEnvWithClock uses now as the notifier's clock; nil means a clock the test moves with advance.
func newEnvWithClock(t *testing.T, cfg notifications.DeliveryConfig, now func() time.Time) *env {
	t.Helper()
	e := &env{db: dbtest.New(t, notifications.Migrations()), email: notificationstest.NewSender("email"), push: notificationstest.NewSender("push")}
	if now == nil {
		now = func() time.Time { return time.Now().UTC().Add(time.Duration(e.offset.Load())) }
	}
	senders := []notifications.Sender{e.email, e.push}
	var err error
	e.notifier, err = notifications.NewNotifier([]notifications.Type{
		{Name: bottleLow, DefaultChannels: []string{"email"}},
		{Name: refilled},
	}, senders, now)
	if err != nil {
		t.Fatal(err)
	}
	e.inbox = notifications.NewInbox(e.notifier)
	core, logs := observer.New(zapcore.DebugLevel)
	e.logs = logs
	if cfg.RetryBase == 0 {
		cfg.RetryBase = time.Minute
	}
	e.dispatcher = notifications.NewDispatcher(cfg, e.db.Pool, e.notifier, senders, zap.New(core))
	return e
}

func (e *env) advance(d time.Duration) { e.offset.Add(int64(d)) }

func (e *env) notify(t *testing.T, notes ...notifications.Notification) []uuid.UUID {
	t.Helper()
	var ids []uuid.UUID
	err := database.InTx(context.Background(), e.db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		ids, err = e.notifier.Notify(ctx, tx, notes...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func (e *env) run(t *testing.T) {
	t.Helper()
	if err := e.dispatcher.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *env) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type delivery struct {
	status    string
	attempts  int
	lastError *string
}

func (e *env) deliveries(t *testing.T) map[string]delivery {
	t.Helper()
	rows, err := e.db.Pool.Query(context.Background(), "SELECT channel, status, attempts, last_error FROM notification_delivery")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]delivery{}
	for rows.Next() {
		var channel string
		var d delivery
		if err := rows.Scan(&channel, &d.status, &d.attempts, &d.lastError); err != nil {
			t.Fatal(err)
		}
		out[channel] = d
	}
	return out
}

func lowBottle(user string) notifications.Notification {
	return notifications.Notification{UserID: user, Type: bottleLow, Title: "Bottle low", Body: "Bay 2 is at 10%",
		Link: "/dispensers/3", Data: map[string]int{"bay": 2, "level": 10}}
}

// The producer's command writes its change, its audit record and its notification in one
// transaction: a rollback leaves nothing to deliver.
func TestNotifyIsPartOfTheCommand(t *testing.T) {
	e := newEnv(t, notifications.DeliveryConfig{})
	info := telemetry.Info{Service: "test", Environment: "test"}
	tel, err := telemetry.New(context.Background(), info, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	writer := audit.NewWriter(info, zap.NewNop(), tel)
	command := func(fail bool) error {
		return database.InTx(context.Background(), e.db.Pool, func(ctx context.Context, tx pgx.Tx) error {
			if err := writer.Record(ctx, tx, audit.Entry{Action: "dispenser.level", TargetType: "dispenser", TargetID: "3"}); err != nil {
				return err
			}
			if _, err := e.notifier.Notify(ctx, tx, lowBottle("alice")); err != nil {
				return err
			}
			if fail {
				return errors.New("command failed after notifying")
			}
			return nil
		})
	}
	if err := command(true); err == nil {
		t.Fatal("expected the failure")
	}
	if n := e.count(t, "SELECT count(*) FROM notification") + e.count(t, "SELECT count(*) FROM notification_delivery"); n != 0 {
		t.Fatalf("rolled-back command left %d rows", n)
	}
	e.run(t)
	if len(e.email.Sent()) != 0 {
		t.Fatal("a rolled-back command was delivered")
	}

	if err := command(false); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, "SELECT count(*) FROM audit_log"); n != 1 {
		t.Errorf("%d audit records", n)
	}
	got := e.deliveries(t)
	if len(got) != 1 || got["email"].status != "pending" {
		t.Errorf("outbox = %+v, want one pending email (push is off by default)", got)
	}
	e.run(t)
	sent := e.email.Sent()
	if len(sent) != 1 || sent[0].UserID != "alice" || sent[0].Title != "Bottle low" || sent[0].Attempt != 1 || sent[0].Link != "/dispensers/3" {
		t.Fatalf("sent = %+v", sent)
	}
	if d := e.deliveries(t)["email"]; d.status != "sent" || d.lastError != nil {
		t.Errorf("delivery = %+v", d)
	}
	e.run(t) // nothing left: no second send
	if len(e.email.Sent()) != 1 {
		t.Error("sent twice")
	}
}

func TestPreferencesControlExternalChannelsOnly(t *testing.T) {
	e := newEnv(t, notifications.DeliveryConfig{})
	ctx := context.Background()
	err := database.InTx(ctx, e.db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		if err := e.inbox.SetPreference(ctx, tx, "alice", bottleLow, "email", false); err != nil {
			return err
		}
		return e.inbox.SetPreference(ctx, tx, "alice", refilled, "push", true)
	})
	if err != nil {
		t.Fatal(err)
	}
	e.notify(t, lowBottle("alice"), notifications.Notification{UserID: "alice", Type: refilled, Title: "Refilled"}, lowBottle("bob"))

	if n := e.count(t, "SELECT count(*) FROM notification WHERE user_id = 'alice'"); n != 2 {
		t.Errorf("alice's inbox has %d, want 2 (the inbox is always on)", n)
	}
	var channels []string
	rows, _ := e.db.Pool.Query(ctx, `SELECT n.user_id || ':' || n.type || ':' || d.channel FROM notification_delivery d
		JOIN notification n ON n.id = d.notification_id ORDER BY 1`)
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		channels = append(channels, s)
	}
	want := []string{"alice:dispenser.refilled:push", "bob:dispenser.bottle_low:email"}
	if !slices.Equal(channels, want) {
		t.Errorf("outbox = %v, want %v", channels, want)
	}

	prefs, err := e.inbox.Preferences(ctx, e.db.Pool, "alice")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range prefs {
		got = append(got, p.Type+"/"+p.Channel+"="+map[bool]string{true: "on", false: "off"}[p.Enabled]+map[bool]string{true: "(default)", false: ""}[p.Default])
	}
	wantPrefs := []string{"dispenser.bottle_low/email=off", "dispenser.bottle_low/push=off(default)",
		"dispenser.refilled/email=off(default)", "dispenser.refilled/push=on"}
	if !slices.Equal(got, wantPrefs) {
		t.Errorf("preferences = %v, want %v", got, wantPrefs)
	}
	for _, bad := range [][2]string{{"x.y", "email"}, {bottleLow, "inbox"}} {
		err := database.InTx(ctx, e.db.Pool, func(ctx context.Context, tx pgx.Tx) error {
			return e.inbox.SetPreference(ctx, tx, "alice", bad[0], bad[1], false)
		})
		if err == nil {
			t.Errorf("SetPreference(%v) accepted", bad)
		}
	}
}

// A channel switched off after the notification was queued is not sent (re-checked under lock).
func TestSwitchedOffBeforeDeliveryIsCancelled(t *testing.T) {
	e := newEnv(t, notifications.DeliveryConfig{})
	e.notify(t, lowBottle("alice"))
	err := database.InTx(context.Background(), e.db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		return e.inbox.SetPreference(ctx, tx, "alice", bottleLow, "email", false)
	})
	if err != nil {
		t.Fatal(err)
	}
	e.run(t)
	if len(e.email.Sent()) != 0 || e.deliveries(t)["email"].status != "cancelled" {
		t.Errorf("sent %d, delivery %+v", len(e.email.Sent()), e.deliveries(t)["email"])
	}
}

func TestDedupeKey(t *testing.T) {
	e := newEnv(t, notifications.DeliveryConfig{})
	note := lowBottle("alice")
	note.DedupeKey = "bottle-low:d3:bay2:2026-11-17"
	first := e.notify(t, note)
	second := e.notify(t, note)
	if first[0] == uuid.Nil || second[0] != uuid.Nil {
		t.Errorf("ids %v then %v", first, second)
	}
	other := note
	other.UserID = "bob"
	if e.notify(t, other)[0] == uuid.Nil {
		t.Error("the key is per user")
	}
	if n := e.count(t, "SELECT count(*) FROM notification_delivery"); n != 2 {
		t.Errorf("%d deliveries", n)
	}
}

func TestRetriesAndPermanentFailures(t *testing.T) {
	e := newEnv(t, notifications.DeliveryConfig{MaxAttempts: 3, RetryBase: time.Minute})
	payload := "Bay 2 is at 10%"
	e.email.SetFail(func(d notifications.Delivery) error {
		return notifications.Temporary("rate_limited", errors.New("rejected: "+d.Body))
	})
	e.notify(t, lowBottle("alice"))

	e.run(t)
	d := e.deliveries(t)["email"]
	if d.status != "pending" || d.attempts != 1 || d.lastError == nil || *d.lastError != "rate_limited" {
		t.Fatalf("after one failure: %+v", d)
	}
	e.run(t) // not due yet
	if d := e.deliveries(t)["email"]; d.attempts != 1 {
		t.Errorf("retried before the backoff: %+v", d)
	}
	e.advance(61 * time.Second)
	e.run(t)
	if d := e.deliveries(t)["email"]; d.attempts != 2 || d.status != "pending" {
		t.Errorf("second attempt: %+v", d)
	}
	e.advance(121 * time.Second)
	e.run(t)
	if d := e.deliveries(t)["email"]; d.attempts != 3 || d.status != "failed" || *d.lastError != "rate_limited" {
		t.Errorf("after max attempts: %+v", d)
	}

	// A permanent error fails at once. Error fields never hold the content.
	e.email.SetFail(func(notifications.Delivery) error {
		return notifications.Permanent("no_address", errors.New("no mail for alice"))
	})
	e.notify(t, lowBottle("carol"))
	e.run(t)
	var status, lastError string
	var attempts int
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT d.status, d.attempts, d.last_error FROM notification_delivery d
		JOIN notification n ON n.id = d.notification_id WHERE n.user_id = 'carol'`).Scan(&status, &attempts, &lastError); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || attempts != 1 || lastError != "no_address" {
		t.Errorf("permanent failure: %s after %d, %q", status, attempts, lastError)
	}
	if n := e.count(t, "SELECT count(*) FROM notification_delivery WHERE last_error LIKE '%' || $1 || '%'", payload); n != 0 {
		t.Error("an error field holds the message content")
	}
}

// Two job runs (e.g. the old and the new release during a deploy) never send one delivery twice.
func TestTwoRunsAtOnceSendEachDeliveryOnce(t *testing.T) {
	e := newEnv(t, notifications.DeliveryConfig{BatchSize: 3})
	e.email.Delay = 10 * time.Millisecond
	var notes []notifications.Notification
	for i := range 30 {
		notes = append(notes, lowBottle("user-"+string(rune('a'+i))))
	}
	e.notify(t, notes...)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.dispatcher.Run(context.Background())
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	sent := e.email.Sent()
	seen := map[int64]int{}
	for _, d := range sent {
		seen[d.ID]++
	}
	if len(sent) != 30 || len(seen) != 30 {
		t.Errorf("sent %d deliveries for %d distinct rows, want 30 each", len(sent), len(seen))
	}
	if n := e.count(t, "SELECT count(*) FROM notification_delivery WHERE status = 'sent' AND attempts = 1"); n != 30 {
		t.Errorf("%d rows sent on the first attempt", n)
	}
}

// A run that outlives its lease loses the row to another run; its late result is not written.
func TestExpiredLeaseIsTakenOver(t *testing.T) {
	e := newEnv(t, notifications.DeliveryConfig{Lease: 20 * time.Minute})
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	e.email.SetFail(func(notifications.Delivery) error {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		return nil
	})
	e.notify(t, lowBottle("alice"))

	done := make(chan error, 1)
	go func() { done <- e.dispatcher.Run(context.Background()) }()
	<-started
	e.advance(21 * time.Minute) // the first run's lease is over
	e.run(t)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	d := e.deliveries(t)["email"]
	if d.status != "sent" || d.attempts != 2 || len(e.email.Sent()) != 2 {
		t.Errorf("delivery %+v, sends %d", d, len(e.email.Sent()))
	}
	if e.logs.FilterMessage("notification delivery: record result").Len() != 1 {
		t.Error("the stale run's result was not refused")
	}
}

func TestInbox(t *testing.T) {
	e := newEnv(t, notifications.DeliveryConfig{})
	ctx := context.Background()
	var ids []uuid.UUID
	for range 5 {
		ids = append(ids, e.notify(t, lowBottle("alice"))...)
	}
	bobs := e.notify(t, lowBottle("bob"))

	page, err := e.inbox.List(ctx, e.db.Pool, "alice", uuid.Nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	var listed []uuid.UUID
	for {
		for _, item := range page.Items {
			listed = append(listed, item.ID)
			if item.Title != "Bottle low" || item.Link != "/dispensers/3" || !strings.Contains(string(item.Data), `"level": 10`) || item.ReadAt != nil {
				t.Errorf("item = %+v", item)
			}
		}
		if page.Next == uuid.Nil {
			break
		}
		if page, err = e.inbox.List(ctx, e.db.Pool, "alice", page.Next, 2); err != nil {
			t.Fatal(err)
		}
	}
	want := slices.Clone(ids)
	slices.Reverse(want)
	if !slices.Equal(listed, want) {
		t.Errorf("paged %v, want newest first %v", listed, want)
	}

	unread := func(user string) int64 {
		n, err := e.inbox.UnreadCount(ctx, e.db.Pool, user)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if unread("alice") != 5 {
		t.Fatalf("unread = %d", unread("alice"))
	}
	var changed int64
	err = database.InTx(ctx, e.db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		changed, err = e.inbox.MarkRead(ctx, tx, "alice", ids[0], ids[1], bobs[0]) // bob's id is ignored
		return err
	})
	if err != nil || changed != 2 || unread("alice") != 3 || unread("bob") != 1 {
		t.Errorf("mark read: changed %d, alice %d, bob %d, %v", changed, unread("alice"), unread("bob"), err)
	}
	err = database.InTx(ctx, e.db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		changed, err = e.inbox.MarkAllRead(ctx, tx, "alice")
		return err
	})
	if err != nil || changed != 3 || unread("alice") != 0 || unread("bob") != 1 {
		t.Errorf("mark all read: changed %d, %v", changed, err)
	}
	page, _ = e.inbox.List(ctx, e.db.Pool, "alice", uuid.Nil, 0)
	if len(page.Items) != 5 || page.Items[0].ReadAt == nil || page.Items[0].ReadAt.Location() != time.UTC {
		t.Errorf("after reading: %+v", page.Items[0])
	}
}

// A service without the module has no notification tables.
func TestServicesWithoutTheModuleHaveNoTables(t *testing.T) {
	db := dbtest.New(t)
	var n int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM pg_tables WHERE tablename LIKE 'notification%'").Scan(&n); err != nil || n != 0 {
		t.Errorf("%d notification tables, %v", n, err)
	}
}
