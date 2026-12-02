package tailoring_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/worker"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

const (
	statusPending api.TailoringStatus = "pending"
	statusRunning api.TailoringStatus = "running"
	statusReady   api.TailoringStatus = "ready"
	statusFailed  api.TailoringStatus = "failed"
)

// Every operation needs an identity.
func TestEveryRouteNeedsAnIdentity(t *testing.T) {
	e := newEnv(t, nil)
	id := uuid.Must(uuid.NewV7()).String()
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/v1/tailorings"}, {"POST", "/api/v1/tailorings"}, {"GET", "/api/v1/tailorings/match-preview?listing_id=" + id},
		{"GET", "/api/v1/tailorings/" + id}, {"PUT", "/api/v1/tailorings/" + id + "/document"}, {"POST", "/api/v1/tailorings/" + id + "/retry"},
		{"GET", "/api/v1/tailorings/" + id + "/preview"}, {"GET", "/api/v1/tailorings/" + id + "/export?format=pdf"},
		{"POST", "/api/v1/tailorings/" + id + "/cover-letter"}, {"PUT", "/api/v1/tailorings/" + id + "/cover-letter"},
		{"GET", "/api/v1/tailorings/" + id + "/cover-letter/export?format=docx"},
	} {
		var body any
		switch {
		case r.method == "POST" && r.path == "/api/v1/tailorings":
			body = map[string]any{"listing_id": id}
		case strings.HasSuffix(r.path, "/document"):
			body = map[string]any{"revision": 1, "document": cvdoc.Sample()}
		case r.method == "PUT":
			body = map[string]any{"revision": 1, "content": map[string]any{"greeting": "", "paragraphs": []string{"x"}, "closing": "", "signature": ""}}
		case r.method == "POST" && strings.HasSuffix(r.path, "/cover-letter"):
			body = map[string]any{}
		}
		rec := e.do(r.method, r.path, body, anonymous, "1")
		apptest.ExpectError(t, rec, apierrors.LoginRequired)
	}
	if len(e.store.Audits()) != 0 {
		t.Error("nothing is written for an anonymous request")
	}
}

// POST answers 202 at once; the job makes it ready; GET polls it.
func TestTailoringRunsInTheBackground(t *testing.T) {
	e := newEnv(t, nil)
	e.answer(func(a *aitask.TailorOutput) {
		a.Summary = new(string)
		*a.Summary = "Backend engineer with nine years of Go and PostgreSQL in payments."
		a.Work = a.Work[:2]
		a.Match.Score = 77
		a.Match.RequirementCoverage = []aitask.CoverageOut{{Requirement: "PostgreSQL", Covered: true, EvidenceItemIDs: []string{"0193b3a4-6f3e-7c2a-9d1e-5b8f0c000008"}}}
	})
	created := e.create(map[string]any{"template_id": "compact", "target_pages": 2})
	if created.Status != statusPending || created.Id == uuid.Nil || created.Document != nil || created.Language != "en" ||
		created.TemplateId != cvdoc.TemplateCompact || created.TargetPages == nil || *created.TargetPages != 2 ||
		created.ListingTitle != "Senior Go Developer" || created.Revision != 0 {
		t.Fatalf("created %+v", created)
	}
	if got := e.get(created.Id); got.Status != statusPending {
		t.Fatalf("before the job: %s", got.Status)
	}
	e.run()
	got := e.get(created.Id)
	if got.Status != statusReady || got.Document == nil || got.SourceDocument == nil || got.Revision != 1 || *got.SourceCvRevision != 7 {
		t.Fatalf("after the job: %+v", got)
	}
	if got.Document.Basics.Summary != "Backend engineer with nine years of Go and PostgreSQL in payments." || len(got.Document.Work) != 2 ||
		got.Document.Layout.TemplateID != cvdoc.TemplateCompact {
		t.Error("document")
	}
	if got.Match == nil || got.Match.Score != 77 || !slices.Equal(got.Match.MissingKeywords, []string{"Rust", "GraphQL"}) || len(got.Match.RequirementCoverage) != 1 {
		t.Errorf("match %+v", got.Match)
	}
	if got.HonestyReport == nil || !got.HonestyReport.Checked || len(got.HonestyReport.RejectedChanges) != 0 || got.CoverLetter != nil {
		t.Errorf("honesty %+v", got.HonestyReport)
	}
	kinds := map[api.TailoringChangeKind]bool{}
	for _, c := range got.ChangeLog {
		kinds[c.Kind] = true
	}
	if !kinds["summary"] || !kinds["hidden"] {
		t.Errorf("change log %+v", got.ChangeLog)
	}
	if actions := e.auditActions(); !slices.Equal(actions, []string{"tailoring.tailoring.create", "tailoring.tailoring.complete"}) {
		t.Errorf("audit %v", actions)
	}
	if e.metricSum("tailoring_runs", "outcome", "ready") != 1 {
		t.Error("run not counted")
	}
	if page := e.list(""); len(page.Items) != 1 || page.Items[0].TargetPages == nil || *page.Items[0].TargetPages != 2 {
		t.Errorf("summary target_pages %+v", page.Items)
	}
	// The job is idle afterwards: a second run calls nothing.
	before := len(e.fake.CallsFor(aitask.TaskTailor))
	e.run()
	if len(e.fake.CallsFor(aitask.TaskTailor)) != before {
		t.Error("a ready tailoring ran again")
	}
}

func TestTheLanguageDefaultsToTheListings(t *testing.T) {
	e := newEnv(t, nil)
	l := e.listing
	l.ID, l.Language = uuid.Must(uuid.NewV7()), "de"
	e.jobs.listings[l.ID] = l
	if got := e.create(map[string]any{"listing_id": l.ID}); got.Language != "de" || got.TemplateId != cvdoc.TemplateATSClassic {
		t.Errorf("default %s %s", got.Language, got.TemplateId)
	}
	if got := e.create(map[string]any{"listing_id": l.ID, "language": "hu"}); got.Language != "hu" {
		t.Errorf("chosen %s", got.Language)
	}
	l.ID, l.Language = uuid.Must(uuid.NewV7()), ""
	e.jobs.listings[l.ID] = l
	if got := e.create(map[string]any{"listing_id": l.ID}); got.Language != "en" {
		t.Errorf("without a listing language: the CV's, got %s", got.Language)
	}
}

func TestWithoutAIThePreviewStillWorks(t *testing.T) {
	e := newEnv(t, ai.NotConfigured(ai.Options{}))
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings", map[string]any{"listing_id": e.listing.ID}), apierrors.AINotConfigured)
	if page := e.list(""); len(page.Items) != 0 || len(e.store.Audits()) != 0 {
		t.Error("nothing is stored without AI")
	}
	rec := e.do("GET", "/api/v1/tailorings/match-preview?listing_id="+e.listing.ID.String(), nil)
	if rec.Code != 200 {
		t.Fatalf("preview %d %s", rec.Code, rec.Body.String())
	}
	var m api.MatchPreview
	apptest.Decode(t, rec, &m)
	if !slices.Equal(m.Keywords, []string{"Go", "PostgreSQL", "Rust", "GraphQL"}) || !slices.Equal(m.MatchedKeywords, []string{"Go", "PostgreSQL"}) ||
		!slices.Equal(m.MissingKeywords, []string{"Rust", "GraphQL"}) || m.Score != 50 || m.ListingId != e.listing.ID {
		t.Errorf("preview %+v", m)
	}
}

func TestTheMainCVAndTheListingMustExist(t *testing.T) {
	e := newEnv(t, nil)
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings", map[string]any{"listing_id": uuid.Must(uuid.NewV7())}), apierrors.ListingNotFound)
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings/match-preview?listing_id="+uuid.Must(uuid.NewV7()).String(), nil), apierrors.ListingNotFound)
	e.candidate.cv = nil
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings", map[string]any{"listing_id": e.listing.ID}), apierrors.TailoringMainCvMissing)
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings/match-preview?listing_id="+e.listing.ID.String(), nil), apierrors.TailoringMainCvMissing)
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings", map[string]any{"listing_id": "not-a-uuid"}), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings", map[string]any{"listing_id": e.listing.ID, "template_id": "fancy"}), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings", map[string]any{"listing_id": e.listing.ID, "target_pages": 0}), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings", map[string]any{"listing_id": e.listing.ID, "target_pages": 5}), apierrors.ValidationFailed)
}

func TestAnotherOwnersTailoringIsNotFound(t *testing.T) {
	e := newEnv(t, nil)
	r := e.ready()
	other := uuid.Must(uuid.NewV7()).String()
	for _, path := range []string{"/api/v1/tailorings/" + r.Id.String(), "/api/v1/tailorings/" + r.Id.String() + "/preview",
		"/api/v1/tailorings/" + r.Id.String() + "/export?format=pdf"} {
		apptest.ExpectError(t, e.do("GET", path, nil, "X-Test-Owner", other), apierrors.TailoringNotFound)
	}
	rec := e.do("GET", "/api/v1/tailorings", nil, "X-Test-Owner", other)
	var page api.TailoringPage
	apptest.Decode(t, rec, &page)
	if len(page.Items) != 0 {
		t.Error("another owner sees the list")
	}
}

// The AI's lies are reverted before anything is stored, and reported.
func TestTheHonestyCheckRunsBeforeStoring(t *testing.T) {
	e := newEnv(t, nil)
	e.answer(func(a *aitask.TailorOutput) {
		a.Work[0].Company = "Example Payments Group"
		a.Work[1].Highlights[0] = "Built the route planning service behind 30,000 deliveries a day."
		a.Skills[0].Keywords = append(a.Skills[0].Keywords, "Rust")
		a.Work = append(a.Work, aitask.Echo(cvdoc.Sample()).Work[0])
		a.Work[len(a.Work)-1].ID = uuid.Must(uuid.NewV7()).String()
	})
	created := e.create(nil)
	e.run()
	got := e.get(created.Id)
	rules := map[api.HonestyRule]int{}
	for _, f := range got.HonestyReport.RejectedChanges {
		rules[f.Rule]++
	}
	if rules["fixed_field"] != 1 || rules["new_number"] != 1 || rules["skill_not_in_cv"] != 1 || rules["unknown_item"] != 1 {
		t.Fatalf("rejected %+v", got.HonestyReport.RejectedChanges)
	}
	doc := got.Document
	if doc.Work[0].Company != "Example Payments Ltd." || !strings.Contains(doc.Work[1].Highlights[0], "3,000") ||
		slices.Contains(doc.Skills[0].Keywords, "Rust") || len(doc.Work) != 3 {
		t.Error("a lie survived")
	}
	if n := e.metricSum("tailoring_honesty_reverted_changes", "kind", "cv"); n != 4 {
		t.Errorf("reverted counted %d", n)
	}
	rec := e.do("GET", "/api/v1/tailorings", nil)
	var page api.TailoringPage
	apptest.Decode(t, rec, &page)
	if page.Items[0].RevertedChanges != 4 || *page.Items[0].Score != 70 {
		t.Errorf("summary %+v", page.Items[0])
	}
}

// A transient AI failure is retried once, later; a second one fails the tailoring.
func TestTransientFailuresAreRetriedOnce(t *testing.T) {
	e := newEnv(t, nil)
	e.fake.Script(aitask.TaskTailor, aitest.ServerError())
	created := e.create(nil)
	e.run()
	got := e.get(created.Id)
	if got.Status != statusPending || got.ErrorCode != nil {
		t.Fatalf("after a transient failure: %+v", got)
	}
	e.run() // not due yet
	if calls := len(e.fake.CallsFor(aitask.TaskTailor)); calls != 3 {
		t.Errorf("%d attempts (the gateway's own retries included)", calls)
	}
	e.advance(2 * time.Minute)
	e.run()
	got = e.get(created.Id)
	if got.Status != statusFailed || got.ErrorCode == nil || *got.ErrorCode != "AI_PROVIDER_FAILED" {
		t.Fatalf("after the retry: %+v", got)
	}
	if e.metricSum("tailoring_runs", "outcome", "retry") != 1 || e.metricSum("tailoring_runs", "outcome", "failed") != 1 {
		t.Error("outcomes not counted")
	}

	// A retry after a transient failure that then works.
	e.fake.Script(aitask.TaskTailor, aitest.Timeout(), aitest.Timeout(), aitest.Timeout(), aitest.JSON(aitask.Echo(cvdoc.Sample())))
	second := e.create(nil)
	e.run()
	e.advance(2 * time.Minute)
	e.run()
	if got := e.get(second.Id); got.Status != statusReady {
		t.Errorf("second %+v", got)
	}
}

func TestPermanentFailuresFailAtOnceAndCanBeRetried(t *testing.T) {
	e := newEnv(t, nil)
	e.fake.Script(aitask.TaskTailor, aitest.KeyRejected())
	created := e.create(nil)
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings/"+created.Id.String()+"/retry", nil), apierrors.TailoringNotFailed)
	e.run()
	got := e.get(created.Id)
	if got.Status != statusFailed || *got.ErrorCode != "AI_KEY_REJECTED" {
		t.Fatalf("%+v", got)
	}
	e.answer(nil)
	rec := e.do("POST", "/api/v1/tailorings/"+created.Id.String()+"/retry", nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("retry %d %s", rec.Code, rec.Body.String())
	}
	var retried api.Tailoring
	apptest.Decode(t, rec, &retried)
	if retried.Status != statusPending || retried.ErrorCode != nil {
		t.Errorf("retried %+v", retried)
	}
	e.run()
	if got := e.get(created.Id); got.Status != statusReady {
		t.Errorf("after retry %+v", got)
	}
	if !slices.Contains(e.auditActions(), "tailoring.tailoring.retry") {
		t.Error("retry not audited")
	}
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings/"+uuid.Must(uuid.NewV7()).String()+"/retry", nil), apierrors.TailoringNotFound)
}

func TestTheJobFailsWhenTheCVOrTheListingIsGone(t *testing.T) {
	e := newEnv(t, nil)
	e.answer(nil)
	first := e.create(nil)
	cv := e.candidate.cv
	e.candidate.cv = nil
	e.run()
	if got := e.get(first.Id); got.Status != statusFailed || *got.ErrorCode != "TAILORING_MAIN_CV_MISSING" {
		t.Errorf("no CV: %+v", got)
	}
	e.candidate.cv = cv
	second := e.create(nil)
	delete(e.jobs.listings, e.listing.ID)
	e.run()
	if got := e.get(second.Id); got.Status != statusFailed || *got.ErrorCode != "LISTING_NOT_FOUND" {
		t.Errorf("no listing: %+v", got)
	}
}

func (e *env) list(query string) api.TailoringPage {
	e.t.Helper()
	rec := e.do("GET", "/api/v1/tailorings"+query, nil)
	if rec.Code != 200 {
		e.t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	var page api.TailoringPage
	apptest.Decode(e.t, rec, &page)
	return page
}

func TestTheListIsNewestFirstAndPaged(t *testing.T) {
	e := newEnv(t, nil)
	other := e.listing
	other.ID = uuid.Must(uuid.NewV7())
	e.jobs.listings[other.ID] = other
	var ids []uuid.UUID
	for i := range 5 {
		listing := e.listing.ID
		if i%2 == 1 {
			listing = other.ID
		}
		ids = append(ids, e.create(map[string]any{"listing_id": listing}).Id)
	}
	page := e.list("?limit=2")
	if len(page.Items) != 2 || page.Items[0].Id != ids[4] || page.Items[1].Id != ids[3] || page.NextCursor == nil {
		t.Fatalf("first page %+v", page)
	}
	next := e.list("?limit=2&before=" + *page.NextCursor)
	if len(next.Items) != 2 || next.Items[0].Id != ids[2] {
		t.Errorf("second page %+v", next.Items)
	}
	only := e.list("?listing_id=" + other.ID.String())
	if len(only.Items) != 2 || only.Items[0].Id != ids[3] || only.NextCursor != nil {
		t.Errorf("one listing %+v", only.Items)
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings?before=garbage", nil), apierrors.ValidationFailed)
}

func TestPreviewAndDownloads(t *testing.T) {
	e := newEnv(t, nil)
	pending := e.create(nil)
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings/"+pending.Id.String()+"/preview", nil), apierrors.TailoringNotReady)
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings/"+pending.Id.String()+"/export?format=pdf", nil), apierrors.TailoringNotReady)

	e.answer(func(a *aitask.TailorOutput) {
		a.Work[0].Highlights = []string{"Cut the card payment API's p95 latency by 40% with an event-driven design."}
	})
	e.run()
	r := e.get(pending.Id)
	rec := e.do("GET", "/api/v1/tailorings/"+r.Id.String()+"/preview?template=modern_two_column", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("preview %d %v", rec.Code, rec.Header())
	}
	if body := rec.Body.String(); !strings.Contains(body, "p95 latency by 40% with an event-driven design") || !strings.Contains(body, "t-modern_two_column") {
		t.Error("the preview is not the tailored CV")
	}

	rec = e.do("GET", "/api/v1/tailorings/"+r.Id.String()+"/export?format=pdf", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(rec.Body.String(), "%PDF-") {
		t.Fatalf("pdf %d %v", rec.Code, rec.Header())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="Jordan Sample - Example Systems Kft - Senior Go Developer.pdf"`) {
		t.Errorf("pdf name %s", cd)
	}
	rec = e.do("GET", "/api/v1/tailorings/"+r.Id.String()+"/export?format=docx", nil)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "Senior Go Developer.docx") || !strings.HasPrefix(rec.Body.String(), "PK") {
		t.Errorf("docx %d %v", rec.Code, rec.Header())
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings/"+r.Id.String()+"/export?format=odt", nil), apierrors.ValidationFailed)
}

func TestTheOwnerEditsTheTailoredCV(t *testing.T) {
	e := newEnv(t, nil)
	r := e.ready()
	doc := *r.Document
	doc.Basics.Summary = "Payments engineer; also ran a 40-person meetup."
	doc.Work[0].Highlights = doc.Work[0].Highlights[:1]
	doc.Skills[0].Keywords = append(doc.Skills[0].Keywords, "Elixir")

	apptest.ExpectError(t, e.do("PUT", "/api/v1/tailorings/"+r.Id.String()+"/document", map[string]any{"revision": 5, "document": doc}),
		apierrors.TailoringRevisionConflict)
	rec := e.do("PUT", "/api/v1/tailorings/"+r.Id.String()+"/document", map[string]any{"revision": 1, "document": doc})
	if rec.Code != 200 {
		t.Fatalf("save %d %s", rec.Code, rec.Body.String())
	}
	var saved api.TailoredDocumentSaved
	apptest.Decode(t, rec, &saved)
	if saved.Revision != 2 || len(saved.HonestyReport.UserUnverified) != 1 || saved.HonestyReport.UserUnverified[0].Rule != "skill_not_in_cv" {
		t.Errorf("saved %+v", saved)
	}
	got := e.get(r.Id)
	if got.Revision != 2 || got.Document.Basics.Summary != doc.Basics.Summary || !slices.Contains(got.Document.Skills[0].Keywords, "Elixir") {
		t.Error("the owner's edit was changed: the owner may add facts")
	}
	edits := 0
	for _, c := range got.ChangeLog {
		if c.Kind == "user_edit" {
			edits++
		}
	}
	if edits != 3 {
		t.Errorf("%d user edits in %+v", edits, got.ChangeLog)
	}

	bad := doc
	bad.Work = append([]cvdoc.WorkItem{}, doc.Work...)
	bad.Work[0].Company = ""
	apptest.ExpectError(t, e.do("PUT", "/api/v1/tailorings/"+r.Id.String()+"/document", map[string]any{"revision": 2, "document": bad}), apierrors.ValidationFailed)
	photo := doc
	id := uuid.Must(uuid.NewV7())
	photo.Basics.PhotoID = &id
	apptest.ExpectError(t, e.do("PUT", "/api/v1/tailorings/"+r.Id.String()+"/document", map[string]any{"revision": 2, "document": photo}), apierrors.ValidationFailed)

	pending := e.create(nil)
	apptest.ExpectError(t, e.do("PUT", "/api/v1/tailorings/"+pending.Id.String()+"/document", map[string]any{"revision": 0, "document": doc}), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("PUT", "/api/v1/tailorings/"+pending.Id.String()+"/document", map[string]any{"revision": 1, "document": doc}), apierrors.TailoringNotReady)
	if !slices.Contains(e.auditActions(), "tailoring.document.save") {
		t.Error("save not audited")
	}
}

func coverLetterAnswer(text string) string {
	return `{"greeting":"Dear Hiring Team,","paragraphs":["` + text + `","I would like to talk about the role."],"closing":"Kind regards,"}`
}

func TestCoverLetters(t *testing.T) {
	e := newEnv(t, nil)
	e.answer(nil)
	e.fake.On(aitask.TaskCoverLetter, coverLetterAnswer("I build payment services in Go. I led 300 engineers."))
	created := e.create(map[string]any{"include_cover_letter": true})
	e.run() // the tailoring, then the letter it queued
	got := e.get(created.Id)
	if got.CoverLetter == nil || got.CoverLetter.Status != statusReady || got.CoverLetter.Revision != 1 {
		t.Fatalf("letter %+v", got.CoverLetter)
	}
	letter := got.CoverLetter
	if !slices.Equal(letter.Content.Paragraphs, []string{"I build payment services in Go.", "I would like to talk about the role."}) ||
		letter.Content.Signature != "Jordan Sample" || letter.Tone != "formal" || letter.Length != "medium" {
		t.Errorf("content %+v", letter.Content)
	}
	if len(letter.HonestyReport.RejectedChanges) != 1 || letter.HonestyReport.RejectedChanges[0].Rule != "new_number" {
		t.Errorf("letter honesty %+v", letter.HonestyReport)
	}
	if e.metricSum("tailoring_cover_letters", "outcome", "ready") != 1 {
		t.Error("letter not counted")
	}

	// Edit, conflict, downloads.
	content := map[string]any{"greeting": "Dear Ms Example,", "paragraphs": []string{"First.", "  ", "Second."}, "closing": "Best,", "signature": "Jordan"}
	apptest.ExpectError(t, e.do("PUT", "/api/v1/tailorings/"+created.Id.String()+"/cover-letter", map[string]any{"revision": 9, "content": content}),
		apierrors.CoverLetterRevisionConflict)
	rec := e.do("PUT", "/api/v1/tailorings/"+created.Id.String()+"/cover-letter", map[string]any{"revision": 1, "content": content})
	if rec.Code != 200 {
		t.Fatalf("save letter %d %s", rec.Code, rec.Body.String())
	}
	if l := e.get(created.Id).CoverLetter; l.Revision != 2 || !slices.Equal(l.Content.Paragraphs, []string{"First.", "Second."}) {
		t.Errorf("edited %+v", l)
	}
	rec = e.do("GET", "/api/v1/tailorings/"+created.Id.String()+"/cover-letter/export?format=pdf", nil)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "Jordan Sample - Example Systems Kft - Senior Go Developer - Cover letter.pdf") {
		t.Errorf("letter pdf %d %v", rec.Code, rec.Header())
	}
	rec = e.do("GET", "/api/v1/tailorings/"+created.Id.String()+"/cover-letter/export?format=docx", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "PK") {
		t.Errorf("letter docx %d", rec.Code)
	}

	// A new letter: in progress meanwhile, the old text kept as a revision.
	rec = e.do("POST", "/api/v1/tailorings/"+created.Id.String()+"/cover-letter", map[string]any{"tone": "friendly", "length": "short"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("new letter %d %s", rec.Code, rec.Body.String())
	}
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings/"+created.Id.String()+"/cover-letter", map[string]any{}), apierrors.CoverLetterInProgress)
	apptest.ExpectError(t, e.do("PUT", "/api/v1/tailorings/"+created.Id.String()+"/cover-letter", map[string]any{"revision": 2, "content": content}),
		apierrors.CoverLetterInProgress)
	e.run()
	l := e.get(created.Id).CoverLetter
	if l.Status != statusReady || l.Revision != 3 || l.Tone != "friendly" || l.Length != "short" || len(e.store.LetterRevisions()) != 2 {
		t.Errorf("regenerated %+v, %d revisions", l, len(e.store.LetterRevisions()))
	}
	if req := e.fake.CallsFor(aitask.TaskCoverLetter); len(req) != 2 || !strings.Contains(req[1].Messages[len(req[1].Messages)-1].Text, `"tone":"friendly"`) {
		t.Error("the letter request does not carry the tone")
	}
	for _, a := range []string{"tailoring.cover_letter.create", "tailoring.cover_letter.complete", "tailoring.cover_letter.save"} {
		if !slices.Contains(e.auditActions(), a) {
			t.Errorf("%s not audited", a)
		}
	}
}

func TestCoverLetterPreconditions(t *testing.T) {
	e := newEnv(t, nil)
	pending := e.create(nil)
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings/"+pending.Id.String()+"/cover-letter", map[string]any{}), apierrors.TailoringNotReady)
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings/"+pending.Id.String()+"/cover-letter/export?format=pdf", nil), apierrors.TailoringNotReady)
	e.answer(nil)
	e.run()
	apptest.ExpectError(t, e.do("GET", "/api/v1/tailorings/"+pending.Id.String()+"/cover-letter/export?format=pdf", nil), apierrors.CoverLetterNotReady)
	apptest.ExpectError(t, e.do("PUT", "/api/v1/tailorings/"+pending.Id.String()+"/cover-letter",
		map[string]any{"revision": 1, "content": map[string]any{"greeting": "", "paragraphs": []string{"x"}, "closing": "", "signature": ""}}), apierrors.CoverLetterNotReady)
	apptest.ExpectError(t, e.do("POST", "/api/v1/tailorings/"+pending.Id.String()+"/cover-letter", map[string]any{"tone": "rude"}), apierrors.ValidationFailed)

	// A letter the honesty check keeps nothing of fails.
	e.fake.On(aitask.TaskCoverLetter, `{"greeting":"Hi,","paragraphs":["I have 25 years of Rust."],"closing":"Bye,"}`)
	if rec := e.do("POST", "/api/v1/tailorings/"+pending.Id.String()+"/cover-letter", map[string]any{}); rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	e.run()
	l := e.get(pending.Id).CoverLetter
	if l.Status != statusFailed || *l.ErrorCode != "COVER_LETTER_NOTHING_TRUTHFUL" {
		t.Errorf("letter %+v", l)
	}
}

// The job is safe to run twice at once: one claim, one AI call, one result.
func TestTheJobRunsTwiceAtOnce(t *testing.T) {
	e := newEnv(t, nil)
	e.answer(nil)
	created := e.create(nil)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.run()
		}()
	}
	wg.Wait()
	if calls := len(e.fake.CallsFor(aitask.TaskTailor)); calls != 1 {
		t.Errorf("%d AI calls", calls)
	}
	if got := e.get(created.Id); got.Status != statusReady || got.Revision != 1 {
		t.Errorf("%+v", got)
	}
	completes := 0
	for _, a := range e.auditActions() {
		if a == "tailoring.tailoring.complete" {
			completes++
		}
	}
	if completes != 1 {
		t.Errorf("%d completions", completes)
	}
}

// blockingAI holds the first call until released, then answers like the fake.
type blockingAI struct {
	ai.Client
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func (b *blockingAI) Generate(ctx context.Context, req ai.Request) (ai.Result, error) {
	first := false
	b.once.Do(func() { first = true })
	if first {
		close(b.started)
		select {
		case <-b.release:
		case <-ctx.Done():
			return ai.Result{}, ctx.Err()
		}
	}
	return b.Client.Generate(ctx, req)
}

// A run that outlives its lease loses the row: the run that took over writes the result, the late
// one writes nothing.
func TestALateRunDoesNotOverwriteTheRunThatTookOver(t *testing.T) {
	fake := aitest.NewFake()
	blocking := &blockingAI{Client: fake, started: make(chan struct{}), release: make(chan struct{})}
	e := newEnv(t, blocking)
	e.fake = fake
	e.answer(nil)
	created := e.create(nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.run()
	}()
	<-blocking.started
	e.advance(worker.DefaultLease + time.Minute) // the first run's lease is over
	e.run()                                      // the second run takes the row over and finishes it
	if got := e.get(created.Id); got.Status != statusReady {
		t.Fatalf("taken over: %+v", got)
	}
	close(blocking.release)
	<-done
	got := e.get(created.Id)
	if got.Status != statusReady || got.Revision != 1 {
		t.Errorf("after the late run %+v", got)
	}
	completes := 0
	for _, a := range e.auditActions() {
		if a == "tailoring.tailoring.complete" {
			completes++
		}
	}
	if completes != 1 {
		t.Errorf("%d completions", completes)
	}
	if e.metricSum("tailoring_runs", "outcome", "released") != 1 {
		t.Error("the late run is counted as released")
	}
}

// When the service stops during a run, the row goes back to pending; the attempt does not count.
func TestStoppingPutsTheRowBack(t *testing.T) {
	fake := aitest.NewFake()
	blocking := &blockingAI{Client: fake, started: make(chan struct{}), release: make(chan struct{})}
	e := newEnv(t, blocking)
	e.fake = fake
	e.answer(nil)
	created := e.create(nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = e.wiring.Worker.Run(ctx)
	}()
	<-blocking.started
	if got := e.get(created.Id); got.Status != statusRunning {
		t.Errorf("while running: %s", got.Status)
	}
	cancel()
	<-done
	got := e.get(created.Id)
	if got.Status != statusPending {
		t.Fatalf("after stopping: %+v", got)
	}
	e.run()
	if got := e.get(created.Id); got.Status != statusReady {
		t.Errorf("next run %+v", got)
	}
}

func TestTheLoopRunsWhenKicked(t *testing.T) {
	e := newEnv(t, nil)
	e.answer(nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.wiring.Worker.Loop(ctx, time.Hour)
	}()
	created := e.create(nil) // the command kicks the loop
	deadline := time.Now().Add(5 * time.Second)
	for e.get(created.Id).Status != statusReady && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if got := e.get(created.Id); got.Status != statusReady {
		t.Errorf("not run: %s", got.Status)
	}
}

// The query contract for autofill: the newest ready tailoring of a listing, and its PDF.
func TestTheTailoringContract(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	if _, err := e.wiring.Tailoring.CurrentTailoring(ctx, e.owner, e.listing.ID); !errors.Is(err, contracts.ErrNoTailoring) {
		t.Errorf("none yet: %v", err)
	}
	first := e.ready()
	e.answer(nil)
	second := e.create(nil) // pending: not current
	cur, err := e.wiring.Tailoring.CurrentTailoring(ctx, e.owner, e.listing.ID)
	if err != nil || cur.ID != first.Id || cur.Revision != 1 || cur.Document.Basics.Name != "Jordan Sample" || cur.Language != "en" {
		t.Fatalf("current %+v %v", cur, err)
	}
	e.run()
	if cur, _ := e.wiring.Tailoring.CurrentTailoring(ctx, e.owner, e.listing.ID); cur.ID != second.Id {
		t.Errorf("the newest ready one is current: %s", cur.ID)
	}
	f, err := e.wiring.Tailoring.ExportPDF(ctx, e.owner, first.Id)
	if err != nil || f.Filename != "Jordan Sample - Example Systems Kft - Senior Go Developer.pdf" || f.ContentType != cvdoc.ContentTypePDF {
		t.Errorf("pdf %s %v", f.Filename, err)
	}
	if _, err := e.wiring.Tailoring.ExportPDF(ctx, uuid.Must(uuid.NewV7()), first.Id); !errors.Is(err, contracts.ErrNoTailoring) {
		t.Errorf("another owner: %v", err)
	}
	if _, err := e.wiring.Tailoring.CurrentTailoring(ctx, uuid.Must(uuid.NewV7()), e.listing.ID); !errors.Is(err, contracts.ErrNoTailoring) {
		t.Errorf("another owner's listing: %v", err)
	}
}

// The cover letter through the contract: none until one is written, then its PDF (also while a
// new one is being written: the last text), never another owner's or a tailoring's not ready.
func TestTheTailoringContractCoverLetter(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	pending := e.create(nil)
	if _, err := e.wiring.Tailoring.ExportCoverLetterPDF(ctx, e.owner, pending.Id); !errors.Is(err, contracts.ErrNoTailoring) {
		t.Errorf("not ready: %v", err)
	}
	e.answer(nil)
	e.run()
	cur, err := e.wiring.Tailoring.CurrentTailoring(ctx, e.owner, e.listing.ID)
	if err != nil || cur.CoverLetter != nil {
		t.Fatalf("no letter yet: %+v %v", cur.CoverLetter, err)
	}
	if _, err := e.wiring.Tailoring.ExportCoverLetterPDF(ctx, e.owner, pending.Id); !errors.Is(err, contracts.ErrNoCoverLetter) {
		t.Errorf("no letter: %v", err)
	}

	e.fake.Script(aitask.TaskCoverLetter, aitest.Refused(), aitest.Text(coverLetterAnswer("I build payment services in Go.")))
	if rec := e.do("POST", "/api/v1/tailorings/"+pending.Id.String()+"/cover-letter", map[string]any{}); rec.Code != http.StatusAccepted {
		t.Fatalf("letter %d %s", rec.Code, rec.Body.String())
	}
	e.run() // the first letter fails: still nothing written
	if _, err := e.wiring.Tailoring.ExportCoverLetterPDF(ctx, e.owner, pending.Id); !errors.Is(err, contracts.ErrNoCoverLetter) {
		t.Errorf("failed letter: %v", err)
	}
	if rec := e.do("POST", "/api/v1/tailorings/"+pending.Id.String()+"/cover-letter", map[string]any{}); rec.Code != http.StatusAccepted {
		t.Fatalf("letter again %d %s", rec.Code, rec.Body.String())
	}
	e.run()

	const name = "Jordan Sample - Example Systems Kft - Senior Go Developer - Cover letter.pdf"
	cur, err = e.wiring.Tailoring.CurrentTailoring(ctx, e.owner, e.listing.ID)
	if err != nil || cur.CoverLetter == nil || cur.CoverLetter.Filename != name || cur.CoverLetter.Language != "en" || cur.CoverLetter.Revision != 1 {
		t.Fatalf("letter %+v %v", cur.CoverLetter, err)
	}
	pdfCalls := func() int {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.pdfCalls
	}
	calls := pdfCalls()
	f, err := e.wiring.Tailoring.ExportCoverLetterPDF(ctx, e.owner, pending.Id)
	if err != nil || f.Filename != name || f.ContentType != cvdoc.ContentTypePDF || pdfCalls() != calls+1 {
		t.Errorf("letter pdf %q %v", f.Filename, err)
	}

	// A new letter being written: the last text is still handed out.
	if rec := e.do("POST", "/api/v1/tailorings/"+pending.Id.String()+"/cover-letter", map[string]any{}); rec.Code != http.StatusAccepted {
		t.Fatalf("rewrite %d", rec.Code)
	}
	if _, err := e.wiring.Tailoring.ExportCoverLetterPDF(ctx, e.owner, pending.Id); err != nil {
		t.Errorf("while rewriting: %v", err)
	}
	if cur, _ := e.wiring.Tailoring.CurrentTailoring(ctx, e.owner, e.listing.ID); cur.CoverLetter == nil {
		t.Error("while rewriting the written letter is still there")
	}
	if _, err := e.wiring.Tailoring.ExportCoverLetterPDF(ctx, uuid.Must(uuid.NewV7()), pending.Id); !errors.Is(err, contracts.ErrNoTailoring) {
		t.Errorf("another owner: %v", err)
	}
}

func TestNothingLeaksIntoTheAuditLog(t *testing.T) {
	e := newEnv(t, nil)
	e.fake.On(aitask.TaskCoverLetter, coverLetterAnswer("I build payment services in Go."))
	e.answer(func(a *aitask.TailorOutput) {
		a.Summary = new(string)
		*a.Summary = "Payment services in Go and PostgreSQL."
	})
	created := e.create(map[string]any{"include_cover_letter": true})
	e.run()
	for _, a := range e.store.Audits() {
		data := strings.ToLower(jsonOf(t, a.Before) + jsonOf(t, a.After))
		for _, secret := range []string{"jordan", "payment services", "example payments", "dear hiring"} {
			if strings.Contains(data, secret) {
				t.Errorf("audit %s holds %q: %s", a.Action, secret, data)
			}
		}
	}
	_ = created
}
