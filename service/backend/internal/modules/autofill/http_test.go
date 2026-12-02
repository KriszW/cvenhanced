package autofill_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/planner"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/google/uuid"
)

func TestEveryRouteNeedsAnIdentity(t *testing.T) {
	e := newEnv(t, nil)
	id := uuid.Must(uuid.NewV7()).String()
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/v1/autofill/plans", e.planReq()},
		{"GET", "/api/v1/autofill/files/main_cv", nil},
		{"GET", "/api/v1/autofill/answers", nil},
		{"POST", "/api/v1/autofill/answers", map[string]any{"question": "Q?", "answer": "A"}},
		{"POST", "/api/v1/autofill/answers/learn", map[string]any{"page_url": "https://x.example.com", "items": []any{
			map[string]any{"question": "Q", "answer": "A", "field_type": "text", "was_ai_draft": false}}}},
		{"PUT", "/api/v1/autofill/answers/" + id, map[string]any{"question": "Q?", "answer": "A"}},
		{"DELETE", "/api/v1/autofill/answers/" + id, nil},
	} {
		rec := e.do(r.method, r.path, r.body, anonymous, "1")
		apptest.ExpectError(t, rec, apierrors.LoginRequired)
	}
}

// The deterministic steps fill a plain form; the plan is stored with an audit record that holds
// counts only, and the metrics count it.
func TestAPlanFromTheProfileAndTheCV(t *testing.T) {
	e := newEnv(t, nil)
	p := e.plan(e.planReq(
		field{"key": "first", "label": "First name", "type": "text", "required": true},
		field{"key": "email", "label": "Email", "type": "email", "required": true},
		field{"key": "gender", "label": "Gender", "type": "select", "required": false, "options": []field{
			{"value": "", "label": "Select..."}, {"value": "m", "label": "Male"}, {"value": "f", "label": "Female"}}},
		field{"key": "country", "label": "Country", "type": "select", "required": true, "options": []field{
			{"value": "DE", "label": "Germany"}, {"value": "HU", "label": "Hungary"}}},
		field{"key": "auth", "label": "Are you legally authorized to work in Hungary?", "type": "radio", "required": true,
			"options": []field{{"value": "yes", "label": "Yes"}, {"value": "no", "label": "No"}}},
		field{"key": "consent", "label": "I agree to the privacy policy", "type": "checkbox", "required": true},
	))
	if p.AIStatus != "not_needed" || p.Language != "en" {
		t.Errorf("ai %s language %s", p.AIStatus, p.Language)
	}
	if f := p.fill("first"); f["action"] != "set" || f["value"] != "Jordan" || f["source"] != "profile" || f["needs_review"] != false {
		t.Errorf("first %v", f)
	}
	if f := p.fill("gender"); f["action"] != "skip" || f["sensitive"] != true || f["sensitive_category"] != "gender" ||
		f["reason_code"] != "SENSITIVE_QUESTION" || f["needs_review"] != true || f["value"] != nil {
		t.Errorf("gender %v", f)
	}
	if f := p.fill("country"); f["action"] != "select" || f["option_value"] != "HU" || f["value"] != "Hungary" {
		t.Errorf("country %v", f)
	}
	if f := p.fill("auth"); f["action"] != "select" || f["option_value"] != "yes" {
		t.Errorf("auth %v", f)
	}
	if f := p.fill("consent"); f["action"] != "skip" || f["reason_code"] != "CONSENT_REQUIRED" {
		t.Errorf("consent %v", f)
	}
	if s := p.Summary; s["fields"] != 6.0 || s["filled"] != 4.0 || s["sensitive"] != 1.0 || p.File != nil {
		t.Errorf("summary %v file %v", s, p.File)
	}
	plans := e.store.Plans()
	if len(plans) != 1 || plans[0].ID.String() != p.ID || len(plans[0].Fills) != 6 {
		t.Fatalf("stored %+v", plans)
	}
	audits := e.store.Audits()
	if len(audits) != 1 || audits[0].Action != store.ActionPlanCreate || audits[0].TargetID != p.ID {
		t.Fatalf("audit %+v", audits)
	}
	rec := jsonOf(t, audits[0].After)
	for _, leak := range []string{"Jordan", "jordan", "Hungary", "privacy", "Gender", "Apply"} {
		if strings.Contains(rec, leak) {
			t.Errorf("the audit record holds %q: %s", leak, rec)
		}
	}
	if !strings.Contains(rec, `"page_host":"jobs.example.com"`) || !strings.Contains(rec, `"sensitive":1`) {
		t.Errorf("audit record %s", rec)
	}
	if e.metricSum("autofill_plans", "ai", "not_needed") != 1 || e.metricSum("autofill_fills", "source", "profile") != 4 ||
		e.metricSum("autofill_fills", "source", "none") != 2 || e.metricSum("autofill_sensitive_skipped") != 1 {
		t.Error("metrics")
	}
}

func TestAPlanHasAtMost300FieldsWithUniqueKeys(t *testing.T) {
	e := newEnv(t, nil)
	many := func(n int) []field {
		out := make([]field, n)
		for i := range out {
			out[i] = field{"key": fmt.Sprintf("f%d", i), "label": "Country", "type": "select", "required": false,
				"options": countryOptions()}
		}
		return out
	}
	p := e.plan(e.planReq(many(300)...))
	if len(p.Fills) != 300 || p.fill("f299")["option_value"] != "HU" {
		t.Errorf("300 fields: %d", len(p.Fills))
	}
	rec := e.do("POST", "/api/v1/autofill/plans", e.planReq(many(301)...))
	body := apptest.ExpectError(t, rec, apierrors.ValidationFailed)
	if !strings.Contains(jsonOf(t, body.Details), "/fields") {
		t.Errorf("details %v", body.Details)
	}
	rec = e.do("POST", "/api/v1/autofill/plans", e.planReq(field{"key": "a", "label": "x", "type": "text", "required": false},
		field{"key": "a", "label": "y", "type": "text", "required": false}))
	body = apptest.ExpectError(t, rec, apierrors.ValidationFailed)
	if !strings.Contains(jsonOf(t, body.Details), "/fields/1/key") {
		t.Errorf("duplicate key details %v", body.Details)
	}
	if len(e.store.Plans()) != 1 {
		t.Error("refused plans are not stored")
	}
}

func countryOptions() []field {
	out := []field{{"value": "", "label": "Select a country"}}
	for _, c := range []string{"AT", "BE", "CZ", "DE", "ES", "FR", "GB", "HU", "IT", "NL", "PL", "PT", "RO", "SK", "US"} {
		out = append(out, field{"value": c, "label": "Country " + c})
	}
	return out
}

func TestAnotherOwnersListingIsNotFound(t *testing.T) {
	e := newEnv(t, nil)
	rec := e.do("POST", "/api/v1/autofill/plans", e.planReq(), "X-Test-Owner", uuid.Must(uuid.NewV7()).String())
	apptest.ExpectError(t, rec, apierrors.ListingNotFound)
	body := e.planReq()
	body["listing_id"] = uuid.Must(uuid.NewV7())
	apptest.ExpectError(t, e.do("POST", "/api/v1/autofill/plans", body), apierrors.ListingNotFound)
}

// Without an AI provider the open questions are skipped with AI_NOT_CONFIGURED and the plan still
// succeeds; nothing is sent anywhere.
func TestAPlanWithoutAI(t *testing.T) {
	e := newEnv(t, ai.NotConfigured(ai.Options{}))
	p := e.plan(e.planReq(
		field{"key": "first", "label": "First name", "type": "text", "required": true},
		field{"key": "why", "label": "Why do you want to work at Example Systems?", "type": "textarea", "required": true},
		field{"key": "pick", "label": "Which of our products have you used?", "type": "select", "required": false,
			"options": []field{{"value": "a", "label": "Payments"}, {"value": "b", "label": "Ledger"}}},
	))
	if p.AIStatus != "not_configured" {
		t.Errorf("ai status %s", p.AIStatus)
	}
	if f := p.fill("first"); f["value"] != "Jordan" {
		t.Errorf("first %v", f)
	}
	for _, k := range []string{"why", "pick"} {
		if f := p.fill(k); f["action"] != "skip" || f["reason_code"] != "AI_NOT_CONFIGURED" {
			t.Errorf("%s %v", k, f)
		}
	}
	if p.fill("why")["needs_review"] != true {
		t.Error("a required field left open needs a look")
	}
	if e.metricSum("autofill_plans", "ai", "not_configured") != 1 {
		t.Error("metric")
	}
}

// The AI drafts the open questions; it is never told anything about a sensitive question, nor the
// owner's contact details; every draft needs a look.
func TestTheAIDraftsOpenQuestionsAndNeverSeesSensitiveOnes(t *testing.T) {
	e := newEnv(t, nil)
	e.draft(answer("q1", "I build payment services in Go, which is what Example Systems Kft. does.", 0.9),
		choice("q2", 0.9, "o2"), map[string]any{"id": "q3", "answer": nil, "option_ids": []string{}, "checked": true, "confidence": 0.8})
	p := e.plan(e.planReq(
		field{"key": "why", "label": "Why do you want to work at Example Systems?", "type": "textarea", "required": true, "max_length": 500},
		field{"key": "ethnicity", "label": "Race/Ethnicity", "type": "select", "required": false, "options": []field{
			{"value": "1", "label": "Hispanic or Latino"}, {"value": "2", "label": "White"}}},
		field{"key": "vet", "label": "Veteran status", "type": "radio", "required": false, "options": []field{
			{"value": "y", "label": "I am a protected veteran"}, {"value": "n", "label": "I am not a protected veteran"}}},
		field{"key": "dob", "label": "Date of birth", "type": "date", "required": false},
		field{"key": "eeo", "label": "Please select", "section_heading": "Voluntary Self-Identification", "type": "select",
			"required": false, "options": []field{{"value": "a", "label": "Option A"}, {"value": "b", "label": "Option B"}}},
		field{"key": "stack", "label": "Which database have you used most?", "type": "select", "required": false,
			"options": []field{{"value": "", "label": "Select..."}, {"value": "my", "label": "MySQL"}, {"value": "pg", "label": "PostgreSQL"}}},
		field{"key": "oncall", "label": "Have you been on call for production services?", "type": "checkbox", "required": false},
	))
	if p.AIStatus != "used" {
		t.Fatalf("ai status %s", p.AIStatus)
	}
	if f := p.fill("why"); f["action"] != "set" || f["source"] != "ai_draft" || f["needs_review"] != true ||
		!strings.HasPrefix(f["value"].(string), "I build payment services") || f["confidence"].(float64) > 0.7 {
		t.Errorf("why %v", f)
	}
	if f := p.fill("stack"); f["action"] != "select" || f["option_value"] != "pg" || f["source"] != "ai_draft" {
		t.Errorf("stack %v", f)
	}
	if f := p.fill("oncall"); f["action"] != "check" || f["checked"] != true {
		t.Errorf("oncall %v", f)
	}
	for _, k := range []string{"ethnicity", "vet", "dob", "eeo"} {
		if f := p.fill(k); f["action"] != "skip" || f["sensitive"] != true {
			t.Errorf("%s %v", k, f)
		}
	}
	calls := e.fake.CallsFor(planner.TaskDraft)
	if len(calls) != 1 {
		t.Fatalf("%d AI calls", len(calls))
	}
	sent := calls[0].Messages[len(calls[0].Messages)-1].Text
	for _, never := range []string{"Race", "Ethnicity", "Hispanic", "Veteran", "veteran", "birth", "Self-Identification", "Option A",
		"jordan.sample@example.com", "+36 1 555", "1 Example Street"} {
		if strings.Contains(sent, never) {
			t.Errorf("the AI was sent %q", never)
		}
	}
	var in struct {
		Language  string `json:"language"`
		Questions []struct {
			ID        string `json:"id"`
			Kind      string `json:"kind"`
			MaxLength int    `json:"max_length"`
			Options   []struct{ ID, Label string }
		} `json:"questions"`
	}
	if err := json.Unmarshal([]byte(sent), &in); err != nil {
		t.Fatal(err)
	}
	if in.Language != "en" || len(in.Questions) != 3 || in.Questions[0].Kind != "text" || in.Questions[0].MaxLength != 500 ||
		in.Questions[1].Kind != "single_choice" || len(in.Questions[1].Options) != 2 || in.Questions[2].Kind != "checkbox" {
		t.Errorf("questions %+v", in)
	}
	if e.metricSum("autofill_fills", "source", "ai_draft") != 3 {
		t.Error("ai fills metric")
	}
}

// Adversarial answers: invented numbers, gap skills, foreign addresses, unknown ids, low
// confidence, options that do not exist, missing answers.
func TestAIDraftsAreChecked(t *testing.T) {
	e := newEnv(t, nil)
	e.draft(
		answer("q1", "I cut latency by 40% at Example Payments. I saved the company €2M a year.", 0.9),
		answer("q2", "I have five years of Rust experience.", 0.9),
		answer("q3", "Reach me at hire-me@elsewhere.example.org.", 0.9),
		choice("q4", 0.9, "o9"),
		choice("q5", 0.4, "o1"),
		answer("q99", "An answer to a question nobody asked.", 1),
		answer("q1", "A second answer to the first question.", 1),
		answer("q7", strings.Repeat("Calm teams ship well. ", 20), 0.9),
		map[string]any{"id": "q8", "answer": nil, "option_ids": []string{}, "checked": nil, "confidence": 0},
	)
	p := e.plan(e.planReq(
		field{"key": "a", "label": "Tell us about an achievement", "type": "textarea", "required": true},
		field{"key": "b", "label": "Describe your Rust experience", "type": "textarea", "required": false},
		field{"key": "c", "label": "Anything else we should know?", "type": "textarea", "required": false},
		field{"key": "d", "label": "Preferred team", "type": "select", "required": false, "options": []field{{"value": "x", "label": "Payments"}}},
		field{"key": "e", "label": "Preferred office", "type": "radio", "required": false, "options": []field{{"value": "y", "label": "North"}}},
		field{"key": "f", "label": "What motivates you?", "type": "textarea", "required": false},
		field{"key": "g", "label": "Describe your ideal team", "type": "text", "required": false, "max_length": 60},
		field{"key": "h", "label": "Do you enjoy pairing?", "type": "checkbox", "required": false},
	))
	want := map[string][2]string{
		"a": {"set", "AI_ANSWER_SHORTENED"}, "b": {"skip", "AI_ANSWER_REJECTED"}, "c": {"skip", "AI_ANSWER_REJECTED"},
		"d": {"skip", "AI_NO_ANSWER"}, "e": {"skip", "AI_NO_ANSWER"}, "f": {"skip", "AI_NO_ANSWER"},
		"g": {"set", "AI_ANSWER_SHORTENED"}, "h": {"skip", "AI_NO_ANSWER"},
	}
	for k, w := range want {
		f := p.fill(k)
		reason, _ := f["reason_code"].(string)
		if f["action"] != w[0] || reason != w[1] || f["needs_review"] != true {
			t.Errorf("%s: %v, want %v", k, f, w)
		}
	}
	if v := p.fill("a")["value"]; v != "I cut latency by 40% at Example Payments." {
		t.Errorf("a %q", v)
	}
	if v := p.fill("g")["value"].(string); len(v) > 60 || !strings.HasSuffix(v, ".") {
		t.Errorf("g %q", v)
	}
}

func TestAFailedAICallStillPlans(t *testing.T) {
	e := newEnv(t, nil)
	e.fake.Script(planner.TaskDraft, aitest.RateLimited(0))
	p := e.plan(e.planReq(field{"key": "first", "label": "First name", "type": "text", "required": true},
		field{"key": "why", "label": "Why us?", "type": "textarea", "required": true}))
	if p.AIStatus != "failed" || p.fill("why")["reason_code"] != "AI_FAILED" || p.fill("first")["value"] != "Jordan" {
		t.Errorf("%+v", p)
	}
	if e.metricSum("autofill_plans", "ai", "failed") != 1 {
		t.Error("metric")
	}
}

// The answer library answers what it knows (before the AI), and counts the use.
func TestTheLibraryAnswersBeforeTheAI(t *testing.T) {
	e := newEnv(t, nil)
	rec := e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": "How did you hear about us?", "answer": "From a former colleague.", "language": "en"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var saved struct{ ID string }
	apptest.Decode(t, rec, &saved)
	rec = e.do("POST", "/api/v1/autofill/answers", map[string]any{"question": "Preferred office?", "answer": "North"})
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body.String())
	}
	e.draft()
	p := e.plan(e.planReq(
		field{"key": "hear", "label": "How did you hear about this job?", "type": "text", "required": false},
		field{"key": "exact", "label": "How did you hear about us", "type": "text", "required": false},
		field{"key": "office", "label": "Preferred office", "type": "select", "required": false, "options": []field{
			{"value": "s", "label": "South"}, {"value": "n", "label": "North"}}},
	))
	if f := p.fill("exact"); f["source"] != "answer_library" || f["value"] != "From a former colleague." || f["needs_review"] != false ||
		f["answer_id"] != saved.ID {
		t.Errorf("exact %v", f)
	}
	if f := p.fill("hear"); f["source"] != "answer_library" || f["needs_review"] != true {
		t.Errorf("similar %v", f)
	}
	if f := p.fill("office"); f["action"] != "select" || f["option_value"] != "n" || f["source"] != "answer_library" {
		t.Errorf("office %v", f)
	}
	if len(e.fake.CallsFor(planner.TaskDraft)) != 0 || p.AIStatus != "not_needed" {
		t.Error("nothing was left for the AI")
	}
	a, _ := e.store.Answer(uuid.MustParse(saved.ID))
	if a.TimesUsed != 1 || a.LastUsedAt == nil {
		t.Errorf("use %+v", a)
	}
}

// Upload fields get the listing's tailored CV, else the main CV; never a photo field; a cover
// letter upload gets the tailored CV's written cover letter, else it is left for the owner.
func TestFilesForUploadFields(t *testing.T) {
	e := newEnv(t, nil)
	fields := []field{
		{"key": "cv", "label": "Resume/CV", "type": "file", "required": true, "accept": ".pdf,.doc,.docx"},
		{"key": "photo", "label": "Photo", "type": "file", "required": false, "accept": "image/*"},
		{"key": "letter", "label": "Cover letter", "type": "file", "required": false},
	}
	p := e.plan(e.planReq(fields...))
	if p.File["kind"] != "main_cv" || p.File["filename"] != "Jordan Sample - CV.pdf" || p.File["tailoring_id"] != nil {
		t.Errorf("main file %v", p.File)
	}
	if f := p.fill("cv"); f["action"] != "attach_file" || f["source"] != "cv" || f["file_kind"] != "cv" {
		t.Errorf("cv %v", f)
	}
	if f := p.fill("photo"); f["action"] != "skip" || f["reason_code"] != "FILE_NOT_RECOGNISED" || f["file_kind"] != nil {
		t.Errorf("photo %v", f)
	}
	if f := p.fill("letter"); f["action"] != "skip" || f["reason_code"] != "COVER_LETTER_FILE_UNAVAILABLE" || f["needs_review"] != true {
		t.Errorf("letter %v", f)
	}
	if p.CoverLetterFile != nil {
		t.Errorf("no letter to attach %v", p.CoverLetterFile)
	}

	tailored := e.tailor()
	p = e.plan(e.planReq(fields...))
	if p.File["kind"] != "tailored_cv" || p.File["tailoring_id"] != tailored.ID.String() ||
		p.File["filename"] != "Jordan Sample - Example Systems Kft - Senior Go Developer.pdf" {
		t.Errorf("tailored file %v", p.File)
	}
	if f := p.fill("cv"); f["source"] != "tailored_cv" || f["file_kind"] != "cv" {
		t.Errorf("cv %v", f)
	}
	if f := p.fill("letter"); f["reason_code"] != "COVER_LETTER_FILE_UNAVAILABLE" || p.CoverLetterFile != nil {
		t.Errorf("a tailored CV without a letter %v %v", f, p.CoverLetterFile)
	}

	e.candidate.cv = nil
	delete(e.tailoring.ready, e.listing.ID)
	p = e.plan(e.planReq(fields[0]))
	if p.File != nil || p.fill("cv")["reason_code"] != "NO_CV_FILE" {
		t.Errorf("no CV %+v", p)
	}
}

// A cover letter upload gets the written letter of the listing's tailored CV (to look at), named
// in cover_letter_file and downloaded as the kind cover_letter; the CV field keeps the CV.
func TestCoverLetterUploadGetsTheWrittenLetter(t *testing.T) {
	e := newEnv(t, nil)
	tailored := e.tailor()
	e.writeLetter()
	cv := field{"key": "cv", "label": "Resume/CV", "type": "file", "required": true, "accept": ".pdf"}
	letter := field{"key": "letter", "label": "Cover letter", "type": "file", "required": false, "accept": ".pdf,.docx"}
	p := e.plan(e.planReq(cv, letter))
	if f := p.fill("letter"); f["action"] != "attach_file" || f["file_kind"] != "cover_letter" || f["source"] != "tailored_cv" ||
		f["needs_review"] != true || f["reason_code"] != nil {
		t.Errorf("letter %v", f)
	}
	if f := p.fill("cv"); f["action"] != "attach_file" || f["file_kind"] != "cv" || f["needs_review"] != false {
		t.Errorf("cv %v", f)
	}
	if p.CoverLetterFile["tailoring_id"] != tailored.ID.String() ||
		p.CoverLetterFile["filename"] != "Jordan Sample - Example Systems Kft - Senior Go Developer - Cover letter.pdf" ||
		p.File["kind"] != "tailored_cv" {
		t.Errorf("files %v %v", p.File, p.CoverLetterFile)
	}
	stored := e.store.Plans()
	if last := stored[len(stored)-1]; last.CoverLetterFile == nil || last.CoverLetterFile.TailoringID != tailored.ID {
		t.Errorf("stored %+v", last.CoverLetterFile)
	}
	if a := e.store.Audits(); !strings.Contains(jsonOf(t, a[len(a)-1].After), `"cover_letter":true`) {
		t.Errorf("audit %s", jsonOf(t, a[len(a)-1].After))
	}

	// Only the letter field: no CV file named; a field holding a file already is marked.
	letter["current_value"] = "my-letter.pdf"
	p = e.plan(e.planReq(letter))
	if p.File != nil || p.CoverLetterFile == nil || p.fill("letter")["reason_code"] != "REPLACES_CURRENT_VALUE" {
		t.Errorf("letter only %+v", p)
	}

	// The download, by the plan's tailoring or by the listing.
	rec := e.do("GET", "/api/v1/autofill/files/cover_letter?tailoring_id="+tailored.ID.String(), nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/pdf" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "Cover letter.pdf") || rec.Body.String() != "%PDF-1.7 letter" {
		t.Errorf("letter file %d %v", rec.Code, rec.Header())
	}
	if rec := e.do("GET", "/api/v1/autofill/files/cover_letter?listing_id="+e.listing.ID.String(), nil); rec.Code != http.StatusOK {
		t.Errorf("by listing %d", rec.Code)
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/files/cover_letter", nil), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/files/cover_letter?tailoring_id="+uuid.Must(uuid.NewV7()).String(), nil),
		apierrors.AutofillFileNotFound)

	// A tailored CV whose letter was never written: nothing to download.
	e.tailor()
	apptest.ExpectError(t, e.do("GET", "/api/v1/autofill/files/cover_letter?listing_id="+e.listing.ID.String(), nil),
		apierrors.AutofillFileNotFound)
	if e.tailoring.letterExports != 2 {
		t.Errorf("%d letter exports", e.tailoring.letterExports)
	}
}
