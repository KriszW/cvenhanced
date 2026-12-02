//go:build integration

package autofill_test

import (
	"context"
	"fmt"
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
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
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
	t       *testing.T
	db      *dbtest.DB
	owner   uuid.UUID
	listing uuid.UUID
	h       http.Handler
	fake    *aitest.Fake
	mu      sync.Mutex
	now     time.Time
}

func newPG(t *testing.T) *pgEnv {
	t.Helper()
	db := dbtest.New(t, database.MigrationSource{Name: autofill.Name, FS: migrations.FS})
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "cvenhanced-test", Environment: "test"},
		func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	e := &pgEnv{t: t, db: db, owner: uuid.Must(uuid.NewV7()), fake: aitest.NewFake(), now: time.Now().UTC().Truncate(time.Second)}
	sample := cvdoc.Sample()
	listing := contracts.JobListing{ID: uuid.Must(uuid.NewV7()), Title: "Senior Go Developer", Company: "Example Systems Kft.",
		Location: "Budapest, Hungary", Requirements: []string{}, NiceToHave: []string{}}
	e.listing = listing.ID
	tailored := contracts.TailoredCV{ID: uuid.Must(uuid.NewV7()), ListingID: listing.ID, Document: sample, Language: "en", Revision: 1,
		CoverLetter: &contracts.TailoredCoverLetter{Language: "en", Revision: 1, Filename: "Jordan Sample - Cover letter.pdf"}}
	renderer, err := cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: "http://127.0.0.1:1", Timeout: time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	w := autofill.New(autofill.Params{
		Store: store.NewPostgres(db.Pool, audit.NewWriter(telemetry.Info{Environment: "test"}, zap.NewNop(), tel)), AI: e.fake,
		Candidate: &fakeCandidate{cv: &sample, profile: profile(), saved: true},
		Jobs:      &fakeJobs{owner: e.owner, listings: map[uuid.UUID]contracts.JobListing{listing.ID: listing}},
		Tailoring: &fakeTailoring{owner: e.owner, ready: map[uuid.UUID]contracts.TailoredCV{listing.ID: tailored}}, Renderer: renderer,
		Clock: e.clock, NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
	})
	hooks := access.Hooks{
		BeforeAuthentication: func(next http.Handler) http.Handler { return next },
		AfterAuthentication: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				id := &auth.TokenIdentity{Id: e.owner.String(), UserName: "owner", Roles: []string{permissions.RoleOwner}}
				next.ServeHTTP(w, r.WithContext(auth.NewContext(r.Context(), auth.AuthState{LoggedIn: true, Identity: id})))
			})
		},
	}
	e.h = apptest.Handler(t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{w.Routes},
		BodyLimits: []middlewares.BodyLimit{autofill.BodyLimitRule}})
	return e
}

func (e *pgEnv) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *pgEnv) do(method, path string, body any) (int, string) {
	e.t.Helper()
	rec := apptest.Do(e.t, e.h, apptest.Request{Method: method, Path: path, Body: body})
	return rec.Code, rec.Body.String()
}

func (e *pgEnv) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestAutofillOnPostgres(t *testing.T) {
	e := newPG(t)
	status, body := e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": "How did you hear about us?", "answer": "From a colleague.",
		"tags": []string{"general"}})
	if status != 201 {
		t.Fatalf("create %d %s", status, body)
	}
	status, _ = e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": "how did you hear about us", "answer": "x"})
	if status != http.StatusConflict {
		t.Errorf("same question %d", status)
	}

	e.fake.On("autofill.draft", `{"answers":[{"id":"q1","answer":"I build payment services in Go.","option_ids":[],"checked":null,"confidence":0.8}]}`)
	status, body = e.do("POST", "/api/v1/autofill/plans", map[string]any{"page_url": "https://jobs.example.com/apply", "page_title": "Apply",
		"language": "en", "fields": []map[string]any{
			{"key": "a", "label": "First name", "type": "text", "required": true},
			{"key": "b", "label": "Gender", "type": "text", "required": false},
			{"key": "c", "label": "How did you hear about us?", "type": "text", "required": false},
			{"key": "d", "label": "Why us?", "type": "textarea", "required": false},
			{"key": "e", "label": "Resume", "type": "file", "required": true},
		}})
	if status != 201 || !strings.Contains(body, `"source":"answer_library"`) || !strings.Contains(body, `"source":"ai_draft"`) ||
		!strings.Contains(body, `"kind":"main_cv"`) {
		t.Fatalf("plan %d %s", status, body)
	}
	// The plan is stored with its fills; the field labels are not.
	var fills, host string
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT fills::text, page_host FROM autofill.plan`).Scan(&fills, &host); err != nil {
		t.Fatal(err)
	}
	if host != "jobs.example.com" || !strings.Contains(fills, `"Jordan"`) || strings.Contains(fills, "Gender") || !strings.Contains(fills, `"SENSITIVE_QUESTION"`) {
		t.Errorf("stored plan %s %s", host, fills)
	}
	if n := e.count(`SELECT times_used FROM autofill.answer WHERE question = 'How did you hear about us?'`); n != 1 {
		t.Errorf("times used %d", n)
	}

	// A cover letter upload for the listing: the tailored CV's letter is attached and stored.
	status, body = e.do("POST", "/api/v1/autofill/plans", map[string]any{"page_url": "https://jobs.example.com/apply", "page_title": "Apply",
		"listing_id": e.listing, "language": "en", "fields": []map[string]any{
			{"key": "l", "label": "Cover letter", "type": "file", "required": false},
		}})
	if status != 201 || !strings.Contains(body, `"file_kind":"cover_letter"`) || !strings.Contains(body, `"cover_letter_file"`) {
		t.Fatalf("letter plan %d %s", status, body)
	}
	var letterName string
	if err := e.db.Pool.QueryRow(context.Background(),
		`SELECT cover_letter_file->>'filename' FROM autofill.plan WHERE cover_letter_file IS NOT NULL`).Scan(&letterName); err != nil ||
		letterName != "Jordan Sample - Cover letter.pdf" {
		t.Errorf("stored letter %q %v", letterName, err)
	}
	if n := e.count(`SELECT count(*) FROM autofill.plan WHERE cover_letter_file IS NULL`); n != 1 {
		t.Errorf("plans without a letter %d", n)
	}

	// Learning drops the sensitive question; the known one is updated.
	status, body = e.do("POST", "/api/v1/autofill/answers/learn", map[string]any{"page_url": "https://jobs.example.com/apply", "items": []map[string]any{
		{"question": "Why us?", "answer": "I build payment services in Go.", "field_type": "textarea", "was_ai_draft": true},
		{"question": "How did you hear about us?", "answer": "From the careers page.", "field_type": "text", "was_ai_draft": false},
		{"question": "Ethnicity", "answer": "x", "field_type": "select", "was_ai_draft": false},
	}})
	if status != 200 || !strings.Contains(body, `"created":1`) || !strings.Contains(body, `"updated":1`) || !strings.Contains(body, `"dropped_sensitive":1`) {
		t.Fatalf("learn %d %s", status, body)
	}
	if n := e.count(`SELECT count(*) FROM autofill.answer WHERE search_text LIKE '%ethnicity%'`); n != 0 {
		t.Error("a sensitive answer was stored")
	}

	// Retire keeps the row.
	var id uuid.UUID
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT id FROM autofill.answer WHERE question_key = 'why us'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.do("DELETE", "/api/v1/autofill/answers/"+id.String(), nil); status != 204 {
		t.Errorf("retire %d", status)
	}
	if n := e.count(`SELECT count(*) FROM autofill.answer WHERE id = $1 AND retired_at IS NOT NULL`, id); n != 1 {
		t.Error("retired, kept")
	}

	// Audit records in the commands' transactions, without values or texts.
	rows, err := e.db.Pool.Query(context.Background(), `SELECT action, coalesce(after::text, '') FROM audit_log ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for rows.Next() {
		var action, after string
		if err := rows.Scan(&action, &after); err != nil {
			t.Fatal(err)
		}
		if lower := strings.ToLower(after); strings.Contains(lower, "jordan") || strings.Contains(lower, "colleague") ||
			strings.Contains(lower, "payment") || strings.Contains(lower, "ethnicity") {
			t.Errorf("audit %s holds a value: %s", action, after)
		}
		actions = append(actions, action)
	}
	rows.Close()
	want := "autofill.answer.create,autofill.plan.create,autofill.plan.create,autofill.answers.learn,autofill.answer.retire"
	if strings.Join(actions, ",") != want {
		t.Errorf("audit actions %v", actions)
	}
}

func TestTheAnswerListPagesOnPostgres(t *testing.T) {
	e := newPG(t)
	var ids []string
	for i := range 5 {
		status, body := e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": fmt.Sprintf("Question %d", i), "answer": "A"})
		if status != 201 {
			t.Fatal(body)
		}
		ids = append(ids, body[strings.Index(body, `"id":"`)+6:][:36])
	}
	var seen []string
	path := "/api/v1/autofill/answers?limit=2"
	for range 4 {
		var page answerPage
		rec := apptest.Do(t, e.h, apptest.Request{Method: "GET", Path: path})
		apptest.Decode(t, rec, &page)
		for _, it := range page.Items {
			seen = append(seen, it.ID)
		}
		if page.NextCursor == nil {
			break
		}
		path = "/api/v1/autofill/answers?limit=2&before=" + *page.NextCursor
	}
	// The same clock for all: equal created_at, ordered by id.
	if len(seen) != 5 || seen[0] != ids[4] || seen[4] != ids[0] {
		t.Errorf("paged %v, created %v", seen, ids)
	}
}

// Two "Save answers" of the same new question at once leave one active answer.
func TestConcurrentLearningKeepsOneAnswerOnPostgres(t *testing.T) {
	e := newPG(t)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, body := e.do("POST", "/api/v1/autofill/answers/learn", map[string]any{"page_url": "https://jobs.example.com/apply",
				"items": []map[string]any{{"question": "Why us?", "answer": fmt.Sprintf("Answer %d", i), "field_type": "textarea", "was_ai_draft": false}}})
			if status != 200 {
				t.Errorf("learn %d %s", status, body)
			}
		}()
	}
	wg.Wait()
	if n := e.count(`SELECT count(*) FROM autofill.answer WHERE retired_at IS NULL`); n != 1 {
		t.Errorf("%d active answers", n)
	}
}

// The app role may never delete what the module stored.
func TestTheAppRoleCannotDeleteAutofillRows(t *testing.T) {
	e := newPG(t)
	if status, body := e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": "Q?", "answer": "A"}); status != 201 {
		t.Fatal(body)
	}
	for _, table := range []string{"autofill.plan", "autofill.answer"} {
		_, err := e.db.Pool.Exec(context.Background(), "DELETE FROM "+table)
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("DELETE FROM %s: %v", table, err)
		}
	}
}
