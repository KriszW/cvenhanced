//go:build integration

package scrape_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/scrape"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

var t0 = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// fake is a source whose answer the test sets.
type fake struct {
	info    sources.Info
	calls   atomic.Int32
	mu      sync.Mutex
	result  sources.Result
	err     error
	gate    chan struct{} // when set, Fetch waits for it to close
	started chan struct{} // when set, closed when Fetch starts
}

func newFake(key string, interval time.Duration) *fake {
	return &fake{info: sources.Info{Key: key, Name: key, HomeURL: "https://" + key + ".example", DefaultInterval: interval,
		MinInterval: interval, Attribution: "test", Robots: sources.DocumentedAPI}}
}

func (f *fake) Info() sources.Info { return f.info }

func (f *fake) Fetch(ctx context.Context, _ sources.Request) (sources.Result, error) {
	f.calls.Add(1)
	if f.started != nil {
		close(f.started)
	}
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return sources.Result{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.result, f.err
}

func (f *fake) set(r sources.Result, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.result, f.err = r, err
}

type env struct {
	t     *testing.T
	db    *dbtest.DB
	clock *clock
}

func newEnv(t *testing.T, adapters ...*fake) *env {
	t.Helper()
	db := dbtest.New(t, listings.Migrations())
	e := &env{t: t, db: db, clock: &clock{now: t0}}
	var defaults []store.SourceDefault
	for _, a := range adapters {
		defaults = append(defaults, store.SourceDefault{Key: a.info.Key, IntervalMinutes: int(a.info.DefaultInterval / time.Minute)})
	}
	if err := store.EnsureSources(context.Background(), db.Pool, defaults, t0); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) runner(adapters ...*fake) *scrape.Runner {
	list := make([]sources.Adapter, 0, len(adapters))
	for _, a := range adapters {
		list = append(list, a)
	}
	client := sources.NewClient(sources.ClientOptions{})
	r := scrape.New(e.db.Pool, list, client, scrape.Config{MaxConcurrent: 3, Lease: 10 * time.Minute, HomeCountry: "HU"},
		zap.NewNop(), e.clock.Now, func() uuid.UUID { return uuid.Must(uuid.NewV7()) })
	e.t.Cleanup(func() { _ = r.Stop(context.Background()) })
	return r
}

func (e *env) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) lastRun(key string) store.Run {
	e.t.Helper()
	runs, err := store.ListRuns(context.Background(), e.db.Pool, key, nil, 1)
	if err != nil || len(runs) != 1 {
		e.t.Fatalf("runs of %s: %v, %v", key, runs, err)
	}
	return runs[0]
}

func posting(id, title, company string, posted *time.Time) sources.RawPosting {
	return sources.RawPosting{ExternalID: id, URL: "https://jobs.example/" + id, Title: title, Company: company,
		PostedAt: posted, LocationText: "Budapest, Hungary", Description: "We use Go and PostgreSQL.", Tags: []string{"golang"}}
}

func at(t time.Time) *time.Time { return &t }

// Two schedulers (two instances, or a run beside the previous release) tick at once: every due
// source is fetched exactly once, with one run record (concurrent-safe worker leasing).
func TestTwoSchedulersRunEachSourceOnce(t *testing.T) {
	a, b, c := newFake("aaa", 30*time.Minute), newFake("bbb", 30*time.Minute), newFake("ccc", 60*time.Minute)
	for _, f := range []*fake{a, b, c} {
		f.set(sources.Result{Postings: []sources.RawPosting{posting(f.info.Key+"-1", "Go Developer "+f.info.Key, "Acme", at(t0.Add(-time.Hour)))}}, nil)
	}
	e := newEnv(t, a, b, c)
	r1, r2 := e.runner(a, b, c), e.runner(a, b, c)
	var wg sync.WaitGroup
	for _, r := range []*scrape.Runner{r1, r2, r1, r2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.Tick(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	r1.Wait()
	r2.Wait()
	for _, f := range []*fake{a, b, c} {
		if n := f.calls.Load(); n != 1 {
			t.Errorf("%s fetched %d times, want once", f.info.Key, n)
		}
		if n := e.count(`SELECT count(*) FROM listings.scrape_run WHERE source_key = $1`, f.info.Key); n != 1 {
			t.Errorf("%s has %d runs, want 1", f.info.Key, n)
		}
	}
	if n := e.count(`SELECT count(*) FROM listings.listing`); n != 3 {
		t.Errorf("%d listings, want 3", n)
	}
	// Nothing is due any more: ticking again changes nothing.
	if err := r1.RunNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM listings.scrape_run`); n != 3 {
		t.Errorf("%d runs after another tick, want 3", n)
	}
}

// A source still running is not claimed again, and a slow source does not hold up the others.
func TestASlowSourceRunsAloneAndDelaysNobody(t *testing.T) {
	slow, quick := newFake("slow", 30*time.Minute), newFake("quick", 30*time.Minute)
	slow.gate, slow.started = make(chan struct{}), make(chan struct{})
	quick.set(sources.Result{Postings: []sources.RawPosting{posting("q1", "Go Developer", "Acme", at(t0))}}, nil)
	e := newEnv(t, slow, quick)
	r1, r2 := e.runner(slow, quick), e.runner(slow, quick)
	if err := r1.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-slow.started
	deadline := time.Now().Add(10 * time.Second)
	for e.count(`SELECT count(*) FROM listings.scrape_run WHERE source_key = 'quick' AND finished_at IS NOT NULL`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the quick source did not finish while the slow one was running")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The slow source holds its lease: another scheduler, a minute later, does not start it again.
	e.clock.Add(time.Minute)
	if err := r2.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := slow.calls.Load(); n != 1 {
		t.Errorf("the running source was fetched %d times", n)
	}
	close(slow.gate)
	r1.Wait()
	r2.Wait()
	if run := e.lastRun("slow"); run.Outcome == nil || *run.Outcome != store.OutcomeOK {
		t.Errorf("slow run %+v", run)
	}
}

func TestIntervalMinimumAndManualRuns(t *testing.T) {
	f := newFake("src", 60*time.Minute)
	e := newEnv(t, f)
	r := e.runner(f)
	ctx := context.Background()
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	src, err := store.GetSource(ctx, e.db.Pool, "src")
	if err != nil {
		t.Fatal(err)
	}
	if !src.NextRunAt.Equal(t0.Add(time.Hour)) || src.LeaseUntil != nil {
		t.Errorf("after a run: next %v, lease %v", src.NextRunAt, src.LeaseUntil)
	}
	// A stored interval below the adapter's minimum (an older release, a manual edit) is not obeyed.
	if _, err := e.db.Pool.Exec(ctx, `UPDATE listings.source SET interval_minutes = 1, next_run_at = $1`, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	e.clock.Add(2 * time.Minute)
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	src, _ = store.GetSource(ctx, e.db.Pool, "src")
	if want := t0.Add(2 * time.Minute).Add(time.Hour); !src.NextRunAt.Equal(want) {
		t.Errorf("next run %v, want %v (the adapter's 60-minute minimum)", src.NextRunAt, want)
	}
	// Not due: nothing runs. Requested: it runs, as a manual run.
	e.clock.Add(time.Minute)
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.calls.Load(); n != 2 {
		t.Fatalf("%d fetches, want 2", n)
	}
	tx, err := e.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RequestRun(ctx, tx, "src", e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	if run := e.lastRun("src"); run.Trigger != store.TriggerManual || f.calls.Load() != 3 {
		t.Errorf("manual run %+v, %d fetches", run, f.calls.Load())
	}
	// A disabled source never runs.
	if _, err := e.db.Pool.Exec(ctx, `UPDATE listings.source SET enabled = false, next_run_at = $1`, t0); err != nil {
		t.Fatal(err)
	}
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.calls.Load(); n != 3 {
		t.Errorf("a disabled source ran (%d fetches)", n)
	}
}

func TestFreshnessDedupeAndSeed(t *testing.T) {
	a, b := newFake("srca", 30*time.Minute), newFake("srcb", 30*time.Minute)
	e := newEnv(t, a, b)
	r := e.runner(a, b)
	ctx := context.Background()

	a.set(sources.Result{
		Postings: []sources.RawPosting{
			posting("a1", "Senior Go Engineer (m/w/d)", "Acme Kft.", at(t0.Add(-2*time.Hour))),
			posting("a2", "Old Job", "Acme", at(t0.Add(-73*time.Hour))),
			posting("a3", "Undated Job", "Beta", nil),
			{ExternalID: "", URL: "https://x", Title: "No id"},
		},
		Failures: []sources.ParseFailure{{ExternalID: "a9", Reason: "broken"}},
	}, nil)
	b.set(sources.Result{}, sources.Temporary("timeout", errors.New("slow")))
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	run := e.lastRun("srca")
	if *run.Outcome != store.OutcomePartial || run.Counts != (store.Counts{Fetched: 5, Kept: 2, TooOld: 1, New: 2, ParseFailed: 2}) {
		t.Errorf("run of srca: %s %+v", *run.Outcome, run.Counts)
	}
	if fail := e.lastRun("srcb"); *fail.Outcome != store.OutcomeFailed || *fail.ErrorCode != "timeout" {
		t.Errorf("run of srcb: %+v", fail)
	}
	if n := e.count(`SELECT count(*) FROM listings.listing WHERE seed`); n != 2 {
		t.Errorf("%d seed listings, want 2 (the source's first successful run, A-09)", n)
	}
	if n := e.count(`SELECT count(*) FROM listings.listing WHERE title = 'Undated Job' AND posted_at_estimated AND posted_at = $1`, t0); n != 1 {
		t.Error("the undated posting did not take its first-seen time as estimated")
	}
	if n := e.count(`SELECT count(*) FROM listings.listing WHERE title = 'Senior Go Engineer' AND 'Go' = ANY(tech)
		AND work_mode = 'unknown' AND countries = '{HU}'`); n != 1 {
		t.Error("the extracted fields were not stored")
	}

	// Source B finds the same job (another spelling of the company, a gender marker) and a new one.
	e.clock.Add(31 * time.Minute)
	b.set(sources.Result{Postings: []sources.RawPosting{
		posting("b1", "Senior Go Engineer", "ACME", at(t0.Add(-time.Hour))),
		posting("b2", "Frontend Developer", "Gamma", at(t0)),
	}}, nil)
	a.set(sources.Result{Postings: []sources.RawPosting{
		posting("a1", "Senior Go Engineer (Kotlin too)", "Acme Kft.", at(t0.Add(-2*time.Hour))),
		posting("a4", "Data Engineer", "Delta", at(t0)),
	}}, nil)
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	if run := e.lastRun("srcb"); run.Counts.Merged != 1 || run.Counts.New != 1 {
		t.Errorf("srcb counts %+v, want 1 merged and 1 new", run.Counts)
	}
	if run := e.lastRun("srca"); run.Counts.Updated != 1 || run.Counts.New != 1 {
		t.Errorf("srca counts %+v, want 1 updated and 1 new", run.Counts)
	}
	if n := e.count(`SELECT count(*) FROM listings.posting p JOIN listings.listing l ON l.id = p.listing_id
		WHERE l.company_key = 'acme' AND l.title_key = 'senior go engineer'`); n != 2 {
		t.Errorf("the job has %d postings, want 2 (one listing, D-20)", n)
	}
	if n := e.count(`SELECT count(*) FROM listings.listing WHERE title = 'Senior Go Engineer (Kotlin too)' AND 'Kotlin' = ANY(tech)`); n != 1 {
		t.Error("the origin source's update did not refresh the listing")
	}
	// srcb's first successful run is a seed too; srca's second is not.
	if n := e.count(`SELECT count(*) FROM listings.listing WHERE title = 'Frontend Developer' AND seed`); n != 1 {
		t.Error("srcb's first successful run was not a seed")
	}
	if n := e.count(`SELECT count(*) FROM listings.listing WHERE title = 'Data Engineer' AND NOT seed`); n != 1 {
		t.Error("a listing of a later run was marked as seed")
	}
	if n := e.count(`SELECT count(*) FROM listings.listing`); n != 4 {
		t.Errorf("%d listings, want 4", n)
	}
}

func TestBlockedSourcesBackOff(t *testing.T) {
	f := newFake("blocky", 30*time.Minute)
	f.set(sources.Result{}, sources.Blocked("http_429", 3*time.Hour, errors.New("HTTP 429")))
	e := newEnv(t, f)
	r := e.runner(f)
	ctx := context.Background()
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	run := e.lastRun("blocky")
	src, _ := store.GetSource(ctx, e.db.Pool, "blocky")
	if *run.Outcome != store.OutcomeBlocked || *run.ErrorCode != "http_429" || src.BlockedRuns != 1 ||
		src.NextRunAt.Before(t0.Add(3*time.Hour)) {
		t.Errorf("run %+v, source %+v", run, src)
	}
	// Without Retry-After the wait doubles per blocked run in a row.
	f.set(sources.Result{}, sources.Blocked("http_403", 0, errors.New("HTTP 403")))
	e.clock.Add(3 * time.Hour)
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	src, _ = store.GetSource(ctx, e.db.Pool, "blocky")
	if src.BlockedRuns != 2 || !src.NextRunAt.Equal(e.clock.Now().Add(2*time.Hour)) {
		t.Errorf("after a second block: %d blocked runs, next %v", src.BlockedRuns, src.NextRunAt)
	}
	f.set(sources.Result{}, nil)
	e.clock.Add(2 * time.Hour)
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	if src, _ = store.GetSource(ctx, e.db.Pool, "blocky"); src.BlockedRuns != 0 {
		t.Errorf("a good run did not reset the backoff: %d", src.BlockedRuns)
	}
}

// A run whose process stopped (its lease expired) is recorded as abandoned at the next claim.
func TestAnAbandonedRunIsClosed(t *testing.T) {
	f := newFake("src", 30*time.Minute)
	e := newEnv(t, f)
	ctx := context.Background()
	claims, err := store.ClaimDue(ctx, e.db.Pool, []string{"src"}, t0, t0.Add(10*time.Minute), 5, func() uuid.UUID { return uuid.Must(uuid.NewV7()) })
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %v %v", claims, err)
	}
	e.clock.Add(11 * time.Minute)
	if err := e.runner(f).RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM listings.scrape_run WHERE outcome = 'failed' AND error_code = 'abandoned'`); n != 1 {
		t.Errorf("%d abandoned runs, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM listings.scrape_run WHERE finished_at IS NULL`); n != 0 {
		t.Errorf("%d runs left open", n)
	}
}

// The extraction is wired: a remote posting with a restriction gets its structured scope.
func TestRemoteScopeIsStored(t *testing.T) {
	f := newFake("remote", 30*time.Minute)
	f.set(sources.Result{Postings: []sources.RawPosting{{ExternalID: "r1", URL: "https://r.example/1", Title: "Backend Engineer",
		Company: "Remote Co", PostedAt: at(t0), WorkMode: extract.Remote, RemoteText: "EU only", Description: "Go, AWS"}}}, nil)
	e := newEnv(t, f)
	if err := e.runner(f).RunNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM listings.listing WHERE work_mode = 'remote' AND remote_scope->>'kind' = 'regions'
		AND remote_scope->'regions' ? 'EU' AND remote_scope->>'text' = 'EU only'`); n != 1 {
		t.Error("the remote scope was not stored")
	}
}

// listingRow is what a listing's stored values look like for the update tests.
type listingRow struct {
	Title, Description, SalaryText string
	PostedAt, LastSeenAt           time.Time
	Estimated                      bool
	SalaryMin                      *int64
	Tech                           []string
}

func (e *env) listing(titleKey string) listingRow {
	e.t.Helper()
	var r listingRow
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT title, description, salary_text, posted_at, last_seen_at,
		posted_at_estimated, salary_min, tech FROM listings.listing WHERE title_key = $1`, titleKey).Scan(&r.Title, &r.Description,
		&r.SalaryText, &r.PostedAt, &r.LastSeenAt, &r.Estimated, &r.SalaryMin, &r.Tech); err != nil {
		e.t.Fatalf("listing %s: %v", titleKey, err)
	}
	return r
}

// An update never makes a listing worse (D-19, D-20): a posting read again with its list fields
// only (no date, no description, fewer tags, no title) keeps what its job page gave and moves
// last_seen_at, also once it is older than 72 hours; another source's posting of the same job
// fills what is missing (a real date over an estimated one, a salary) and keeps the rest.
func TestUpdatesNeverMakeAListingWorse(t *testing.T) {
	a, b := newFake("srca", 30*time.Minute), newFake("srcb", 30*time.Minute)
	e := newEnv(t, a, b)
	r := e.runner(a, b)
	ctx := context.Background()
	detail := sources.RawPosting{ExternalID: "a1", URL: "https://jobs.example/a1", Title: "Senior Go Engineer", Company: "Acme",
		PostedAt: at(t0.Add(-2 * time.Hour)), LocationText: "Budapest, Hungary", SalaryText: "60–80k EUR/year",
		Description: "We build services in Go, PostgreSQL and Kafka.", Tags: []string{"golang"}}
	undated := sources.RawPosting{ExternalID: "a2", URL: "https://jobs.example/a2", Title: "Platform Engineer", Company: "Beta",
		LocationText: "Budapest, Hungary", Description: "Kubernetes, Terraform and Go, on call one week a month."}
	a.set(sources.Result{Postings: []sources.RawPosting{detail, undated}}, nil)
	b.set(sources.Result{}, nil)
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	before := e.listing("senior go engineer")

	// The list again: no date, no description, no salary, no tags; a2 without a title (a list
	// that has none); a new posting without a title cannot be taken in.
	e.clock.Add(31 * time.Minute)
	a.set(sources.Result{Postings: []sources.RawPosting{
		{ExternalID: "a1", URL: "https://jobs.example/a1", Title: "Senior Go Engineer", Company: "Acme"},
		{ExternalID: "a2", URL: "https://jobs.example/a2", Company: "Beta"},
		{ExternalID: "a3", URL: "https://jobs.example/a3", Company: "Gamma"},
	}}, nil)
	// Another source has the undated job with its date and salary, and a shorter description.
	b.set(sources.Result{Postings: []sources.RawPosting{{ExternalID: "b2", URL: "https://jobs.example/b2", Title: "Platform Engineer",
		Company: "Beta", PostedAt: at(t0.Add(-5 * time.Hour)), LocationText: "Budapest", SalaryText: "1 200 000 HUF/month",
		Description: "Kubernetes."}}}, nil)
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	after := e.listing("senior go engineer")
	if !after.PostedAt.Equal(before.PostedAt) || after.Estimated || after.Description != before.Description ||
		after.SalaryText != before.SalaryText || after.SalaryMin == nil || !slices.Equal(after.Tech, before.Tech) || after.Title != before.Title {
		t.Errorf("listing after its list fields\n%+v\nwant as before\n%+v", after, before)
	}
	if !after.LastSeenAt.Equal(e.clock.Now()) {
		t.Errorf("last seen %v, want %v", after.LastSeenAt, e.clock.Now())
	}
	run := e.lastRun("srca")
	if run.Counts != (store.Counts{Fetched: 3, Kept: 2, Updated: 2, ParseFailed: 1}) || *run.Outcome != store.OutcomePartial {
		t.Errorf("run %s %+v", *run.Outcome, run.Counts)
	}
	platform := e.listing("platform engineer")
	if platform.Title != "Platform Engineer" || platform.Estimated || !platform.PostedAt.Equal(t0.Add(-5*time.Hour)) ||
		platform.SalaryText != "1 200 000 HUF/month" || platform.SalaryMin == nil ||
		platform.Description != "Kubernetes, Terraform and Go, on call one week a month." {
		t.Errorf("merged listing %+v: want the other source's date and salary, its own description", platform)
	}
	if n := e.count(`SELECT count(*) FROM listings.posting WHERE external_id = 'a2' AND title = 'Platform Engineer'`); n != 1 {
		t.Error("a posting read again without a title lost its title")
	}

	// Four days later the job is still listed: it is older than 72 hours, still seen.
	e.clock.Add(96 * time.Hour)
	a.set(sources.Result{Postings: []sources.RawPosting{{ExternalID: "a1", URL: "https://jobs.example/a1", Title: "Senior Go Engineer",
		Company: "Acme", PostedAt: at(t0.Add(-2 * time.Hour))}}}, nil)
	if err := r.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.listing("senior go engineer"); !got.LastSeenAt.Equal(e.clock.Now()) || got.Description != before.Description {
		t.Errorf("an old listing seen again: %+v", got)
	}
	if run := e.lastRun("srca"); run.Counts.Updated != 1 || run.Counts.TooOld != 0 {
		t.Errorf("run counts %+v: a stored posting is updated, not too old", run.Counts)
	}
}
