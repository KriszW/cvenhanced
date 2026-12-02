package candidate_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/suggesting"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func (e *env) analyse() api.CvSuggestionRun {
	e.t.Helper()
	rec := e.do("POST", "/api/v1/cv/suggestions", map[string]any{"locale": "hu"})
	if rec.Code != http.StatusAccepted {
		e.t.Fatalf("analyse %d %s", rec.Code, rec.Body.String())
	}
	var run api.CvSuggestionRun
	apptest.Decode(e.t, rec, &run)
	return run
}

func (e *env) latest() api.CvSuggestionRun {
	e.t.Helper()
	rec := e.do("GET", "/api/v1/cv/suggestions/latest", nil)
	if rec.Code != 200 {
		e.t.Fatalf("latest %d %s", rec.Code, rec.Body.String())
	}
	var run api.CvSuggestionRun
	apptest.Decode(e.t, rec, &run)
	return run
}

func (e *env) accept(run uuid.UUID, n int32, text string, revision int32) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/cv/suggestions/"+run.String()+"/items/"+strconv.Itoa(int(n))+"/accept",
		map[string]any{"text": text, "revision": revision})
}

func (e *env) dismiss(run uuid.UUID, n int32) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/cv/suggestions/"+run.String()+"/items/"+strconv.Itoa(int(n))+"/dismiss", nil)
}

func find(run api.CvSuggestionRun, code api.CvSuggestionMessageCode) api.CvSuggestion {
	for _, s := range run.Items {
		if s.MessageCode == code {
			return s
		}
	}
	return api.CvSuggestion{N: -1}
}

// Without an AI provider the analysis is the checks alone, ready at once; they can be accepted
// (where they name one text field) or dismissed.
func TestSuggestionsWithoutAIAreTheChecks(t *testing.T) {
	e := newEnv(t)
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/suggestions/latest", nil), apierrors.CvSuggestionsNotFound)
	doc := cvdoc.Sample()
	doc.Basics.Email, doc.Basics.Phone = "", ""
	doc.Work[1].Highlights = []string{strings.Repeat("Built the route planning service ", 8)}
	saved := e.save(0, doc)

	run := e.analyse()
	if run.Status != api.CvSuggestionRunStatusReady || run.AiStatus != api.CvSuggestionRunAiStatusNotConfigured || run.CompletedAt == nil ||
		run.CvRevision != saved.Revision {
		t.Fatalf("run %+v", run)
	}
	email, phone, long := find(run, api.MissingEmail), find(run, api.MissingPhone), find(run, api.LongBullet)
	if email.N < 0 || phone.N < 0 || long.N < 0 || !email.Applicable || long.ItemId == nil || *long.ItemId != doc.Work[1].ID ||
		long.Field != "/highlights/0" {
		t.Fatalf("items %+v", run.Items)
	}
	if n := counter(t, e.reader, "candidate_suggestion_runs", ""); n != 1 {
		t.Errorf("runs %d", n)
	}

	rec := e.accept(run.Id, email.N, "jordan@example.com", saved.Revision)
	if rec.Code != 200 {
		t.Fatalf("accept %d %s", rec.Code, rec.Body.String())
	}
	var after api.CvSaved
	apptest.Decode(t, rec, &after)
	if after.Revision != saved.Revision+1 || e.getCV().Document.Basics.Email != "jordan@example.com" {
		t.Errorf("after %+v", after)
	}
	// The same revision-checked save as the editor: a stale revision is a conflict.
	apptest.ExpectError(t, e.accept(run.Id, long.N, "Built the route planning service.", saved.Revision), apierrors.CvRevisionConflict)
	apptest.ExpectError(t, e.accept(run.Id, email.N, "other@example.com", after.Revision), apierrors.CvSuggestionClosed)
	body := apptest.ExpectError(t, e.accept(run.Id, phone.N, "not a phone that fits forty characters at all", after.Revision), apierrors.ValidationFailed)
	if !strings.Contains(mustJSON(t, body.Details), "/text") {
		t.Errorf("details %v", body.Details)
	}
	if rec := e.dismiss(run.Id, phone.N); rec.Code != http.StatusNoContent {
		t.Fatalf("dismiss %d %s", rec.Code, rec.Body.String())
	}
	apptest.ExpectError(t, e.dismiss(run.Id, phone.N), apierrors.CvSuggestionClosed)
	apptest.ExpectError(t, e.dismiss(run.Id, 99), apierrors.CvSuggestionsNotFound)
	apptest.ExpectError(t, e.dismiss(uuid.Must(uuid.NewV7()), 0), apierrors.CvSuggestionsNotFound)

	latest := e.latest()
	if latest.Items[email.N].State != api.Accepted || latest.Items[email.N].FinalText == nil || latest.Items[phone.N].State != api.Dismissed ||
		latest.Items[phone.N].DecidedAt == nil || latest.Items[long.N].State != api.Open {
		t.Errorf("states %+v", latest.Items)
	}
	got := []string{}
	for _, a := range e.store.Audits() {
		got = append(got, a.Action)
	}
	want := []string{store.ActionCVSave, store.ActionSuggestionsCreate, store.ActionSuggestionAccept, store.ActionSuggestionDismiss}
	if !slices.Equal(got, want) {
		t.Errorf("audits %v", got)
	}
	if strings.Contains(mustJSON(t, e.store.Audits()), "jordan@example.com") {
		t.Error("an audit record holds the accepted text")
	}
}

// With AI: the checks at once, the AI's suggestions from the worker; a placeholder must be filled
// before accepting, a proposal with an invented number is removed, and an accepted text lands in
// the CV through a revision.
func TestSuggestionsWithAI(t *testing.T) {
	fake := aitest.NewFake()
	e := newEnvWith(t, fake)
	doc := cvdoc.Sample()
	saved := e.save(0, doc)
	job := doc.Work[0].ID.String()
	fake.On(suggesting.Task, mustJSON(t, map[string]any{"suggestions": []any{
		map[string]any{"item_id": job, "field": "/highlights/2", "kind": "missing_metric", "message_code": "add_metric",
			"proposed": "Mentored four engineers, cutting onboarding time by [X%].", "rationale": "Egy szám megmutatja a hatást."},
		map[string]any{"item_id": job, "field": "/highlights/1", "kind": "missing_metric", "message_code": "add_metric",
			"proposed": "Introduced contract-first APIs across 15 services.", "rationale": "Légy pontos."},
		map[string]any{"item_id": nil, "field": "/summary", "kind": "too_long", "message_code": "shorten",
			"proposed": "Backend engineer: payment and logistics services, simple designs, measurable results.", "rationale": "Rövidebb."},
	}}))

	run := e.analyse()
	if run.Status != api.CvSuggestionRunStatusPending || run.AiStatus != api.CvSuggestionRunAiStatusPending || len(run.Items) != 0 {
		t.Fatalf("run %+v", run)
	}
	if err := e.wiring.Background.Suggestions.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	run = e.latest()
	if run.Status != api.CvSuggestionRunStatusReady || run.AiStatus != api.CvSuggestionRunAiStatusReady || len(run.Items) != 3 ||
		run.Dropped.NewNumbers != 1 {
		t.Fatalf("run %+v", run)
	}
	metric, numbers, summary := run.Items[0], run.Items[1], run.Items[2]
	if metric.Original != doc.Work[0].Highlights[2] || metric.Proposed == nil || numbers.Proposed != nil || summary.ItemId != nil {
		t.Errorf("items %+v", run.Items)
	}
	// The explanations were asked for in the owner's language.
	if calls := fake.CallsFor(suggesting.Task); len(calls) != 1 || !strings.Contains(calls[0].Messages[0].Text, `"explanation_language":"Hungarian"`) {
		t.Errorf("calls %+v", calls)
	}

	apptest.ExpectError(t, e.accept(run.Id, metric.N, *metric.Proposed, saved.Revision), apierrors.CvSuggestionPlaceholder)
	final := strings.Replace(*metric.Proposed, "[X%]", "30%", 1)
	rec := e.accept(run.Id, metric.N, final, saved.Revision)
	if rec.Code != 200 {
		t.Fatalf("accept %d %s", rec.Code, rec.Body.String())
	}
	var after api.CvSaved
	apptest.Decode(t, rec, &after)
	if got := e.getCV().Document.Work[0].Highlights[2]; got != final {
		t.Errorf("highlight %q", got)
	}
	if revs := e.store.Revisions(); len(revs) != 1 || revs[0].Document.Work[0].Highlights[2] != doc.Work[0].Highlights[2] {
		t.Errorf("the CV before was not kept: %+v", revs)
	}

	// The summary changes in the editor: the suggestion about it is outdated.
	cur := e.getCV()
	cur.Document.Basics.Summary = "Rewritten by hand."
	edited := e.save(after.Revision, cur.Document)
	apptest.ExpectError(t, e.accept(run.Id, summary.N, *summary.Proposed, edited.Revision), apierrors.CvSuggestionOutdated)
	if n := counter(t, e.reader, "candidate_cv_saves", "suggestion"); n != 1 {
		t.Errorf("cv saves %d", n)
	}

	// A failing AI leaves the checks and says why.
	fake.Script(suggesting.Task, aitest.Refused())
	e.analyse()
	if err := e.wiring.Background.Suggestions.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	failed := e.latest()
	if failed.AiStatus != api.CvSuggestionRunAiStatusFailed || failed.AiError == nil || *failed.AiError != apierrors.AIRefused.Name ||
		failed.Status != api.CvSuggestionRunStatusReady {
		t.Errorf("failed run %+v", failed)
	}
}

// A check that names no single text field can only be dismissed.
func TestACheckWithoutATextFieldIsNotApplicable(t *testing.T) {
	e := newEnv(t)
	doc := cvdoc.Sample()
	doc.Basics.Location = cvdoc.Location{}
	saved := e.save(0, doc)
	run := e.analyse()
	loc := find(run, api.MissingLocation)
	if loc.N < 0 || loc.Applicable {
		t.Fatalf("items %+v", run.Items)
	}
	apptest.ExpectError(t, e.accept(run.Id, loc.N, "Budapest", saved.Revision), apierrors.CvSuggestionNotApplicable)
}
