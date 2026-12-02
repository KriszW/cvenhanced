package domain

import (
	"encoding/json"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// The sample CV's ids (cvdoc/sample.en.json).
var (
	idWork1   = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001") // Senior Backend Engineer, Example Payments Ltd.
	idWork2   = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000002") // Backend Developer, Sample Logistics Kft.
	idWork3   = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000003") // Developer intern, Example Studio
	idEdu     = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000004")
	idSkill1  = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000005")
	idProject = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000008")
	idCustom  = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000012")
)

func mainCV(t *testing.T) cvdoc.Document {
	t.Helper()
	d := cvdoc.Sample()
	d.Normalise()
	if errs := cvdoc.Validate(&d, ""); len(errs) > 0 {
		t.Fatalf("sample invalid: %v", errs)
	}
	return d
}

func clone(t *testing.T, d cvdoc.Document) cvdoc.Document {
	t.Helper()
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var out cvdoc.Document
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// verify runs the honesty check on a draft and checks the result is always a valid CV.
func verify(t *testing.T, main, draft cvdoc.Document, lang string, gaps ...string) CheckResult {
	t.Helper()
	draft.Normalise()
	res := VerifyAI(CheckInput{Main: main, Draft: draft, Language: lang, GapTerms: gaps})
	doc := res.Document
	if errs := cvdoc.Validate(&doc, ""); len(errs) > 0 {
		t.Fatalf("the checked document is not valid: %v", errs)
	}
	return res
}

func findRule(res CheckResult, rule Rule) []Finding {
	var out []Finding
	for _, f := range res.Rejected {
		if f.Rule == rule {
			out = append(out, f)
		}
	}
	return out
}

func onlyFinding(t *testing.T, res CheckResult, rule Rule) Finding {
	t.Helper()
	if len(res.Rejected) != 1 || res.Rejected[0].Rule != rule {
		t.Fatalf("want exactly one %s finding, got %+v", rule, res.Rejected)
	}
	return res.Rejected[0]
}

func hasChange(res CheckResult, kind ChangeKind, section, field string) bool {
	for _, c := range res.Changes {
		if c.Kind == kind && c.Section == section && (field == "" || c.Field == field) {
			return true
		}
	}
	return false
}

func workByID(d cvdoc.Document, id uuid.UUID) *cvdoc.WorkItem {
	for i := range d.Work {
		if d.Work[i].ID == id {
			return &d.Work[i]
		}
	}
	return nil
}

func contains(items []string, s string) bool {
	for _, i := range items {
		if i == s {
			return true
		}
	}
	return false
}
