package autofill_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/planner"
)

// exp is what one field of a synthetic form must get: its action, its value (the text of a set,
// the option value of a select, "true"/"false" of a check, "" otherwise), its source and its
// reason code ("" for none).
type exp struct {
	action, value, source, reason string
	review                        bool
}

func sensitive() exp { return exp{"skip", "", "none", "SENSITIVE_QUESTION", true} }

// formPlan plans one of the synthetic forms of testdata/forms (fictional pages written for these
// tests) for the env's listing.
func (e *env) formPlan(name string) plan {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "forms", name))
	if err != nil {
		e.t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		e.t.Fatal(err)
	}
	body["listing_id"] = e.listing.ID
	return e.plan(body)
}

func checkForm(t *testing.T, p plan, want map[string]exp) {
	t.Helper()
	if len(p.Fills) != len(want) {
		t.Errorf("%d fills for %d expectations", len(p.Fills), len(want))
	}
	for key, w := range want {
		f := p.fill(key)
		if f == nil {
			t.Errorf("%s: no fill", key)
			continue
		}
		var value string
		switch f["action"] {
		case "set":
			value, _ = f["value"].(string)
		case "select":
			value, _ = f["option_value"].(string)
		case "check":
			if b, ok := f["checked"].(bool); ok {
				value = map[bool]string{true: "true", false: "false"}[b]
			}
		}
		reason, _ := f["reason_code"].(string)
		if f["action"] != w.action || value != w.value || f["source"] != w.source || reason != w.reason || f["needs_review"] != w.review {
			t.Errorf("%s: got %v %q %v %q review %v; want %+v", key, f["action"], value, f["source"], reason, f["needs_review"], w)
		}
		if w.reason == "SENSITIVE_QUESTION" && (f["sensitive"] != true || f["sensitive_category"] == nil) {
			t.Errorf("%s: not marked sensitive: %v", key, f)
		}
	}
}

const draftText = "I build payment services in Go, as Example Systems Kft. does."

// A single-page form with a voluntary self-identification block, for a listing with a tailored CV.
func TestSinglePageForm(t *testing.T) {
	e := newEnv(t, nil)
	tailored := e.tailor()
	e.draft(answer("q1", draftText, 0.85))
	p := e.formPlan("single-page.json")
	checkForm(t, p, map[string]exp{
		"f01": {"set", "Jordan", "profile", "", false},
		"f02": {"set", "Sample", "profile", "", false},
		"f03": {"set", "jordan.sample@example.com", "profile", "", false},
		"f04": {"set", "+36 1 555 0123", "profile", "", false},
		"f05": {"set", "Budapest", "profile", "", false},
		"f06": {"attach_file", "", "tailored_cv", "", false},
		"f07": {"skip", "", "none", "NO_DATA", false},
		"f08": {"skip", "", "none", "COVER_LETTER_FILE_UNAVAILABLE", true},
		"f09": {"set", "https://www.linkedin.com/in/jordan-sample", "profile", "", false},
		"f10": {"set", "https://jordan.example.com", "cv", "", false},
		"f11": {"select", "1", "profile", "", false},
		"f12": {"select", "0", "profile", "", false},
		"f13": {"skip", "", "none", "NO_DATA", false},
		"f14": {"set", draftText, "ai_draft", "", true},
		"f15": {"set", "65,000 EUR", "profile", "", false},
		"f16": {"set", "30 days", "profile", "", false},
		"f17": sensitive(), "f18": sensitive(), "f19": sensitive(), "f20": sensitive(),
	})
	if p.File["kind"] != "tailored_cv" || p.File["tailoring_id"] != tailored.ID.String() {
		t.Errorf("file %v", p.File)
	}
	if p.AIStatus != "used" || p.Summary["sensitive"] != 4.0 {
		t.Errorf("ai %s summary %v", p.AIStatus, p.Summary)
	}
}

// A multi-step wizard: numbered work and education sections, a separate calling code, a lone
// upload field, and a self-identification step.
func TestWizardForm(t *testing.T) {
	e := newEnv(t, nil)
	e.draft(choice("q1", 0.3))
	p := e.formPlan("wizard.json")
	checkForm(t, p, map[string]exp{
		"w01": {"select", "c3", "profile", "", false},
		"w02": {"set", "Jordan", "profile", "", false},
		"w03": {"set", "Sample", "profile", "", false},
		"w04": {"set", "1 Example Street", "profile", "", false},
		"w05": {"set", "Budapest", "profile", "", false},
		"w06": {"set", "1011", "profile", "", false},
		"w07": {"set", "jordan.sample@example.com", "profile", "", false},
		"w08": {"skip", "", "none", "AI_NO_ANSWER", true},
		"w09": {"select", "x36", "profile", "", false},
		"w10": {"set", "1 555 0123", "profile", "", false},
		"w11": {"skip", "", "none", "NO_DATA", true},
		"w12": {"set", "Senior Backend Engineer", "cv", "", false},
		"w13": {"set", "Example Payments Ltd.", "cv", "", false},
		"w14": {"set", "Budapest", "cv", "", false},
		"w15": {"check", "true", "cv", "", false},
		"w16": {"set", "2021-03", "cv", "", false},
		"w17": {"set", p.fill("w17")["value"].(string), "cv", "", true},
		"w18": {"set", "Example University of Technology", "cv", "", false},
		"w19": {"select", "d2", "cv", "", true},
		"w20": {"set", "Computer Science", "cv", "", false},
		"w21": {"attach_file", "", "cv", "", true},
		"w22": sensitive(),
		"w23": {"select", "n", "profile", "", false},
		"w24": {"select", "n", "profile", "", false},
		"w25": sensitive(), "w26": sensitive(), "w27": sensitive(), "w28": sensitive(), "w29": sensitive(), "w30": sensitive(),
	})
	if p.File["kind"] != "main_cv" {
		t.Errorf("file %v", p.File)
	}
}

// A compact form: links, custom questions for the AI, a derived monthly salary, a diversity survey
// and a consent.
func TestCompactForm(t *testing.T) {
	e := newEnv(t, nil)
	e.draft(choice("q1", 0.9, "o1"), answer("q2", draftText, 0.8))
	p := e.formPlan("compact.json")
	checkForm(t, p, map[string]exp{
		"c01": {"attach_file", "", "cv", "", false},
		"c02": {"set", "Jordan Sample", "profile", "", false},
		"c03": {"set", "jordan.sample@example.com", "profile", "", false},
		"c04": {"set", "+36 1 555 0123", "profile", "", false},
		"c05": {"set", "Example Payments Ltd.", "cv", "", false},
		"c06": {"set", "https://www.linkedin.com/in/jordan-sample", "profile", "", false},
		"c07": {"set", "https://github.com/jordan-sample", "profile", "", false},
		"c08": {"set", "https://jordan.example.com", "cv", "", false},
		"c09": {"set", "https://portfolio.example.com/jordan-sample", "cv", "", false},
		"c10": {"select", "Yes", "ai_draft", "", true},
		"c11": {"skip", "", "none", "NO_DATA", true},
		"c12": {"set", "5,417 EUR", "profile", "DERIVED_VALUE", true},
		"c13": {"set", draftText, "ai_draft", "", true},
		"c14": sensitive(), "c15": sensitive(), "c16": sensitive(),
		"c17": {"skip", "", "none", "CONSENT_REQUIRED", true},
	})
}

// A Hungarian form: Hungarian labels, a monthly gross salary, a level question, a draft asked for
// in Hungarian.
func TestHungarianForm(t *testing.T) {
	e := newEnv(t, nil)
	e.draft(answer("q1", "Go nyelven építek fizetési szolgáltatásokat.", 0.8))
	p := e.formPlan("hungarian.json")
	checkForm(t, p, map[string]exp{
		"h01": {"set", "Sample", "profile", "", false},
		"h02": {"set", "Jordan", "profile", "", false},
		"h03": {"set", "jordan.sample@example.com", "profile", "", false},
		"h04": {"set", "+36 1 555 0123", "profile", "", false},
		"h05": {"set", "1011", "profile", "", false},
		"h06": {"set", "Budapest", "profile", "", false},
		"h07": sensitive(), "h08": sensitive(),
		"h09": {"attach_file", "", "cv", "", false},
		"h10": {"set", "5 417 EUR", "profile", "DERIVED_VALUE", true},
		"h11": {"set", "2027-02-01", "profile", "", false},
		"h12": {"select", "3", "cv", "", false},
		"h13": {"set", "Go nyelven építek fizetési szolgáltatásokat.", "ai_draft", "", true},
		"h14": {"skip", "", "none", "CONSENT_REQUIRED", true},
	})
	calls := e.fake.CallsFor(planner.TaskDraft)
	var in struct{ Language string }
	if err := json.Unmarshal([]byte(calls[0].Messages[len(calls[0].Messages)-1].Text), &in); err != nil || in.Language != "hu" {
		t.Errorf("the draft is asked for in %q (%v)", in.Language, err)
	}
}

// A German form: a salutation, German labels, a date in the placeholder's format, a notice period
// option, a cover letter upload.
func TestGermanForm(t *testing.T) {
	e := newEnv(t, nil)
	p := e.formPlan("german.json")
	checkForm(t, p, map[string]exp{
		"d01": sensitive(),
		"d02": {"set", "Jordan", "profile", "", false},
		"d03": {"set", "Sample", "profile", "", false},
		"d04": {"set", "jordan.sample@example.com", "profile", "", false},
		"d05": {"set", "+36 1 555 0123", "profile", "", false},
		"d06": {"set", "1 Example Street", "profile", "", false},
		"d07": {"set", "1011", "profile", "", false},
		"d08": {"set", "Budapest", "profile", "", false},
		"d09": {"select", "HU", "profile", "", false},
		"d10": sensitive(), "d11": sensitive(),
		"d12": {"set", "65.000 EUR", "profile", "", false},
		"d13": {"set", "01.02.2027", "profile", "", false},
		"d14": {"select", "1", "profile", "", false},
		"d15": {"attach_file", "", "cv", "", false},
		"d16": {"skip", "", "none", "COVER_LETTER_FILE_UNAVAILABLE", true},
		"d17": {"check", "true", "profile", "", false},
		"d18": {"skip", "", "none", "CONSENT_REQUIRED", true},
	})
	if p.AIStatus != "not_needed" || len(e.fake.Calls()) != 0 {
		t.Errorf("nothing was open for the AI: %s", p.AIStatus)
	}
}
