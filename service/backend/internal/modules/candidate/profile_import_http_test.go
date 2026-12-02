package candidate_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// profileCapture is a fictional profile as the extension sends it: a grouped company (two
// positions), a current position, dates normalised and as a page writes them.
func profileCapture() map[string]any {
	return map[string]any{
		"profile_url": "https://www.linkedin.com/in/alex-example/",
		"name":        "Alex Example",
		"headline":    "Backend engineer",
		"location":    "Budapest, Hungary",
		"about":       "I build calm, well-tested services.",
		"experience": []any{
			map[string]any{"company": "Northwind Analytics", "title": "Senior Backend Engineer", "employment_type": "Full-time",
				"start": "2023-02", "description_lines": []any{"• Led the move of the billing service to Go."}},
			map[string]any{"company": "Northwind Analytics", "title": "Backend Engineer", "start": "2020-09", "end": "2023-01",
				"description_lines": []any{}},
			map[string]any{"company": "Example Payments Kft.", "title": "Software Developer", "start": "2018. márc.", "end": "2020. aug.",
				"description_lines": []any{}},
		},
		"education":         []any{map[string]any{"school": "Example University of Technology", "degree": "MSc", "start": "2014", "end": "2016", "description_lines": []any{}}},
		"skills":            []any{"Go", "PostgreSQL"},
		"certifications":    []any{},
		"languages":         []any{map[string]any{"language": "English", "proficiency_text": "Full professional proficiency"}},
		"projects":          []any{},
		"captured_sections": []any{"intro", "about", "experience", "education", "skills", "languages"},
	}
}

func (e *env) profileImport(body any) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/cv/imports/profile", body)
}

func TestImportAProfileAndMergeIt(t *testing.T) {
	e := newEnv(t)
	doc := cvdoc.Sample()
	saved := e.save(0, doc)

	rec := e.profileImport(profileCapture())
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var created api.CvImport
	apptest.Decode(t, rec, &created)
	if created.Status != api.CvImportStatusReady || created.Format != api.ImportFormatLinkedinProfile ||
		created.FileName != "www.linkedin.com/in/alex-example" || created.FileSize != 0 || created.FileAvailable ||
		created.TextStats != nil || created.Draft == nil || created.CompletedAt == nil {
		t.Fatalf("created %+v", created)
	}
	d := created.Draft
	if d.Basics.Name != "Alex Example" || len(d.Work) != 3 || d.Work[2].StartDate != "2018-03" || d.Work[0].EndDate != "" ||
		len(d.Skills) != 1 || len(d.Languages) != 1 || d.Languages[0].Fluency != cvdoc.FluencyC1 {
		t.Fatalf("draft %+v", d)
	}
	if !slices.ContainsFunc(created.Flags, func(f api.CvImportFlag) bool { return f.Code == api.LevelMapped && f.Path == "/languages/0/fluency" }) {
		t.Errorf("flags %+v", created.Flags)
	}

	// The list and the review show it like any import.
	rec = e.do("GET", "/api/v1/cv/imports", nil)
	var page api.CvImportPage
	apptest.Decode(t, rec, &page)
	if len(page.Items) != 1 || page.Items[0].Format != api.ImportFormatLinkedinProfile || page.Items[0].FileName != created.FileName {
		t.Errorf("list %+v", page.Items)
	}
	if got := e.getImport(created.Id); got.Status != api.CvImportStatusReady || got.Draft == nil {
		t.Errorf("get %+v", got)
	}

	// Merge: the sample CV's own entries stay, the profile's positions are added at the end.
	rec = e.apply(created.Id, "merge", saved.Revision)
	if rec.Code != 200 {
		t.Fatalf("merge %d %s", rec.Code, rec.Body.String())
	}
	cv := e.getCV()
	if len(cv.Document.Work) != len(doc.Work)+3 || cv.Document.Work[0].ID != doc.Work[0].ID ||
		cv.Document.Work[len(doc.Work)].Company != "Northwind Analytics" || cv.Document.Basics.Name != doc.Basics.Name {
		t.Errorf("merged work %+v", cv.Document.Work)
	}
	if got := auditActions(e); !slices.Equal(got, []string{store.ActionCVSave, store.ActionImportCreate, store.ActionImportApply}) {
		t.Errorf("audits %v", got)
	}
	raw, _ := json.Marshal(e.store.Audits())
	for _, personal := range []string{"Alex", "Northwind", "alex-example", "Budapest"} {
		if strings.Contains(string(raw), personal) {
			t.Errorf("an audit record holds personal data (%s): %s", personal, raw)
		}
	}
	if !strings.Contains(string(raw), `"linkedin_profile"`) || !strings.Contains(string(raw), `"experience":3`) {
		t.Errorf("audit lacks the format or counts: %s", raw)
	}
	if n := counter(t, e.reader, "candidate_imports", ""); n != 1 {
		t.Errorf("imports counted %d", n)
	}
	if n := counter(t, e.reader, "candidate_cv_saves", "import_merge"); n != 1 {
		t.Errorf("cv saves %d", n)
	}
}

func TestImportAProfileAndReplaceTheSample(t *testing.T) {
	e := newEnv(t)
	rec := e.profileImport(profileCapture())
	var created api.CvImport
	apptest.Decode(t, rec, &created)
	rec = e.apply(created.Id, "replace", 0)
	if rec.Code != 200 {
		t.Fatalf("replace %d %s", rec.Code, rec.Body.String())
	}
	cv := e.getCV()
	if cv.IsSample || cv.Document.Basics.Name != "Alex Example" || len(cv.Document.Work) != 3 ||
		len(cv.Document.Basics.Profiles) != 1 || cv.Document.Basics.Profiles[0].URL != "https://www.linkedin.com/in/alex-example/" {
		t.Errorf("cv %+v", cv.Document.Basics)
	}
	apptest.ExpectError(t, e.apply(created.Id, "merge", cv.Revision), apierrors.CvImportClosed)
}

func TestProfileImportRefusals(t *testing.T) {
	e := newEnv(t)
	with := func(change func(map[string]any)) map[string]any {
		c := profileCapture()
		change(c)
		return c
	}
	tests := []struct {
		name string
		body any
		want apierrors.Entry
	}{
		{"another site", with(func(c map[string]any) { c["profile_url"] = "https://example.com/in/alex/" }), apierrors.ValidationFailed},
		{"not a profile", with(func(c map[string]any) { c["profile_url"] = "https://www.linkedin.com/company/northwind/" }), apierrors.ValidationFailed},
		{"unknown key", with(func(c map[string]any) { c["photo"] = "x" }), apierrors.ValidationFailed},
		{"null instead of left out", with(func(c map[string]any) { c["headline"] = nil }), apierrors.ValidationFailed},
		{"unknown section", with(func(c map[string]any) { c["captured_sections"] = []any{"endorsements"} }), apierrors.ValidationFailed},
		{"position without start", with(func(c map[string]any) {
			c["experience"] = []any{map[string]any{"company": "Northwind Analytics", "title": "Engineer", "description_lines": []any{}}}
		}), apierrors.ValidationFailed},
		{"too many lines", with(func(c map[string]any) {
			lines := make([]any, 51)
			for i := range lines {
				lines[i] = "line"
			}
			c["experience"] = []any{map[string]any{"company": "Northwind Analytics", "title": "Engineer", "start": "2020", "description_lines": lines}}
		}), apierrors.ValidationFailed},
		{"nothing to import", map[string]any{"profile_url": "https://www.linkedin.com/in/alex-example/", "experience": []any{}, "education": []any{},
			"skills": []any{}, "certifications": []any{}, "languages": []any{}, "projects": []any{}, "captured_sections": []any{"skills"}},
			apierrors.CvImportProfileEmpty},
		{"over the body limit", with(func(c map[string]any) { c["about"] = strings.Repeat("a", 2<<20) }), apierrors.PayloadTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apptest.ExpectError(t, e.profileImport(tt.body), tt.want)
		})
	}
	apptest.ExpectError(t, e.do("POST", "/api/v1/cv/imports/profile", profileCapture(), anonymous, "1"), apierrors.LoginRequired)
	if len(e.store.Audits()) != 0 {
		t.Error("a refused profile import changed something")
	}
	rec := e.do("GET", "/api/v1/cv/imports", nil)
	var page api.CvImportPage
	apptest.Decode(t, rec, &page)
	if len(page.Items) != 0 {
		t.Errorf("stored %+v", page.Items)
	}
}
