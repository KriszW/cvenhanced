//go:build integration

package tailoring_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type pgEnv struct {
	t         *testing.T
	db        *dbtest.DB
	store     *store.Postgres
	owner     uuid.UUID
	fake      *aitest.Fake
	candidate *fakeCandidate
	jobs      *fakeJobs
	listing   contracts.JobListing
	renderer  *cvdoc.Renderer
	h         http.Handler
	mu        sync.Mutex
	now       time.Time
}

func newPG(t *testing.T) *pgEnv {
	t.Helper()
	db := dbtest.New(t, database.MigrationSource{Name: tailoring.Name, FS: migrations.FS})
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "cvenhanced-test", Environment: "test"},
		func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	sample := cvdoc.Sample()
	e := &pgEnv{t: t, db: db, owner: uuid.Must(uuid.NewV7()), fake: aitest.NewFake(), candidate: &fakeCandidate{cv: &sample, revision: 3},
		now: time.Now().UTC().Truncate(time.Second)}
	e.store = store.NewPostgres(db.Pool, audit.NewWriter(telemetry.Info{Environment: "test"}, zap.NewNop(), tel))
	e.listing = contracts.JobListing{ID: uuid.Must(uuid.NewV7()), Title: "Senior Go Developer", Company: "Example Systems Kft.", Language: "en",
		Requirements: []string{"PostgreSQL", "Rust"}, NiceToHave: []string{}, DescriptionText: "Go developer."}
	e.jobs = &fakeJobs{owner: e.owner, listings: map[uuid.UUID]contracts.JobListing{e.listing.ID: e.listing}}
	if e.renderer, err = cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: "http://127.0.0.1:1", Timeout: time.Second}}); err != nil {
		t.Fatal(err)
	}
	e.h = e.instance(e.fake).h
	return e
}

type instance struct {
	w tailoring.Wiring
	h http.Handler
}

// instance is one app instance of the module on the shared database (two of them model two
// releases, or two replicas, running side by side).
func (e *pgEnv) instance(client ai.Client) instance {
	w := tailoring.New(tailoring.Params{Store: e.store, AI: client, Candidate: e.candidate, Jobs: e.jobs, Renderer: e.renderer,
		Clock: e.clock, NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) }})
	hooks := access.Hooks{
		BeforeAuthentication: func(next http.Handler) http.Handler { return next },
		AfterAuthentication: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				id := &auth.TokenIdentity{Id: e.owner.String(), UserName: "owner", Roles: []string{permissions.RoleOwner}}
				next.ServeHTTP(w, r.WithContext(auth.NewContext(r.Context(), auth.AuthState{LoggedIn: true, Identity: id})))
			})
		},
	}
	return instance{w: w, h: apptest.Handler(e.t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{w.Routes}})}
}

func (e *pgEnv) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *pgEnv) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = e.now.Add(d)
}

func (e *pgEnv) answer() {
	data, _ := json.Marshal(aitask.Echo(cvdoc.Sample()))
	e.fake.On(aitask.TaskTailor, string(data))
}

func (e *pgEnv) create(h http.Handler) uuid.UUID {
	e.t.Helper()
	rec := apptest.Do(e.t, h, apptest.Request{Method: "POST", Path: "/api/v1/tailorings", Body: map[string]any{"listing_id": e.listing.ID}})
	if rec.Code != http.StatusAccepted {
		e.t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var t api.Tailoring
	apptest.Decode(e.t, rec, &t)
	return t.Id
}

func (e *pgEnv) get(id uuid.UUID) api.Tailoring {
	e.t.Helper()
	rec := apptest.Do(e.t, e.h, apptest.Request{Method: "GET", Path: "/api/v1/tailorings/" + id.String()})
	if rec.Code != 200 {
		e.t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}
	var t api.Tailoring
	apptest.Decode(e.t, rec, &t)
	return t
}

func (e *pgEnv) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestTailoringOnPostgres(t *testing.T) {
	e := newPG(t)
	e.answer()
	e.fake.On(aitask.TaskCoverLetter, `{"greeting":"Dear Hiring Team,","paragraphs":["I build payment services in Go."],"closing":"Kind regards,"}`)
	inst := e.instance(e.fake)
	rec := apptest.Do(t, inst.h, apptest.Request{Method: "POST", Path: "/api/v1/tailorings",
		Body: map[string]any{"listing_id": e.listing.ID, "include_cover_letter": true}})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var created api.Tailoring
	apptest.Decode(t, rec, &created)
	if err := inst.w.Worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := e.get(created.Id)
	if got.Status != "ready" || got.Document == nil || got.SourceDocument == nil || *got.SourceCvRevision != 3 || got.Match.Score != 70 ||
		got.CoverLetter == nil || got.CoverLetter.Status != "ready" {
		t.Fatalf("after the job %+v", got)
	}
	// The stored JSON is the documents and reports; it reads back the same.
	var name string
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT document->'basics'->>'name' FROM tailoring.tailoring WHERE id = $1`, created.Id).Scan(&name); err != nil || name != "Jordan Sample" {
		t.Errorf("stored %q %v", name, err)
	}

	// Edits and letter revisions.
	doc := *got.Document
	doc.Basics.Summary = "Edited."
	rec = apptest.Do(t, e.h, apptest.Request{Method: "PUT", Path: "/api/v1/tailorings/" + created.Id.String() + "/document",
		Body: map[string]any{"revision": 1, "document": doc}})
	if rec.Code != 200 {
		t.Fatalf("save %d %s", rec.Code, rec.Body.String())
	}
	rec = apptest.Do(t, e.h, apptest.Request{Method: "PUT", Path: "/api/v1/tailorings/" + created.Id.String() + "/cover-letter",
		Body: map[string]any{"revision": 1, "content": map[string]any{"greeting": "Hi,", "paragraphs": []string{"Edited."}, "closing": "", "signature": "J"}}})
	if rec.Code != 200 {
		t.Fatalf("save letter %d %s", rec.Code, rec.Body.String())
	}
	if n := e.count(`SELECT count(*) FROM tailoring.cover_letter_revision WHERE tailoring_id = $1`, created.Id); n != 1 {
		t.Errorf("%d letter revisions", n)
	}

	// Audit records in the commands' and the job's transactions, without CV or letter text.
	rows, err := e.db.Pool.Query(context.Background(), `SELECT action, coalesce(before::text, ''), coalesce(after::text, '') FROM audit_log ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for rows.Next() {
		var action, before, after string
		if err := rows.Scan(&action, &before, &after); err != nil {
			t.Fatal(err)
		}
		if lower := strings.ToLower(before + after); strings.Contains(lower, "jordan") || strings.Contains(lower, "edited") || strings.Contains(lower, "payment") {
			t.Errorf("audit %s holds CV or letter text: %s %s", action, before, after)
		}
		actions = append(actions, action)
	}
	rows.Close()
	want := "tailoring.tailoring.create,tailoring.tailoring.complete,tailoring.cover_letter.complete,tailoring.document.save,tailoring.cover_letter.save"
	if strings.Join(actions, ",") != want {
		t.Errorf("audit actions %v", actions)
	}

	// The list reads the score, the reverted count and the letter's status.
	rec = apptest.Do(t, e.h, apptest.Request{Method: "GET", Path: "/api/v1/tailorings?listing_id=" + e.listing.ID.String()})
	var page api.TailoringPage
	apptest.Decode(t, rec, &page)
	if len(page.Items) != 1 || *page.Items[0].Score != 70 || page.Items[0].RevertedChanges != 0 || *page.Items[0].CoverLetterStatus != "ready" {
		t.Errorf("list %+v", page.Items)
	}
	cur, err := inst.w.Tailoring.CurrentTailoring(context.Background(), e.owner, e.listing.ID)
	if err != nil || cur.ID != created.Id || cur.Revision != 2 || cur.Document.Basics.Summary != "Edited." {
		t.Errorf("contract %+v %v", cur.ID, err)
	}
	if cur.CoverLetter == nil || cur.CoverLetter.Revision != 2 || !strings.HasSuffix(cur.CoverLetter.Filename, " - Cover letter.pdf") {
		t.Errorf("contract letter %+v", cur.CoverLetter)
	}
}

// Two instances (or the old and the new release during a deploy) run the job at the same time:
// every tailoring is tailored once, and each gets one result.
func TestTheJobRunsTwiceOnPostgres(t *testing.T) {
	e := newPG(t)
	e.answer()
	var ids []uuid.UUID
	for range 6 {
		ids = append(ids, e.create(e.h))
		e.advance(time.Millisecond)
	}
	instances := []instance{e.instance(e.fake), e.instance(e.fake), e.instance(e.fake)}
	var wg sync.WaitGroup
	for _, inst := range instances {
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := inst.w.Worker.Run(context.Background()); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	wg.Wait()
	if calls := len(e.fake.CallsFor(aitask.TaskTailor)); calls != len(ids) {
		t.Errorf("%d AI calls for %d tailorings", calls, len(ids))
	}
	for _, id := range ids {
		if got := e.get(id); got.Status != "ready" || got.Revision != 1 {
			t.Errorf("%s: %s r%d", id, got.Status, got.Revision)
		}
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'tailoring.tailoring.complete'`); n != len(ids) {
		t.Errorf("%d completions", n)
	}
	if n := e.count(`SELECT count(*) FROM tailoring.tailoring WHERE attempts <> 1`); n != 0 {
		t.Errorf("%d tailorings were claimed more than once", n)
	}
}

// A run that outlives its lease loses the row to another run; its late result is not written.
func TestAnExpiredLeaseIsTakenOverOnPostgres(t *testing.T) {
	e := newPG(t)
	e.answer()
	blocking := &blockingAI{Client: e.fake, started: make(chan struct{}), release: make(chan struct{})}
	slow, fast := e.instance(blocking), e.instance(e.fake)
	id := e.create(e.h)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = slow.w.Worker.Run(context.Background())
	}()
	<-blocking.started
	if err := fast.w.Worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := e.get(id); got.Status != "running" {
		t.Fatalf("within the lease the row stays the first run's: %s", got.Status)
	}
	e.advance(11 * time.Minute)
	if err := fast.w.Worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(blocking.release)
	<-done
	if got := e.get(id); got.Status != "ready" {
		t.Errorf("%+v", got)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'tailoring.tailoring.complete'`); n != 1 {
		t.Errorf("%d completions", n)
	}
	if n := e.count(`SELECT attempts FROM tailoring.tailoring WHERE id = $1`, id); n != 2 {
		t.Errorf("attempts %d", n)
	}
}

func TestTheListPagesByCursorOnPostgres(t *testing.T) {
	e := newPG(t)
	var ids []uuid.UUID
	for range 5 {
		ids = append(ids, e.create(e.h)) // the same clock: equal created_at, ordered by id
	}
	var seen []uuid.UUID
	path := "/api/v1/tailorings?limit=2"
	for range 4 {
		rec := apptest.Do(t, e.h, apptest.Request{Method: "GET", Path: path})
		var page api.TailoringPage
		apptest.Decode(t, rec, &page)
		for _, it := range page.Items {
			seen = append(seen, it.Id)
		}
		if page.NextCursor == nil {
			break
		}
		path = "/api/v1/tailorings?limit=2&before=" + *page.NextCursor
	}
	if len(seen) != 5 || seen[0] != ids[4] || seen[4] != ids[0] {
		t.Errorf("paged %v, created %v", seen, ids)
	}
}

// The app role may never delete what the module stored.
func TestTheAppRoleCannotDeleteTailorings(t *testing.T) {
	e := newPG(t)
	e.create(e.h)
	for _, table := range []string{"tailoring.tailoring", "tailoring.cover_letter", "tailoring.cover_letter_revision"} {
		_, err := e.db.Pool.Exec(context.Background(), "DELETE FROM "+table)
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: delete gave %v", table, err)
		}
	}
}
