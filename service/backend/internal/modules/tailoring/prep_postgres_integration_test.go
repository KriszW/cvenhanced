//go:build integration

package tailoring_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/google/uuid"
)

// readyTailoring makes a ready tailoring through the API and the job.
func (e *pgEnv) readyTailoring(inst instance) uuid.UUID {
	e.t.Helper()
	id := e.create(inst.h)
	if err := inst.w.Worker.Run(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	if got := e.get(id); got.Status != "ready" {
		e.t.Fatalf("tailoring %s", got.Status)
	}
	return id
}

func (e *pgEnv) startPrep(h http.Handler, id uuid.UUID) *httptestResult {
	rec := apptest.Do(e.t, h, apptest.Request{Method: "POST", Path: "/api/v1/tailorings/" + id.String() + "/interview-prep", Body: map[string]any{"count": 8}})
	return &httptestResult{code: rec.Code, body: rec.Body.String()}
}

type httptestResult struct {
	code int
	body string
}

func (e *pgEnv) latestPrep(id uuid.UUID) api.InterviewPrepLatest {
	e.t.Helper()
	rec := apptest.Do(e.t, e.h, apptest.Request{Method: "GET", Path: "/api/v1/tailorings/" + id.String() + "/interview-prep"})
	if rec.Code != 200 {
		e.t.Fatalf("get prep %d %s", rec.Code, rec.Body.String())
	}
	var out api.InterviewPrepLatest
	apptest.Decode(e.t, rec, &out)
	return out
}

func TestInterviewPrepOnPostgres(t *testing.T) {
	e := newPG(t)
	e.answer()
	e.fake.On(aitask.TaskInterviewPrep, prepAnswer)
	inst := e.instance(e.fake)
	id := e.readyTailoring(inst)
	if r := e.startPrep(inst.h, id); r.code != http.StatusAccepted {
		t.Fatalf("start %d %s", r.code, r.body)
	}
	if err := inst.w.Worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	p := e.latestPrep(id).Prep
	if p == nil || p.Status != "ready" || len(p.Questions) != 6 || p.Version != 1 || len(p.HonestyReport.Dropped) != 3 {
		t.Fatalf("prep %+v", p)
	}

	// Notes find their preparation through the stored questions (JSONB containment).
	q := p.Questions[2].Id
	rec := apptest.Do(t, e.h, apptest.Request{Method: "PUT", Path: "/api/v1/tailorings/" + id.String() + "/interview-prep/questions/" + q.String() + "/notes",
		Body: map[string]any{"notes": "Say it plainly: no Rust yet.", "answer_draft": "I have not used Rust in production."}})
	if rec.Code != 200 {
		t.Fatalf("notes %d %s", rec.Code, rec.Body.String())
	}
	rec = apptest.Do(t, e.h, apptest.Request{Method: "PUT", Path: "/api/v1/tailorings/" + id.String() + "/interview-prep/checklist",
		Body: map[string]any{"prep_id": p.Id, "checked": []bool{false, true, false}}})
	if rec.Code != 200 {
		t.Fatalf("checklist %d %s", rec.Code, rec.Body.String())
	}
	got := e.latestPrep(id).Prep
	if got.Questions[2].Notes != "Say it plainly: no Rust yet." || got.Questions[2].AnswerDraft == "" || !got.Checklist[1].Checked || got.Checklist[0].Checked {
		t.Errorf("owner's notes %+v %+v", got.Questions[2], got.Checklist)
	}
	if rec := apptest.Do(t, e.h, apptest.Request{Method: "GET", Path: "/api/v1/tailorings/" + id.String() + "/interview-prep/export?format=docx"}); rec.Code != 200 ||
		!strings.HasPrefix(rec.Body.String(), "PK") {
		t.Errorf("docx %d", rec.Code)
	}

	// A second version, listed newest first.
	e.advance(time.Second)
	if r := e.startPrep(inst.h, id); r.code != http.StatusAccepted {
		t.Fatalf("second %d %s", r.code, r.body)
	}
	if err := inst.w.Worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	var page api.InterviewPrepVersionPage
	apptest.Decode(t, apptest.Do(t, e.h, apptest.Request{Method: "GET", Path: "/api/v1/tailorings/" + id.String() + "/interview-prep/versions"}), &page)
	if len(page.Items) != 2 || page.Items[0].Version != 2 || page.Items[1].Version != 1 || page.Items[0].QuestionCount != 6 {
		t.Errorf("versions %+v", page.Items)
	}
	if v1 := apptest.Do(t, e.h, apptest.Request{Method: "GET", Path: "/api/v1/tailorings/" + id.String() + "/interview-prep?version=1"}); !strings.Contains(v1.Body.String(), "no Rust yet") {
		t.Error("version 1 lost its notes")
	}

	// Audit records in the commands' and the job's transactions, without the owner's or the AI's text.
	rows, err := e.db.Pool.Query(context.Background(), `SELECT action, coalesce(before::text, ''), coalesce(after::text, '') FROM audit_log
		WHERE action LIKE 'tailoring.interview_prep.%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for rows.Next() {
		var action, before, after string
		if err := rows.Scan(&action, &before, &after); err != nil {
			t.Fatal(err)
		}
		if lower := strings.ToLower(before + after); strings.Contains(lower, "rust") || strings.Contains(lower, "latency") {
			t.Errorf("audit %s holds text: %s %s", action, before, after)
		}
		actions = append(actions, action)
	}
	rows.Close()
	want := "tailoring.interview_prep.create,tailoring.interview_prep.complete,tailoring.interview_prep.notes.save," +
		"tailoring.interview_prep.checklist.save,tailoring.interview_prep.create,tailoring.interview_prep.complete"
	if strings.Join(actions, ",") != want {
		t.Errorf("audit actions %v", actions)
	}
}

// Concurrent requests for one tailoring: one preparation is queued, the others are told one is
// being written (the tailoring's row lock serialises them; the unique version is the backstop).
func TestConcurrentPrepRequestsQueueOneOnPostgres(t *testing.T) {
	e := newPG(t)
	e.answer()
	inst := e.instance(e.fake)
	id := e.readyTailoring(inst)
	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = e.startPrep(inst.h, id).code
		}()
	}
	wg.Wait()
	accepted := 0
	for _, c := range codes {
		switch c {
		case http.StatusAccepted:
			accepted++
		case http.StatusConflict:
		default:
			t.Errorf("answer %d", c)
		}
	}
	if accepted != 1 || e.count(`SELECT count(*) FROM tailoring.interview_prep WHERE tailoring_id = $1`, id) != 1 {
		t.Errorf("%d accepted %v", accepted, codes)
	}
}

// Two instances (or two releases side by side) run the job at the same time: every preparation is
// written once.
func TestThePrepJobRunsTwiceOnPostgres(t *testing.T) {
	e := newPG(t)
	e.answer()
	e.fake.On(aitask.TaskInterviewPrep, prepAnswer)
	inst := e.instance(e.fake)
	var tailorings []uuid.UUID
	for range 4 {
		id := e.readyTailoring(inst)
		if r := e.startPrep(inst.h, id); r.code != http.StatusAccepted {
			t.Fatalf("start %d %s", r.code, r.body)
		}
		tailorings = append(tailorings, id)
		e.advance(time.Millisecond)
	}
	instances := []instance{e.instance(e.fake), e.instance(e.fake), e.instance(e.fake)}
	var wg sync.WaitGroup
	for _, in := range instances {
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := in.w.Worker.Run(context.Background()); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	wg.Wait()
	if calls := len(e.fake.CallsFor(aitask.TaskInterviewPrep)); calls != len(tailorings) {
		t.Errorf("%d AI calls for %d preparations", calls, len(tailorings))
	}
	for _, id := range tailorings {
		if p := e.latestPrep(id).Prep; p.Status != "ready" {
			t.Errorf("%s: %s", id, p.Status)
		}
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'tailoring.interview_prep.complete'`); n != len(tailorings) {
		t.Errorf("%d completions", n)
	}
	if n := e.count(`SELECT count(*) FROM tailoring.interview_prep WHERE attempts <> 1`); n != 0 {
		t.Errorf("%d preparations were claimed more than once", n)
	}
}

func TestTheAppRoleCannotDeleteInterviewPreps(t *testing.T) {
	e := newPG(t)
	e.answer()
	inst := e.instance(e.fake)
	id := e.readyTailoring(inst)
	e.startPrep(inst.h, id)
	_, err := e.db.Pool.Exec(context.Background(), "DELETE FROM tailoring.interview_prep")
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("delete gave %v", err)
	}
}
