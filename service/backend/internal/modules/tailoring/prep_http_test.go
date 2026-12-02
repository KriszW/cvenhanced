package tailoring_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/worker"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// prepAnswer is an AI answer for the sample CV with one invented number, one invented item and
// one gap presented as experience: the check drops those three and keeps the rest.
const prepAnswer = `{
  "questions": [
    {"category": "technical", "question": "How did you make the card payment API faster?", "why_they_ask": "The role owns latency-sensitive services.",
     "talking_points": [
       {"text": "Led the move to an event-driven design, cutting p95 latency by 40%.", "evidence_item_ids": ["0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001"]},
       {"text": "Cut p95 latency by 90%.", "evidence_item_ids": ["0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001"]},
       {"text": "Ran the payments core at Example Bank.", "evidence_item_ids": ["0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000ff"]}
     ],
     "answer_outline": "Situation: a slow card payment API. Action: an event-driven design. Result: p95 latency down by 40%.",
     "gap_requirement": null, "gap_strategy": null},
    {"category": "behavioural", "question": "Tell me about someone you mentored.", "why_they_ask": "Seniors grow others.",
     "talking_points": [{"text": "Mentored four engineers; two of them now lead teams.", "evidence_item_ids": ["0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001"]}],
     "answer_outline": "Situation: four engineers new to payments. Result: two now lead teams.", "gap_requirement": null, "gap_strategy": null},
    {"category": "gap", "question": "This team writes Rust. How would you get there?", "why_they_ask": "Your CV does not show Rust.",
     "talking_points": [{"text": "Built Go services on PostgreSQL and Kafka.", "evidence_item_ids": ["0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001"]}],
     "answer_outline": null, "gap_requirement": "Rust",
     "gap_strategy": "I have shipped Rust services. I have not used Rust in production; I have built the same kind of services in Go."},
    {"category": "motivation", "question": "Why this role?", "why_they_ask": "Motivation.",
     "talking_points": [], "answer_outline": null, "gap_requirement": null, "gap_strategy": null},
    {"category": "company", "question": "What do you know about us?", "why_they_ask": "Preparation.",
     "talking_points": [], "answer_outline": null, "gap_requirement": null, "gap_strategy": null},
    {"category": "role", "question": "Walk me through your CV.", "why_they_ask": "The basics.",
     "talking_points": [], "answer_outline": null, "gap_requirement": null, "gap_strategy": null}
  ],
  "questions_to_ask_them": ["What does a good first quarter look like?", "How is on-call shared?"],
  "checklist": ["Re-read the listing's responsibilities.", "Prepare two stories.", "Test the video call."]
}`

func (e *env) prep(id uuid.UUID, query string) api.InterviewPrepLatest {
	e.t.Helper()
	rec := e.do("GET", "/api/v1/tailorings/"+id.String()+"/interview-prep"+query, nil)
	if rec.Code != 200 {
		e.t.Fatalf("get prep: %d %s", rec.Code, rec.Body.String())
	}
	var out api.InterviewPrepLatest
	apptest.Decode(e.t, rec, &out)
	return out
}

func (e *env) startPrep(id uuid.UUID, body map[string]any) api.InterviewPrep {
	e.t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	rec := e.do("POST", "/api/v1/tailorings/"+id.String()+"/interview-prep", body)
	if rec.Code != http.StatusAccepted {
		e.t.Fatalf("start prep: %d %s", rec.Code, rec.Body.String())
	}
	var out api.InterviewPrep
	apptest.Decode(e.t, rec, &out)
	e.advance(time.Second)
	return out
}

// readyPrep is a ready tailoring with a ready preparation.
func (e *env) readyPrep() (api.Tailoring, api.InterviewPrep) {
	e.t.Helper()
	t := e.ready()
	e.fake.On(aitask.TaskInterviewPrep, prepAnswer)
	e.startPrep(t.Id, map[string]any{"focus": []string{"technical", "behavioural"}, "count": 8})
	e.run()
	latest := e.prep(t.Id, "")
	if latest.Prep == nil || latest.Prep.Status != statusReady {
		e.t.Fatalf("prep not ready: %+v", latest)
	}
	return t, *latest.Prep
}

func TestEveryPrepRouteNeedsAnIdentity(t *testing.T) {
	e := newEnv(t, nil)
	id, q := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	base := "/api/v1/tailorings/" + id + "/interview-prep"
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{"POST", base, map[string]any{}}, {"GET", base, nil}, {"GET", base + "/versions", nil}, {"GET", base + "/basic", nil},
		{"PUT", base + "/questions/" + q + "/notes", map[string]any{"notes": "x"}},
		{"PUT", base + "/checklist", map[string]any{"prep_id": q, "checked": []bool{}}}, {"GET", base + "/export?format=pdf", nil},
	} {
		apptest.ExpectError(t, e.do(r.method, r.path, r.body, anonymous, "1"), apierrors.LoginRequired)
	}
	if len(e.store.Audits()) != 0 {
		t.Error("nothing is written for an anonymous request")
	}
}

// POST answers 202 at once; the job writes the preparation; GET polls it. The honesty check
// drops what the main CV does not support, and reports it.
func TestInterviewPrepRunsInTheBackground(t *testing.T) {
	e := newEnv(t, nil)
	tl := e.ready()
	if latest := e.prep(tl.Id, ""); latest.Prep != nil || latest.VersionCount != 0 {
		t.Fatalf("before any: %+v", latest)
	}
	e.fake.On(aitask.TaskInterviewPrep, prepAnswer)
	created := e.startPrep(tl.Id, map[string]any{"focus": []string{"technical", "behavioural"}, "count": 8})
	if created.Status != statusPending || created.Version != 1 || created.Count != 8 || created.Language != "en" ||
		!slices.Equal(created.Focus, []api.InterviewQuestionCategory{"technical", "behavioural"}) || len(created.Questions) != 0 {
		t.Fatalf("created %+v", created)
	}
	if latest := e.prep(tl.Id, ""); latest.Prep.Status != statusPending || latest.VersionCount != 1 {
		t.Fatalf("before the job: %+v", latest)
	}
	e.run()
	got := e.prep(tl.Id, "").Prep
	if got.Status != statusReady || len(got.Questions) != 6 || got.CompletedAt == nil || got.HonestyReport == nil {
		t.Fatalf("after the job: %+v", got)
	}
	tech, gap := got.Questions[0], got.Questions[2]
	if tech.Id == uuid.Nil || len(tech.TalkingPoints) != 1 || tech.AnswerOutline == nil || tech.Notes != "" {
		t.Errorf("technical %+v", tech)
	}
	if gap.Category != "gap" || *gap.GapRequirement != "Rust" ||
		*gap.GapStrategy != "I have not used Rust in production; I have built the same kind of services in Go." {
		t.Errorf("gap %+v", gap)
	}
	var rulesGot []string
	for _, f := range got.HonestyReport.Dropped {
		rulesGot = append(rulesGot, string(f.Rule))
	}
	if strings.Join(rulesGot, ",") != "new_number,unknown_evidence,gap_claimed" {
		t.Errorf("dropped %v", rulesGot)
	}
	if len(got.QuestionsToAskThem) != 2 || len(got.Checklist) != 3 || got.Checklist[0].Checked {
		t.Errorf("lists %+v %+v", got.QuestionsToAskThem, got.Checklist)
	}
	if actions := e.auditActions(); !slices.Contains(actions, "tailoring.interview_prep.create") || !slices.Contains(actions, "tailoring.interview_prep.complete") {
		t.Errorf("audit %v", actions)
	}
	if e.metricSum("tailoring_interview_preps", "outcome", "ready") != 1 || e.metricSum("tailoring_interview_prep_dropped_talking_points") != 2 ||
		e.metricSum("tailoring_honesty_reverted_changes", "kind", "interview_prep") != 3 {
		t.Error("metrics")
	}
	calls := e.fake.CallsFor(aitask.TaskInterviewPrep)
	if len(calls) != 1 || !strings.Contains(calls[0].Messages[len(calls[0].Messages)-1].Text, `"count":8`) {
		t.Error("the request does not carry the count")
	}
	e.run()
	if len(e.fake.CallsFor(aitask.TaskInterviewPrep)) != 1 {
		t.Error("a ready preparation ran again")
	}
}

func TestInterviewPrepPreconditions(t *testing.T) {
	e := newEnv(t, nil)
	pending := e.create(nil)
	path := "/api/v1/tailorings/" + pending.Id.String() + "/interview-prep"
	apptest.ExpectError(t, e.do("POST", path, map[string]any{}), apierrors.TailoringNotReady)
	apptest.ExpectError(t, e.do("GET", path+"/basic", nil), apierrors.TailoringNotReady)
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings/"+uuid.Must(uuid.NewV7()).String()+"/interview-prep", map[string]any{}),
		apierrors.TailoringNotFound)
	e.answer(nil)
	e.run()
	apptest.ExpectError(t, e.do("POST", path, map[string]any{"count": 5}), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("POST", path, map[string]any{"focus": []string{"small_talk"}}), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("GET", path+"?version=1", nil), apierrors.InterviewPrepNotFound)
	e.startPrep(pending.Id, nil)
	apptest.ExpectError(t, e.do("POST", path, map[string]any{}), apierrors.InterviewPrepInProgress)
	// Another owner's tailoring is not found.
	other := uuid.Must(uuid.NewV7()).String()
	apptest.ExpectError(t, e.do("GET", path, nil, "X-Test-Owner", other), apierrors.TailoringNotFound)
	apptest.ExpectError(t, e.do("POST", path, map[string]any{}, "X-Test-Owner", other), apierrors.TailoringNotFound)
	if got := e.prep(pending.Id, "").Prep; got.Count != 12 || len(got.Focus) != 0 {
		t.Errorf("defaults %+v", got)
	}
}

// Every request makes a new version; the earlier ones stay readable and are listed newest first.
func TestEveryPrepIsANewVersion(t *testing.T) {
	e := newEnv(t, nil)
	tl, first := e.readyPrep()
	second := e.startPrep(tl.Id, map[string]any{"count": 6})
	if second.Version != 2 {
		t.Fatalf("second %+v", second)
	}
	latest := e.prep(tl.Id, "")
	if latest.Prep.Version != 2 || latest.VersionCount != 2 || latest.Prep.Status != statusPending {
		t.Errorf("latest %+v", latest)
	}
	if v1 := e.prep(tl.Id, "?version=1"); v1.Prep.Id != first.Id || v1.Prep.Status != statusReady || v1.VersionCount != 2 {
		t.Errorf("version 1 %+v", v1)
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings/"+tl.Id.String()+"/interview-prep?version=9", nil), apierrors.InterviewPrepNotFound)
	e.run()
	var page api.InterviewPrepVersionPage
	apptest.Decode(t, e.do("GET", "/api/v1/tailorings/"+tl.Id.String()+"/interview-prep/versions?limit=1", nil), &page)
	if len(page.Items) != 1 || page.Items[0].Version != 2 || page.Items[0].QuestionCount != 6 || page.NextCursor == nil {
		t.Fatalf("first page %+v", page)
	}
	apptest.Decode(t, e.do("GET", "/api/v1/tailorings/"+tl.Id.String()+"/interview-prep/versions?limit=1&before="+*page.NextCursor, nil), &page)
	if len(page.Items) != 1 || page.Items[0].Version != 1 || page.NextCursor != nil {
		t.Errorf("second page %+v", page)
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings/"+uuid.Must(uuid.NewV7()).String()+"/interview-prep/versions", nil),
		apierrors.TailoringNotFound)
}

// The owner's notes and answer drafts are saved as they are (never policed), per question, and
// the audit record holds lengths only.
func TestTheOwnersNotesAreKept(t *testing.T) {
	e := newEnv(t, nil)
	tl, p := e.readyPrep()
	q := p.Questions[1].Id
	path := "/api/v1/tailorings/" + tl.Id.String() + "/interview-prep/questions/" + q.String() + "/notes"
	rec := e.do("PUT", path, map[string]any{"notes": "Mention the 500 people I led at Example Bank.", "answer_draft": "Draft one."})
	if rec.Code != 200 {
		t.Fatalf("save %d %s", rec.Code, rec.Body.String())
	}
	var saved api.InterviewPrepNotesSaved
	apptest.Decode(t, rec, &saved)
	if saved.PrepId != p.Id || saved.QuestionId != q {
		t.Errorf("saved %+v", saved)
	}
	e.advance(time.Second)
	if rec := e.do("PUT", path, map[string]any{"notes": "Mention the 500 people I led at Example Bank. Smile."}); rec.Code != 200 {
		t.Fatalf("save again %d", rec.Code)
	}
	got := e.prep(tl.Id, "").Prep.Questions[1]
	if got.Notes != "Mention the 500 people I led at Example Bank. Smile." || got.AnswerDraft != "Draft one." || got.NotesUpdatedAt == nil {
		t.Errorf("notes %+v", got)
	}
	if other := e.prep(tl.Id, "").Prep.Questions[0]; other.Notes != "" {
		t.Error("the notes landed on another question")
	}
	apptest.ExpectError(t, e.do("PUT", "/api/v1/tailorings/"+tl.Id.String()+"/interview-prep/questions/"+uuid.Must(uuid.NewV7()).String()+"/notes",
		map[string]any{"notes": "x"}), apierrors.InterviewPrepQuestionNotFound)
	apptest.ExpectError(t, e.do("PUT", path, map[string]any{"notes": "x"}, "X-Test-Owner", uuid.Must(uuid.NewV7()).String()), apierrors.TailoringNotFound)
	apptest.ExpectError(t, e.do("PUT", path, map[string]any{"notes": strings.Repeat("x", 10001)}), apierrors.ValidationFailed)
	saves := 0
	for _, a := range e.store.Audits() {
		if a.Action != "tailoring.interview_prep.notes.save" {
			continue
		}
		saves++
		if data := jsonOf(t, a.Before) + jsonOf(t, a.After); strings.Contains(data, "Example Bank") || strings.Contains(data, "Draft") {
			t.Errorf("the audit holds the notes: %s", data)
		}
	}
	if saves != 2 {
		t.Errorf("%d note saves audited", saves)
	}
}

func TestTheChecklistIsSavedWithTheNotes(t *testing.T) {
	e := newEnv(t, nil)
	tl, p := e.readyPrep()
	path := "/api/v1/tailorings/" + tl.Id.String() + "/interview-prep/checklist"
	rec := e.do("PUT", path, map[string]any{"prep_id": p.Id, "checked": []bool{true, false, true}})
	if rec.Code != 200 {
		t.Fatalf("save %d %s", rec.Code, rec.Body.String())
	}
	got := e.prep(tl.Id, "").Prep.Checklist
	if !got[0].Checked || got[1].Checked || !got[2].Checked || got[2].Text != "Test the video call." {
		t.Errorf("checklist %+v", got)
	}
	apptest.ExpectError(t, e.do("PUT", path, map[string]any{"prep_id": p.Id, "checked": []bool{true}}), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("PUT", path, map[string]any{"prep_id": uuid.Must(uuid.NewV7()), "checked": []bool{}}), apierrors.InterviewPrepNotFound)
	pending := e.startPrep(tl.Id, nil)
	apptest.ExpectError(t, e.do("PUT", path, map[string]any{"prep_id": pending.Id, "checked": []bool{}}), apierrors.InterviewPrepNotReady)
	if !slices.Contains(e.auditActions(), "tailoring.interview_prep.checklist.save") {
		t.Error("not audited")
	}
}

func TestThePrepIsDownloadable(t *testing.T) {
	e := newEnv(t, nil)
	tl := e.ready()
	path := "/api/v1/tailorings/" + tl.Id.String() + "/interview-prep/export"
	apptest.ExpectError(t, e.do("GET", path+"?format=pdf", nil), apierrors.InterviewPrepNotFound)
	e.fake.On(aitask.TaskInterviewPrep, prepAnswer)
	e.startPrep(tl.Id, nil)
	apptest.ExpectError(t, e.do("GET", path+"?format=pdf", nil), apierrors.InterviewPrepNotReady)
	apptest.ExpectError(t, e.do("GET", path+"?format=pdf&version=1", nil), apierrors.InterviewPrepNotReady)
	e.run()
	q := e.prep(tl.Id, "").Prep.Questions[0].Id
	if rec := e.do("PUT", "/api/v1/tailorings/"+tl.Id.String()+"/interview-prep/questions/"+q.String()+"/notes",
		map[string]any{"notes": "Start with the numbers."}); rec.Code != 200 {
		t.Fatalf("notes %d", rec.Code)
	}
	rec := e.do("GET", path+"?format=pdf", nil)
	const name = "Jordan Sample - Example Systems Kft - Senior Go Developer - Interview preparation"
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), name+".pdf") || !strings.HasPrefix(rec.Body.String(), "%PDF") {
		t.Errorf("pdf %d %v", rec.Code, rec.Header())
	}
	rec = e.do("GET", path+"?format=docx", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "PK") || !strings.Contains(rec.Header().Get("Content-Disposition"), name+".docx") {
		t.Errorf("docx %d %v", rec.Code, rec.Header())
	}
	// A new version being written: the newest ready one is still the download.
	e.startPrep(tl.Id, nil)
	if rec := e.do("GET", path+"?format=docx", nil); rec.Code != 200 {
		t.Errorf("while writing a new one: %d", rec.Code)
	}
	if rec := e.do("GET", path+"?format=docx&version=1", nil); rec.Code != 200 {
		t.Errorf("version 1: %d", rec.Code)
	}
}

func TestPrepFailuresAreRetriedOnceThenStored(t *testing.T) {
	e := newEnv(t, nil)
	tl := e.ready()
	e.fake.Script(aitask.TaskInterviewPrep, aitest.Timeout(), aitest.Timeout(), aitest.Timeout(), aitest.Text(prepAnswer))
	p := e.startPrep(tl.Id, nil)
	e.run()
	if got := e.prep(tl.Id, "").Prep; got.Status != statusPending || got.ErrorCode != nil {
		t.Fatalf("after a transient failure: %+v", got)
	}
	e.advance(2 * time.Minute)
	e.run()
	if got := e.prep(tl.Id, "").Prep; got.Status != statusReady || got.Id != p.Id {
		t.Fatalf("after the retry: %+v", got)
	}

	e.fake.Script(aitask.TaskInterviewPrep, aitest.Refused())
	e.startPrep(tl.Id, nil)
	e.run()
	if got := e.prep(tl.Id, "").Prep; got.Status != statusFailed || *got.ErrorCode != "AI_REFUSED" || got.Version != 2 {
		t.Errorf("refused: %+v", got)
	}

	// An answer the honesty check keeps nothing of fails as such.
	e.fake.On(aitask.TaskInterviewPrep, `{"questions":[{"category":"role","question":" ","why_they_ask":"","talking_points":[],
		"answer_outline":null,"gap_requirement":null,"gap_strategy":null}],"questions_to_ask_them":[],"checklist":[]}`)
	e.startPrep(tl.Id, nil)
	e.run()
	if got := e.prep(tl.Id, "").Prep; got.Status != statusFailed || *got.ErrorCode != "INTERVIEW_PREP_NOTHING_TRUTHFUL" {
		t.Errorf("nothing truthful: %+v", got)
	}
	if e.metricSum("tailoring_interview_preps", "outcome", "retry") != 1 || e.metricSum("tailoring_interview_preps", "outcome", "failed") != 2 {
		t.Error("outcomes not counted")
	}
	// A failed preparation does not block a new one.
	e.fake.On(aitask.TaskInterviewPrep, prepAnswer)
	if next := e.startPrep(tl.Id, nil); next.Version != 4 {
		t.Errorf("next %+v", next)
	}
}

// The job is safe to run twice at once: one claim, one AI call, one result.
func TestThePrepJobRunsTwiceAtOnce(t *testing.T) {
	e := newEnv(t, nil)
	tl := e.ready()
	e.fake.On(aitask.TaskInterviewPrep, prepAnswer)
	e.startPrep(tl.Id, nil)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.run()
		}()
	}
	wg.Wait()
	if calls := len(e.fake.CallsFor(aitask.TaskInterviewPrep)); calls != 1 {
		t.Errorf("%d AI calls", calls)
	}
	completes := 0
	for _, a := range e.auditActions() {
		if a == "tailoring.interview_prep.complete" {
			completes++
		}
	}
	if completes != 1 || e.prep(tl.Id, "").Prep.Status != statusReady {
		t.Errorf("%d completions", completes)
	}
}

// A run that outlives its lease loses the preparation to the run that took it over.
func TestALatePrepRunDoesNotOverwriteTheRunThatTookOver(t *testing.T) {
	fake := aitest.NewFake()
	e := newEnv(t, fake)
	e.fake = fake
	tl := e.ready()
	blocking := &blockingAI{Client: fake, started: make(chan struct{}), release: make(chan struct{})}
	slow := newEnvSharing(t, e, blocking)
	fake.On(aitask.TaskInterviewPrep, prepAnswer)
	e.startPrep(tl.Id, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = slow.Run(context.Background())
	}()
	<-blocking.started
	e.advance(worker.DefaultLease + time.Minute)
	e.run()
	close(blocking.release)
	<-done
	if got := e.prep(tl.Id, "").Prep; got.Status != statusReady {
		t.Errorf("%+v", got)
	}
	completes := 0
	for _, a := range e.auditActions() {
		if a == "tailoring.interview_prep.complete" {
			completes++
		}
	}
	if completes != 1 || e.metricSum("tailoring_interview_preps", "outcome", "released") != 1 {
		t.Errorf("%d completions", completes)
	}
}

// newEnvSharing is a second worker on the same store (another instance), with its own AI client.
func newEnvSharing(t *testing.T, e *env, client ai.Client) *worker.Worker {
	t.Helper()
	return worker.New(worker.Deps{Store: e.store, AI: client, Candidate: e.candidate, Jobs: e.jobs, Clock: e.clock,
		NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) }, Metrics: metrics.New(e.meter), RetryDelay: time.Minute})
}

func TestStoppingPutsThePrepBack(t *testing.T) {
	e := newEnv(t, nil)
	tl := e.ready()
	e.fake.On(aitask.TaskInterviewPrep, prepAnswer)
	blocking := &blockingAI{Client: e.fake, started: make(chan struct{}), release: make(chan struct{})}
	w := newEnvSharing(t, e, blocking)
	e.startPrep(tl.Id, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = w.Run(ctx)
	}()
	<-blocking.started
	cancel()
	<-done
	got := e.prep(tl.Id, "").Prep
	if got.Status != statusPending {
		t.Fatalf("after stopping: %+v", got)
	}
	e.run()
	if got := e.prep(tl.Id, "").Prep; got.Status != statusReady {
		t.Errorf("next run %+v", got)
	}
}

// Without AI there is no AI preparation, but the basic set works from the stored tailoring.
func TestTheBasicSetNeedsNoAI(t *testing.T) {
	e := newEnv(t, ai.NotConfigured(ai.Options{}))
	sample := cvdoc.Sample()
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	id := uuid.Must(uuid.NewV7())
	e.store.Put(domain.Tailoring{ID: id, OwnerID: e.owner, ListingID: e.listing.ID, ListingTitle: e.listing.Title, ListingCompany: e.listing.Company,
		Status: domain.StatusReady, Language: "en", TemplateID: cvdoc.TemplateATSClassic, SourceRevision: 7, Source: &sample, Document: &sample,
		Revision: 1, Match: &domain.Match{MissingKeywords: []string{"Rust"}, RequirementCoverage: []domain.Coverage{
			{Requirement: "PostgreSQL", Covered: true, EvidenceItemIDs: []uuid.UUID{uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000008")}},
			{Requirement: "Rust", Covered: false, EvidenceItemIDs: []uuid.UUID{}},
		}}, ChangeLog: []domain.Change{}, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now})
	path := "/api/v1/tailorings/" + id.String() + "/interview-prep"
	apptest.ExpectError(t, e.do("POST", path, map[string]any{}), apierrors.AINotConfigured)
	rec := e.do("GET", path+"/basic", nil)
	if rec.Code != 200 {
		t.Fatalf("basic %d %s", rec.Code, rec.Body.String())
	}
	var b api.BasicInterviewPrep
	apptest.Decode(t, rec, &b)
	if b.TailoringId != id || len(b.Questions) < 6 || b.Questions[0].Code != "experience_with" || *b.Questions[0].Params.Requirement != "PostgreSQL" ||
		len(b.Questions[0].EvidenceItemIds) != 1 || b.Questions[1].Code != "gap" || *b.Questions[1].Params.Requirement != "Rust" {
		t.Errorf("basic %+v", b.Questions)
	}
	if len(b.QuestionsToAskThem) != 4 || len(b.Checklist) != 5 || b.Checklist[0] != "reread_listing" {
		t.Errorf("lists %+v %+v", b.QuestionsToAskThem, b.Checklist)
	}
	if !strings.Contains(rec.Body.String(), `"company":"Example Systems Kft."`) {
		t.Error("the company is not a parameter")
	}
	// Without the listing the stored match analysis is enough.
	delete(e.jobs.listings, e.listing.ID)
	if rec := e.do("GET", path+"/basic", nil); rec.Code != 200 {
		t.Errorf("without the listing %d", rec.Code)
	}
	if len(e.store.Audits()) != 0 || len(e.store.Preps()) != 0 {
		t.Error("the basic set stores nothing")
	}
}
