package autofill_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/google/uuid"
)

type answerJSON struct {
	ID         string   `json:"id"`
	Question   string   `json:"question"`
	Answer     string   `json:"answer"`
	Language   string   `json:"language"`
	Tags       []string `json:"tags"`
	Origin     string   `json:"origin"`
	WasAIDraft bool     `json:"was_ai_draft"`
	FieldType  string   `json:"field_type"`
	SourceHost string   `json:"source_host"`
	ListingID  string   `json:"listing_id"`
	TimesUsed  int      `json:"times_used"`
}

type answerPage struct {
	Items      []answerJSON `json:"items"`
	NextCursor *string      `json:"next_cursor"`
}

func (e *env) createAnswer(question, text string) answerJSON {
	e.t.Helper()
	rec := e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": question, "answer": text})
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var a answerJSON
	apptest.Decode(e.t, rec, &a)
	e.advance(1)
	return a
}

func (e *env) list(query string) answerPage {
	e.t.Helper()
	rec := e.do("GET", "/api/v1/autofill/answers"+query, nil)
	if rec.Code != 200 {
		e.t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	var p answerPage
	apptest.Decode(e.t, rec, &p)
	return p
}

func TestAnswerLibrary(t *testing.T) {
	e := newEnv(t, nil)
	rec := e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": " How did you hear about us? ", "answer": " A friend. ",
		"language": "en", "tags": []string{"general", "General", " x "}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var a answerJSON
	apptest.Decode(t, rec, &a)
	if a.Question != "How did you hear about us?" || a.Answer != "A friend." || a.Origin != "manual" || strings.Join(a.Tags, ",") != "general,x" ||
		a.Language != "en" {
		t.Errorf("%+v", a)
	}

	// The same question again (other case and punctuation) is a conflict naming the saved answer.
	rec = e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": "how did you hear about us", "answer": "B"})
	body := apptest.ExpectError(t, rec, apierrors.AutofillAnswerExists)
	if body.Details["answer_id"] != a.ID {
		t.Errorf("details %v", body.Details)
	}
	// Sensitive questions are refused (D-17).
	for _, q := range []string{"What is your gender?", "Születési dátum", "Familienstand", "Are you a protected veteran?"} {
		rec = e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": q, "answer": "x"})
		apptest.ExpectError(t, rec, apierrors.AutofillSensitiveQuestion)
	}
	// Blank texts are refused.
	apptest.ExpectError(t, e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": "  ", "answer": "x"}), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": "Q?", "answer": ""}), apierrors.ValidationFailed)

	// Update: new text, a key another answer has is a conflict, a sensitive question is refused.
	b := e.createAnswer("Why do you want to work here?", "Calm teams.")
	rec = e.do("PUT", "/api/v1/autofill/answers/"+b.ID, map[string]any{"question": "Why do you want to work here?", "answer": "Calm, focused teams.",
		"tags": []string{"motivation"}})
	if rec.Code != 200 {
		t.Fatalf("update %d %s", rec.Code, rec.Body.String())
	}
	var updated answerJSON
	apptest.Decode(t, rec, &updated)
	if updated.Answer != "Calm, focused teams." || strings.Join(updated.Tags, ",") != "motivation" {
		t.Errorf("updated %+v", updated)
	}
	rec = e.do("PUT", "/api/v1/autofill/answers/"+b.ID, map[string]any{"question": "How did you hear about us?", "answer": "x"})
	body = apptest.ExpectError(t, rec, apierrors.AutofillAnswerExists)
	if body.Details["answer_id"] != a.ID {
		t.Errorf("details %v", body.Details)
	}
	apptest.ExpectError(t, e.do("PUT", "/api/v1/autofill/answers/"+b.ID, map[string]any{"question": "Your sexual orientation", "answer": "x"}),
		apierrors.AutofillSensitiveQuestion)
	apptest.ExpectError(t, e.do("PUT", "/api/v1/autofill/answers/"+uuid.Must(uuid.NewV7()).String(), map[string]any{"question": "Q?", "answer": "x"}),
		apierrors.AutofillAnswerNotFound)
	// Another owner sees nothing of it.
	apptest.ExpectError(t, e.do("PUT", "/api/v1/autofill/answers/"+b.ID, map[string]any{"question": "Q?", "answer": "x"},
		"X-Test-Owner", uuid.Must(uuid.NewV7()).String()), apierrors.AutofillAnswerNotFound)

	// Retire: gone from the list, twice is fine, an edit is not found; its question is free again.
	if rec = e.do("DELETE", "/api/v1/autofill/answers/"+a.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("retire %d %s", rec.Code, rec.Body.String())
	}
	if rec = e.do("DELETE", "/api/v1/autofill/answers/"+a.ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("retire again %d", rec.Code)
	}
	apptest.ExpectError(t, e.do("DELETE", "/api/v1/autofill/answers/"+uuid.Must(uuid.NewV7()).String(), nil), apierrors.AutofillAnswerNotFound)
	apptest.ExpectError(t, e.do("PUT", "/api/v1/autofill/answers/"+a.ID, map[string]any{"question": "Q?", "answer": "x"}),
		apierrors.AutofillAnswerNotFound)
	if p := e.list(""); len(p.Items) != 1 || p.Items[0].ID != b.ID {
		t.Errorf("list after retire %+v", p.Items)
	}
	retired, _ := e.store.Answer(uuid.MustParse(a.ID))
	if retired.RetiredAt == nil || retired.Answer != "A friend." {
		t.Errorf("retired, not deleted: %+v", retired)
	}
	e.createAnswer("How did you hear about us?", "From the careers page.")

	want := []string{store.ActionAnswerCreate, store.ActionAnswerCreate, store.ActionAnswerUpdate, store.ActionAnswerRetire, store.ActionAnswerCreate}
	if got := e.auditActions(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("audit %v", got)
	}
	for _, entry := range e.store.Audits() {
		if s := jsonOf(t, entry.After); strings.Contains(s, "friend") || strings.Contains(s, "hear") || strings.Contains(s, "Calm") {
			t.Errorf("the audit holds the texts: %s", s)
		}
	}
	if !strings.Contains(jsonOf(t, e.store.Audits()[2].After), `"changed_fields":["answer","tags"]`) {
		t.Errorf("update record %s", jsonOf(t, e.store.Audits()[2].After))
	}
}

func TestTheListPagesAndSearches(t *testing.T) {
	e := newEnv(t, nil)
	var ids []string
	for i := range 5 {
		ids = append(ids, e.createAnswer(fmt.Sprintf("Question number %d about Árvíztűrő", i), fmt.Sprintf("Answer %d", i)).ID)
	}
	e.createAnswer("Something else entirely", "Nothing")
	p := e.list("?limit=2&q=arvizturo")
	if len(p.Items) != 2 || p.Items[0].ID != ids[4] || p.NextCursor == nil {
		t.Fatalf("page 1 %+v", p)
	}
	var seen []string
	for _, it := range p.Items {
		seen = append(seen, it.ID)
	}
	for p.NextCursor != nil {
		p = e.list("?limit=2&q=arvizturo&before=" + *p.NextCursor)
		for _, it := range p.Items {
			seen = append(seen, it.ID)
		}
	}
	if len(seen) != 5 || seen[4] != ids[0] {
		t.Errorf("paged %v", seen)
	}
	if p := e.list("?q=ANSWER+3"); len(p.Items) != 1 || p.Items[0].ID != ids[3] {
		t.Errorf("search the answers %+v", p.Items)
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/answers?before=nonsense", nil), apierrors.ValidationFailed)
	if p := e.list(""); len(p.Items) != 6 {
		t.Errorf("all %d", len(p.Items))
	}
	other := e.do("GET", "/api/v1/autofill/answers", nil, "X-Test-Owner", uuid.Must(uuid.NewV7()).String())
	var op answerPage
	apptest.Decode(t, other, &op)
	if len(op.Items) != 0 {
		t.Error("another owner's library is empty")
	}
}

// "Save answers": new questions are learned, known ones get the new answer, and sensitive ones are
// dropped and never stored (D-17), as are profile questions and empty answers.
func TestLearnAnswers(t *testing.T) {
	e := newEnv(t, nil)
	known := e.createAnswer("How did you hear about us?", "A friend.")
	item := func(q, a, typ string, ai bool) map[string]any {
		return map[string]any{"question": q, "answer": a, "field_type": typ, "was_ai_draft": ai}
	}
	body := map[string]any{"page_url": "https://jobs.example.com/acme/apply/1", "listing_id": e.listing.ID, "language": "en",
		"items": []any{
			item("Why do you want to work at Example Systems?", "I build payment services in Go.", "textarea", true),
			item("How did you hear about us?", "From the careers page.", "select", false),
			item("Years of experience with Kubernetes", "4", "number", false),
			item("Gender", "Female", "select", false),
			item("Are you Hispanic/Latino?", "No", "radio", false),
			item("Date of birth", "1990-01-01", "date", false),
			item("Nemzetiség", "magyar", "text", false),
			item("First name", "Jordan", "text", false),
			item("Email", "jordan.sample@example.com", "email", false),
			item("Anything else?", "   ", "textarea", false),
		}}
	rec := e.do("POST", "/api/v1/autofill/answers/learn", body)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var res map[string]int
	apptest.Decode(t, rec, &res)
	if res["created"] != 2 || res["updated"] != 1 || res["unchanged"] != 0 || res["dropped_sensitive"] != 4 || res["dropped_profile"] != 2 ||
		res["dropped_empty"] != 1 {
		t.Errorf("result %v", res)
	}
	all := e.list("")
	if len(all.Items) != 3 {
		t.Fatalf("library %+v", all.Items)
	}
	for _, a := range all.Items {
		for _, never := range []string{"Gender", "Female", "Hispanic", "birth", "1990", "Nemzetiség", "magyar"} {
			if strings.Contains(a.Question+a.Answer, never) {
				t.Errorf("a sensitive answer was stored: %+v", a)
			}
		}
		switch a.Question {
		case "Why do you want to work at Example Systems?":
			if a.Origin != "learned" || !a.WasAIDraft || a.FieldType != "textarea" || a.SourceHost != "jobs.example.com" ||
				a.ListingID != e.listing.ID.String() || a.Language != "en" {
				t.Errorf("learned %+v", a)
			}
		case "How did you hear about us?":
			if a.ID != known.ID || a.Answer != "From the careers page." || a.Origin != "manual" {
				t.Errorf("updated %+v", a)
			}
		}
	}
	// Saving the same again changes nothing.
	rec = e.do("POST", "/api/v1/autofill/answers/learn", body)
	apptest.Decode(t, rec, &res)
	if res["unchanged"] != 3 || res["created"] != 0 || res["updated"] != 0 {
		t.Errorf("again %v", res)
	}
	audits := e.store.Audits()
	last := jsonOf(t, audits[len(audits)-1].After)
	if audits[len(audits)-1].Action != store.ActionAnswersLearn || !strings.Contains(last, `"dropped_sensitive":4`) ||
		strings.Contains(last, "Female") || strings.Contains(last, "payment") {
		t.Errorf("audit %s", last)
	}
	if e.metricSum("autofill_answers_learned", "outcome", "dropped_sensitive") != 8 || e.metricSum("autofill_answers_learned", "outcome", "created") != 2 {
		t.Error("metrics")
	}
	body["listing_id"] = uuid.Must(uuid.NewV7())
	apptest.ExpectError(t, e.do("POST", "/api/v1/autofill/answers/learn", body), apierrors.ListingNotFound)
}

// The CV file for an upload field: the tailoring's PDF through contracts.Tailoring, else the
// saved main CV printed here; nothing to attach is AUTOFILL_FILE_NOT_FOUND.
func TestFillFiles(t *testing.T) {
	e := newEnv(t, nil)
	rec := e.do("GET", "/api/v1/autofill/files/main_cv", nil)
	if rec.Code != 200 || rec.Body.String() != "%PDF-1.7 main" || rec.Header().Get("Content-Type") != "application/pdf" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "Jordan Sample - CV.pdf") {
		t.Fatalf("main %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/files/tailored_cv?listing_id="+e.listing.ID.String(), nil), apierrors.AutofillFileNotFound)
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/files/tailored_cv", nil), apierrors.ValidationFailed)
	tailored := e.tailor()
	for _, q := range []string{"listing_id=" + e.listing.ID.String(), "tailoring_id=" + tailored.ID.String()} {
		rec = e.do("GET", "/api/v1/autofill/files/tailored_cv?"+q, nil)
		if rec.Code != 200 || rec.Body.String() != "%PDF-1.7 tailored" ||
			!strings.Contains(rec.Header().Get("Content-Disposition"), "Example Systems Kft") {
			t.Errorf("%s: %d %q", q, rec.Code, rec.Body.String())
		}
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/files/tailored_cv?tailoring_id="+uuid.Must(uuid.NewV7()).String(), nil),
		apierrors.AutofillFileNotFound)
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/files/tailored_cv?listing_id="+e.listing.ID.String(), nil,
		"X-Test-Owner", uuid.Must(uuid.NewV7()).String()), apierrors.AutofillFileNotFound)
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/files/photo", nil), apierrors.ValidationFailed)
	e.candidate.cv = nil
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/files/main_cv", nil), apierrors.AutofillFileNotFound)
}
