//go:build integration

package jobs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/zap"
)

type pgEnv struct {
	db       *dbtest.DB
	store    *store.Postgres
	notifier *notifications.Notifier
	fake     *aitest.Fake
	h        http.Handler
	w        jobs.Wiring
}

func newPG(t *testing.T) *pgEnv {
	t.Helper()
	db := dbtest.New(t, database.MigrationSource{Name: jobs.Name, FS: migrations.FS}, notifications.Migrations())
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "cvenhanced-test", Environment: "test"},
		func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	notifier, err := notifications.NewNotifier(jobs.NotificationTypes, nil, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	e := &pgEnv{db: db, notifier: notifier, fake: aitest.NewFake(),
		store: store.NewPostgres(db.Pool, audit.NewWriter(telemetry.Info{Environment: "test"}, zap.NewNop(), tel), notifier)}
	e.w = jobs.New(jobs.Params{
		Store: e.store, AI: e.fake, Clock: time.Now,
		NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) }, Meter: noop.NewMeterProvider().Meter(""),
	})
	hooks := access.Hooks{BeforeAuthentication: func(next http.Handler) http.Handler { return next }, AfterAuthentication: asOwner}
	e.h = apptest.Handler(t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{e.w.Routes}})
	return e
}

func (e *pgEnv) do(t *testing.T, method, path string, body any, headers ...string) (int, string) {
	t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(headers); i += 2 {
		h[headers[i]] = headers[i+1]
	}
	rec := apptest.Do(t, e.h, apptest.Request{Method: method, Path: path, Body: body, Headers: h})
	return rec.Code, rec.Body.String()
}

func (e *pgEnv) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// The whole flow on PostgreSQL: capture, merge, manual, edit, tracker, refine; each command's audit
// record in its transaction; the status history kept; nothing deletable by the app role.
func TestJobsOnPostgres(t *testing.T) {
	e := newPG(t)
	status, raw := e.do(t, "POST", "/api/v1/jobs/listings", fixture(t, "capture.json"))
	if status != 201 {
		t.Fatalf("capture: %d %s", status, raw)
	}
	var saved api.ListingSaved
	_ = json.Unmarshal([]byte(raw), &saved)
	id := saved.Listing.Id
	path := "/api/v1/jobs/listings/" + id.String()

	// Read back exactly what was answered (times at PostgreSQL's precision included).
	status, raw = e.do(t, "GET", path, nil)
	var got api.Listing
	_ = json.Unmarshal([]byte(raw), &got)
	want, _ := json.Marshal(saved.Listing)
	again, _ := json.Marshal(got)
	if status != 200 || string(want) != string(again) {
		t.Errorf("read back:\n%s\n%s", again, want)
	}

	m := capture(t, "capture.json")
	m["url"] = "http://boards.example.com/acme-example/jobs/4821/"
	delete(m, "canonical_url")
	m["benefits"] = []string{"Flexible hours", "A yearly learning budget", "Lunch"}
	if status, raw = e.do(t, "POST", "/api/v1/jobs/listings", m); status != 200 || !strings.Contains(raw, `"created":false`) || !strings.Contains(raw, "Lunch") {
		t.Fatalf("merge: %d %s", status, raw)
	}
	steps := []struct {
		method, path string
		body         any
		want         int
	}{
		{"PATCH", path, map[string]any{"notes": "Call Anna.", "deadline": "2026-12-15", "title": "Go Developer"}, 204},
		{"POST", path + "/status", map[string]any{"status": "applied", "at": "2026-11-27T09:00:00Z"}, 204},
		{"POST", path + "/status", map[string]any{"status": "archived"}, 204},
		{"POST", path + "/status", map[string]any{"status": "interviewing"}, 409},
		{"POST", path + "/status", map[string]any{"status": "interviewing", "restore": true}, 204},
		{"POST", "/api/v1/jobs/listings/manual", map[string]any{"title": "T", "company": "C", "description_text": "D", "url": "https://boards.example.com/acme-example/jobs/4821?utm_source=x"}, 409},
	}
	for i, s := range steps {
		if status, raw := e.do(t, s.method, s.path, s.body); status != s.want {
			t.Fatalf("step %d: %d %s", i, status, raw)
		}
	}
	e.fake.Script("jobs.extract", aitest.JSON(fakeAnswer()))
	if status, raw := e.do(t, "POST", path+"/refine", nil); status != 200 {
		t.Fatalf("refine: %d %s", status, raw)
	}

	_, raw = e.do(t, "GET", path, nil)
	_ = json.Unmarshal([]byte(raw), &got)
	if got.Title != "Go Developer" || got.Notes != "Call Anna." || got.Deadline.String() != "2026-12-15" || got.Status != "interviewing" ||
		!got.AppliedAt.Equal(time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)) || len(got.Benefits) != 1 || len(got.StatusHistory) != 4 {
		t.Errorf("listing %+v", got)
	}

	rows, err := e.db.Pool.Query(context.Background(),
		`SELECT action, target_id, COALESCE(actor_id, ''), COALESCE(after::text, ''), COALESCE(trace_id, '') FROM audit_log ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for rows.Next() {
		var action, target, actor, after, trace string
		if err := rows.Scan(&action, &target, &actor, &after, &trace); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, action)
		if target != id.String() || actor != owner.String() || trace == "" {
			t.Errorf("%s: target %s actor %q trace %q", action, target, actor, trace)
		}
		if strings.Contains(after, "Call Anna") || strings.Contains(after, "fictional bakeries") {
			t.Errorf("%s records text: %s", action, after)
		}
	}
	rows.Close()
	want2 := "jobs.listing.create jobs.listing.merge jobs.listing.update jobs.listing.status jobs.listing.status jobs.listing.status jobs.listing.refine"
	if got := strings.Join(actions, " "); got != want2 {
		t.Errorf("audit %s", got)
	}
	if n := e.count(t, `SELECT count(*) FROM jobs.listing_status_change WHERE listing_id = $1`, id); n != 4 {
		t.Errorf("%d history rows", n)
	}

	// Retired, never deleted: the app role may not delete listings or their history.
	for _, table := range []string{"jobs.listing_status_change", "jobs.listing"} {
		if _, err := e.db.Pool.Exec(context.Background(), `DELETE FROM `+table); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("the app role deleted from %s: %v", table, err)
		}
	}
	// The read contract on the real store.
	l, err := e.w.Listings.Listing(context.Background(), owner, id)
	if err != nil || l.Title != "Go Developer" || l.Status != "interviewing" {
		t.Errorf("contract %+v %v", l, err)
	}
}

// Who moved a listing (A-09) is stored with each history entry: the extension's automatic mark, its
// Undo, and a change without an origin (the web app, or the previous release, which does not know
// the column: its insert gets the default). The list and the lookup read the origin of the newest
// change.
func TestStatusOriginsOnPostgres(t *testing.T) {
	e := newPG(t)
	status, raw := e.do(t, "POST", "/api/v1/jobs/listings", fixture(t, "capture.json"))
	if status != 201 {
		t.Fatalf("capture: %d %s", status, raw)
	}
	var saved api.ListingSaved
	_ = json.Unmarshal([]byte(raw), &saved)
	id := saved.Listing.Id
	path := "/api/v1/jobs/listings/" + id.String()
	origin := func() string {
		t.Helper()
		_, raw := e.do(t, "GET", "/api/v1/jobs/listings?status=applied&status=saved", nil)
		var page api.ListingPage
		if err := json.Unmarshal([]byte(raw), &page); err != nil || len(page.Items) != 1 || page.Items[0].StatusOrigin == nil {
			t.Fatalf("list: %s", raw)
		}
		_, raw = e.do(t, "GET", "/api/v1/jobs/listings/lookup?url="+urlQuery(*saved.Listing.Url), nil)
		var found api.ListingLookup
		if err := json.Unmarshal([]byte(raw), &found); err != nil || found.Listing == nil || *found.Listing.StatusOrigin != *page.Items[0].StatusOrigin {
			t.Fatalf("lookup: %s", raw)
		}
		return string(*page.Items[0].StatusOrigin)
	}
	if got := origin(); got != "manual" {
		t.Errorf("saved: %s", got)
	}
	if status, raw := e.do(t, "POST", path+"/status", map[string]any{"status": "applied", "at": "2026-11-28T08:00:00Z", "origin": "extension_auto"}); status != 204 {
		t.Fatalf("automatic: %d %s", status, raw)
	}
	if got := origin(); got != "extension_auto" {
		t.Errorf("applied by the extension: %s", got)
	}
	if status, raw := e.do(t, "POST", path+"/status", map[string]any{"status": "saved", "origin": "extension_manual"}); status != 204 {
		t.Fatalf("undo: %d %s", status, raw)
	}
	if got := origin(); got != "extension_manual" {
		t.Errorf("undone: %s", got)
	}
	// The previous release's insert names no origin.
	if _, err := e.db.Pool.Exec(context.Background(), `INSERT INTO jobs.listing_status_change (id, listing_id, owner_id, from_status, to_status, at, recorded_at)
		VALUES ($1, $2, $3, 'saved', 'applied', now(), now())`, uuid.Must(uuid.NewV7()), id, owner); err != nil {
		t.Fatal(err)
	}
	if got := origin(); got != "manual" {
		t.Errorf("a change without an origin: %s", got)
	}
	_, raw = e.do(t, "GET", path, nil)
	var l api.Listing
	_ = json.Unmarshal([]byte(raw), &l)
	var origins []string
	for _, c := range l.StatusHistory {
		origins = append(origins, string(*c.Origin))
	}
	if got := strings.Join(origins, " "); got != "manual extension_auto extension_manual manual" {
		t.Errorf("history %s", got)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action = 'jobs.listing.status' AND after->>'origin' = 'extension_auto'`); n != 1 {
		t.Errorf("%d audited automatic marks", n)
	}
}

// Keyset paging on (created_at, id), newest first, with listings saved in the same instant.
func TestListingPagesOnPostgres(t *testing.T) {
	e := newPG(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	err := e.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		for i := range 7 {
			created := base.Add(time.Duration(min(i, 4)) * time.Second)
			l := domainListing(i, created)
			if err := tx.InsertListing(ctx, l); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	path := "/api/v1/jobs/listings?limit=3&q=listing"
	for pages := 0; ; pages++ {
		status, raw := e.do(t, "GET", path, nil)
		if status != 200 || pages > 4 {
			t.Fatalf("%d %s", status, raw)
		}
		var page api.ListingPage
		_ = json.Unmarshal([]byte(raw), &page)
		for _, item := range page.Items {
			titles = append(titles, item.Title)
		}
		if page.NextCursor == nil {
			break
		}
		path = "/api/v1/jobs/listings?limit=3&q=listing&before=" + *page.NextCursor
	}
	// Listings 4, 5 and 6 share a creation time: the id orders them.
	if got := strings.Join(titles, ","); got != "Lísting 6,Lísting 5,Lísting 4,Lísting 3,Lísting 2,Lísting 1,Lísting 0" {
		t.Errorf("pages %s", got)
	}
	status, raw := e.do(t, "GET", "/api/v1/jobs/listings?status=applied&q=LISTING%205", nil)
	if status != 200 || !strings.Contains(raw, `"title":"Lísting 5"`) || strings.Contains(raw, "Lísting 4") {
		t.Errorf("filtered %d %s", status, raw)
	}
	status, raw = e.do(t, "GET", "/api/v1/jobs/listings?q=50%25", nil)
	if status != 200 || !strings.Contains(raw, `"items":[]`) {
		t.Errorf("a LIKE wildcard is literal: %d %s", status, raw)
	}
}

func domainListing(i int, created time.Time) domain.Listing {
	l := domain.Listing{ID: uuid.Must(uuid.NewV7()), OwnerID: owner, Source: "manual", Detection: "manual", Confidence: 1,
		CapturedAt: created, CreatedAt: created, UpdatedAt: created, Status: "saved"}
	l.Title = fmt.Sprintf("Lísting %d", i)
	l.Company = "Example Kft."
	if i%2 == 1 {
		l.Status = "applied"
	}
	return l
}

// Two captures of the same page at once leave one listing: the dedupe key is unique per owner, and
// the loser of the race merges into the winner.
func TestConcurrentCapturesOfOnePage(t *testing.T) {
	e := newPG(t)
	var wg sync.WaitGroup
	codes := make(chan int, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, _ := e.do(t, "POST", "/api/v1/jobs/listings", fixture(t, "capture.json"))
			codes <- status
		}()
	}
	wg.Wait()
	close(codes)
	created := 0
	for code := range codes {
		switch code {
		case 201:
			created++
		case 200:
		default:
			t.Errorf("status %d", code)
		}
	}
	if created != 1 || e.count(t, `SELECT count(*) FROM jobs.listing`) != 1 || e.count(t, `SELECT count(*) FROM audit_log WHERE action = 'jobs.listing.create'`) != 1 {
		t.Errorf("%d created", created)
	}
	// Another owner saves the same page separately.
	if status, raw := e.do(t, "POST", "/api/v1/jobs/listings", fixture(t, "capture.json"), ownerHeader, otherOwner.String()); status != 201 {
		t.Errorf("other owner: %d %s", status, raw)
	}
}
