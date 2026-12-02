//go:build integration

package alerts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/digest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/match"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// digestHarness is the matching and the digest job on one fake clock, with the Discord switches
// the delivery setting gives.
type digestHarness struct {
	*harness
	mu    sync.Mutex
	clock time.Time
	inbox *notifications.Inbox
	job   *digest.Job
}

func (h *digestHarness) at(s string) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	h.mu.Lock()
	h.clock = t
	h.mu.Unlock()
}

func (h *digestHarness) time() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.clock
}

// setUpDigest starts at 2026-11-28 12:00 UTC with the delivery setting d.
func setUpDigest(t *testing.T, d filter.Delivery) *digestHarness {
	t.Helper()
	h := &digestHarness{}
	h.at("2026-11-28T12:00:00Z")
	h.harness = setUp(t, &fakeSender{})
	h.now = h.time
	h.matcher = match.New(h.db.Pool, h.feed, h.notify, owner, 0, h.time)
	var err error
	h.notifier, err = notifications.NewNotifier(notice.Types(), []notifications.Sender{&fakeSender{}}, h.time)
	if err != nil {
		t.Fatal(err)
	}
	h.inbox = notifications.NewInbox(h.notifier)
	h.job = digest.New(h.db.Pool, h.notifier.Notify, func(ctx context.Context, tx pgx.Tx, userID string, ids ...uuid.UUID) error {
		_, err := h.inbox.MarkRead(ctx, tx, userID, ids...)
		return err
	}, messages.English(), owner, h.time)
	ctx := context.Background()
	if err := h.job.Start(ctx); err != nil {
		t.Fatal(err)
	}
	h.setDelivery(t, d)
	return h
}

// setDelivery stores the setting and its Discord switches, as PUT /api/v1/alerts/filter does.
func (h *digestHarness) setDelivery(t *testing.T, d filter.Delivery) {
	t.Helper()
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, h.db.Pool, func(tx pgx.Tx) error {
		f, _, err := store.LockFilter(ctx, tx)
		if err != nil {
			return err
		}
		f.Delivery = d
		if err := store.SaveFilter(ctx, tx, f, h.time()); err != nil {
			return err
		}
		return alerts.Preferences(h.inbox, owner)(ctx, tx, d)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (h *digestHarness) match(t *testing.T, titles ...string) {
	t.Helper()
	for _, title := range titles {
		h.feed.add(newListing(title, false))
	}
	if err := h.matcher.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (h *digestHarness) run(t *testing.T) {
	t.Helper()
	if err := h.job.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (h *digestHarness) digests(t *testing.T) []notice.Digest {
	t.Helper()
	rows, err := h.db.Pool.Query(context.Background(), `SELECT data FROM notification WHERE type = $1 ORDER BY id`, notice.DigestType)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []notice.Digest
	for rows.Next() {
		var raw []byte
		var d notice.Digest
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func digestAt(at, zone string, mode string) filter.Delivery {
	return filter.Delivery{Mode: mode, DigestTime: at, TimeZone: zone}
}

// The daily digest: at 08:00 Budapest the matches since the last digest become one notification,
// read at once, with its Discord delivery; the next day holds only what matched since.
func TestTheDigestCollectsTheDaysMatches(t *testing.T) {
	h := setUpDigest(t, digestAt("08:00", "Europe/Budapest", filter.ModeDigest))
	h.match(t, "Backend Developer", "Golang Developer")
	h.run(t) // 12:00: today's 08:00 was before the first start
	if n := len(h.digests(t)); n != 0 {
		t.Fatalf("%d digests before the first digest time", n)
	}

	h.at("2026-11-29T06:59:00Z") // 07:59 in Budapest
	h.run(t)
	if n := len(h.digests(t)); n != 0 {
		t.Fatalf("%d digests a minute early", n)
	}
	h.at("2026-11-29T07:00:30Z")
	h.run(t)
	got := h.digests(t)
	if len(got) != 1 || got[0].Day != "2026-11-29" || len(got[0].Listings) != 2 || got[0].Listings[0].Title != "Backend Developer" {
		t.Fatalf("digests %+v", got)
	}
	if !got[0].Until.Equal(time.Date(2026, 11, 29, 7, 0, 0, 0, time.UTC)) || !got[0].Since.Equal(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("period %s to %s", got[0].Since, got[0].Until)
	}
	if n := h.count(t, `SELECT count(*) FROM notification WHERE type = $1 AND read_at IS NOT NULL AND link = '/alerts'
		AND dedupe_key = 'digest:2026-11-29'`, notice.DigestType); n != 1 {
		t.Error("the digest is not read, linked to the Alerts page and keyed by its day")
	}
	if n := h.count(t, `SELECT count(*) FROM notification_delivery d JOIN notification n ON n.id = d.notification_id
		WHERE n.type = $1 AND d.channel = 'discord' AND d.status = 'pending'`, notice.DigestType); n != 1 {
		t.Errorf("%d digest deliveries, want 1", n)
	}
	// The inbox has every match, and the per-listing Discord messages are off.
	if n := h.count(t, `SELECT count(*) FROM notification WHERE type = $1`, notice.Type); n != 2 {
		t.Errorf("%d matches in the inbox, want 2", n)
	}
	if n := h.count(t, `SELECT count(*) FROM notification_delivery d JOIN notification n ON n.id = d.notification_id WHERE n.type = $1`, notice.Type); n != 0 {
		t.Errorf("%d per-listing deliveries in digest mode", n)
	}

	h.at("2026-11-29T10:00:00Z")
	h.match(t, "Senior Golang Engineer")
	h.run(t)
	h.at("2026-11-30T07:01:00Z")
	h.run(t)
	got = h.digests(t)
	if len(got) != 2 || len(got[1].Listings) != 1 || got[1].Listings[0].Title != "Senior Golang Engineer" || got[1].Day != "2026-11-30" {
		t.Fatalf("second day %+v", got)
	}
}

// A day without matches sends nothing; the next day's digest does not reach back past it.
func TestADayWithoutMatchesSendsNothing(t *testing.T) {
	h := setUpDigest(t, digestAt("08:00", "Europe/Budapest", filter.ModeDigest))
	h.at("2026-11-29T07:05:00Z")
	h.run(t)
	if n := len(h.digests(t)); n != 0 {
		t.Fatalf("%d digests on a day without matches", n)
	}
	h.at("2026-11-29T09:00:00Z")
	h.match(t, "Backend Developer")
	h.at("2026-11-30T07:05:00Z")
	h.run(t)
	got := h.digests(t)
	if len(got) != 1 || !got[0].Since.Equal(time.Date(2026, 11, 29, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v", got)
	}
}

// Down over two digest times: the next run sends one digest with everything, not two.
func TestAMissedDayAfterDowntimeSendsOnce(t *testing.T) {
	h := setUpDigest(t, digestAt("08:00", "Europe/Budapest", filter.ModeDigest))
	h.match(t, "Backend Developer")
	h.at("2026-11-28T20:00:00Z")
	h.match(t, "Golang Developer")
	// The app was off from the evening of the 28th to 10:00 on the 30th.
	h.at("2026-11-30T09:00:00Z")
	h.run(t)
	h.at("2026-11-30T09:01:00Z")
	h.run(t)
	got := h.digests(t)
	if len(got) != 1 || got[0].Day != "2026-11-30" || len(got[0].Listings) != 2 {
		t.Fatalf("after the downtime: %+v", got)
	}
}

// Runs twice (general rules §7): runs at once write one digest; a run again writes nothing more.
func TestTheDigestRunsTwice(t *testing.T) {
	h := setUpDigest(t, digestAt("08:00", "Europe/Budapest", filter.ModeBoth))
	for i := range 30 {
		h.feed.add(newListing(fmt.Sprintf("Backend Developer %d", i), false))
	}
	if err := h.matcher.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.at("2026-11-29T07:10:00Z")
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- h.job.Run(context.Background())
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	h.run(t)
	got := h.digests(t)
	if len(got) != 1 || len(got[0].Listings) != 30 {
		t.Fatalf("%d digests (%+v)", len(got), got)
	}
	// Both: each listing has its own Discord delivery too.
	if n := h.count(t, `SELECT count(*) FROM notification_delivery d JOIN notification n ON n.id = d.notification_id WHERE n.type = $1`, notice.Type); n != 30 {
		t.Errorf("%d per-listing deliveries in both mode, want 30", n)
	}
	if n := h.count(t, `SELECT count(*) FROM alerts.digest_item`); n != 0 {
		t.Errorf("%d items still queued", n)
	}
}

// Switching the mode switches the base's per-type Discord preferences (D-29): instant, per-listing
// on and no digest; digest, the reverse; back to instant, the queue is dropped and nothing goes
// out as a digest.
func TestSwitchingTheMode(t *testing.T) {
	h := setUpDigest(t, filter.DefaultDelivery())
	deliveries := func(typeName string) int {
		return h.count(t, `SELECT count(*) FROM notification_delivery d JOIN notification n ON n.id = d.notification_id WHERE n.type = $1`, typeName)
	}
	h.match(t, "Backend Developer")
	if deliveries(notice.Type) != 1 || h.count(t, `SELECT count(*) FROM alerts.digest_item`) != 0 {
		t.Fatal("instant: want one per-listing delivery and nothing queued for a digest")
	}

	h.setDelivery(t, digestAt("08:00", "Europe/Budapest", filter.ModeDigest))
	h.match(t, "Golang Developer")
	if deliveries(notice.Type) != 1 || h.count(t, `SELECT count(*) FROM alerts.digest_item`) != 1 {
		t.Fatal("digest: want no new per-listing delivery and the match queued")
	}
	prefs, err := h.inbox.Preferences(context.Background(), h.db.Pool, owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range prefs {
		if want := p.Type == notice.DigestType; p.Enabled != want || p.Default {
			t.Errorf("preference %+v, want enabled %v and chosen", p, want)
		}
	}

	h.setDelivery(t, filter.DefaultDelivery())
	h.at("2026-11-29T07:05:00Z")
	h.run(t)
	if n := len(h.digests(t)); n != 0 || h.count(t, `SELECT count(*) FROM alerts.digest_item`) != 0 {
		t.Errorf("instant again: %d digests, the queue not dropped", n)
	}
	h.match(t, "Senior Golang Engineer")
	if deliveries(notice.Type) != 2 {
		t.Error("instant again: the per-listing delivery is not back")
	}
}

// Another time zone and a time moved later on a day that had its digest: one digest a day.
func TestTheTimeZoneAndAMovedTime(t *testing.T) {
	h := setUpDigest(t, digestAt("07:30", "Asia/Tokyo", filter.ModeDigest))
	h.match(t, "Backend Developer")
	h.at("2026-11-28T22:31:00Z") // 07:31 on the 29th in Tokyo
	h.run(t)
	got := h.digests(t)
	if len(got) != 1 || got[0].Day != "2026-11-29" {
		t.Fatalf("%+v", got)
	}
	h.setDelivery(t, digestAt("09:00", "Asia/Tokyo", filter.ModeDigest))
	h.match(t, "Golang Developer")
	h.at("2026-11-29T00:05:00Z") // 09:05 on the 29th in Tokyo: the day had its digest
	h.run(t)
	if n := len(h.digests(t)); n != 1 {
		t.Fatalf("%d digests on one day", n)
	}
	h.at("2026-11-30T00:05:00Z")
	h.run(t)
	if got := h.digests(t); len(got) != 2 || len(got[1].Listings) != 1 || got[1].Listings[0].Title != "Golang Developer" {
		t.Fatalf("the next day %+v", got)
	}
}
