package extraction

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

const page = `Backend fejlesztő (Go)
Minta Zrt. – Debrecen, hibrid
Elvárások:
• 3+ év Go tapasztalat
• PostgreSQL ismerete
Előny:
- Kubernetes
Amit kínálunk: rugalmas munkaidő, home office.
Jelentkezési határidő: 2026. december 31.`

func TestTheSchemaIsPortable(t *testing.T) {
	if err := ai.CheckSchema(Schema); err != nil {
		t.Fatal(err)
	}
}

func TestNormalisedContains(t *testing.T) {
	h := newHaystack(page)
	for needle, want := range map[string]bool{
		"3+ év Go tapasztalat":    true,
		"3 EV go TAPASZTALAT.":    true,
		"postgresql ismerete":     true,
		"rugalmas munkaidő":       true,
		"Minta Zrt.":              true,
		"Jelentkezési határidő":   true,
		"Go":                      true,
		"Python tapasztalat":      false,
		"postgres":                false, // whole words only
		"ismerete Előny Kubernet": false,
		"":                        false,
		"!!!":                     false,
	} {
		if got := h.contains(needle); got != want {
			t.Errorf("contains(%q) = %v", needle, got)
		}
	}
}

func s(v string) *string { return &v }

// The AI's answer keeps only what the page says; the rest is counted.
func TestTheCheckDropsWhatThePageDoesNotSay(t *testing.T) {
	a := answer{
		IsJobListing: true, Confidence: 1.7,
		Title: s("Backend fejlesztő (Go)"), Company: s("Minta Zrt."), Location: s("Budapest"), SalaryText: s("800 000 Ft"),
		EmploymentType: s(" FULL_TIME "), WorkplaceType: s("hybrid"), Language: s("hu"),
		Requirements: []string{"• 3+ év Go tapasztalat", "PostgreSQL ismerete", "postgresql ISMERETE", "5 év Java", "  "},
		NiceToHave:   []string{"Kubernetes", "Docker"},
		Benefits:     []string{"rugalmas munkaidő"},
		ExtraInfo: []domain.ExtraInfo{
			{Label: "Application deadline", Value: "2026. december 31."},
			{Label: "Bonus", Value: "13. havi fizetés"},
			{Label: "", Value: "rugalmas munkaidő"},
		},
	}
	res := check(a, Input{PageTitle: "Állás", PageText: page})
	c := res.Content
	if strings.Join(c.Requirements, "|") != "• 3+ év Go tapasztalat|PostgreSQL ismerete" || strings.Join(c.NiceToHave, "|") != "Kubernetes" ||
		len(c.Benefits) != 1 || len(c.ExtraInfo) != 1 || c.ExtraInfo[0].Label != "Application deadline" {
		t.Errorf("content %+v", c)
	}
	d := res.Dropped
	if d.Requirements != 1 || d.NiceToHave != 1 || d.ExtraInfo != 1 || d.Total() != 3 || strings.Join(d.Fields, ",") != "location,salary_text" {
		t.Errorf("dropped %+v", d)
	}
	if c.Title != "Backend fejlesztő (Go)" || c.Company != "Minta Zrt." || c.Location != "" || c.SalaryText != "" ||
		c.EmploymentType != "full_time" || c.WorkplaceType != "hybrid" || c.Language != "hu" || res.Confidence != 1 {
		t.Errorf("fields %+v %v", c, res.Confidence)
	}

	bad := check(answer{Confidence: -1, WorkplaceType: s("office"), Language: s("Hungarian")}, Input{PageText: page})
	if bad.Content.WorkplaceType != "" || bad.Content.Language != "" || bad.Confidence != 0 || bad.Content.Requirements == nil {
		t.Errorf("unusable values are left out: %+v", bad)
	}
}

func TestOverPartial(t *testing.T) {
	read := Result{Content: domain.Content{
		Title: "Go Developer", Company: "Acme", Requirements: []string{"Go"}, Language: "en",
		ExtraInfo: []domain.ExtraInfo{{Label: "Team", Value: "Core"}, {Label: "validThrough", Value: "x"}},
	}}
	detected := &domain.Content{
		Title: "Go Developer - Acme | Jobs", Location: "Budapest", Benefits: []string{"Bonus"}, DescriptionText: "Detected text",
		ExtraInfo: []domain.ExtraInfo{{Label: "validThrough", Value: "2026-12-31"}},
	}
	got := OverPartial(read, detected, false, "hu")
	if got.Title != "Go Developer" || got.Company != "Acme" || got.Location != "Budapest" || len(got.Requirements) != 1 ||
		got.Benefits[0] != "Bonus" || got.Language != "en" || len(got.ExtraInfo) != 2 || got.ExtraInfo[0].Value != "2026-12-31" ||
		got.DescriptionText != "Detected text" {
		t.Errorf("heuristic partial %+v", got)
	}
	if got := OverPartial(read, detected, true, "hu"); got.Title != "Go Developer - Acme | Jobs" || got.Company != "Acme" {
		t.Errorf("trusted partial %+v", got)
	}
	none := OverPartial(Result{}, nil, false, "hu")
	if none.Language != "hu" || none.Requirements == nil || none.ExtraInfo == nil {
		t.Errorf("no partial %+v", none)
	}
	if got := OverPartial(Result{}, nil, false, "not a tag"); got.Language != "" {
		t.Errorf("a bad lang attribute: %q", got.Language)
	}
}

func TestOverListing(t *testing.T) {
	l := domain.Listing{Content: domain.Content{
		Title: "Go Developer", Requirements: []string{"Go", "SQL", "Docker"}, Benefits: []string{"Bonus"}, Language: "hu",
	}}
	read := Result{Content: domain.Content{
		Title: "Other", Company: "Acme", Requirements: []string{"Go"}, Benefits: []string{}, Language: "en",
		ExtraInfo: []domain.ExtraInfo{{Label: "Team", Value: "Core"}},
	}}
	got, changed := OverListing(read, l)
	if got.Title != "Go Developer" || got.Company != "Acme" || strings.Join(got.Requirements, ",") != "Go" ||
		got.Benefits[0] != "Bonus" || got.Language != "hu" || len(got.ExtraInfo) != 1 || strings.Join(changed, ",") != "company,requirements,extra_info" {
		t.Errorf("%+v %v", got, changed)
	}
	if _, changed := OverListing(Result{}, l); len(changed) != 0 {
		t.Errorf("an empty reading changes nothing: %v", changed)
	}
}

func TestExtractThroughTheGateway(t *testing.T) {
	fake := aitest.NewFake()
	fake.Script(Task, aitest.Text(`{"title": 1}`), aitest.JSON(map[string]any{
		"is_job_listing": true, "confidence": 0.8, "title": "Backend fejlesztő (Go)", "company": nil, "location": nil,
		"employment_type": nil, "workplace_type": "", "salary_text": nil, "requirements": []string{"PostgreSQL ismerete"},
		"nice_to_have": []string{}, "responsibilities": []string{}, "benefits": []string{}, "extra_info": []any{}, "language": "hu",
	}))
	res, err := Extract(context.Background(), fake, Input{URL: "https://example.com/allas", PageTitle: "Állás", PageText: page, HTMLLang: "hu",
		Partial: &domain.Content{Title: "Detected", Company: "Minta"}})
	if err != nil || res.Content.Title != "Backend fejlesztő (Go)" || len(res.Content.Requirements) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	calls := fake.CallsFor(Task)
	if len(calls) != 2 { // the invalid first answer is asked for once more
		t.Fatalf("%d calls", len(calls))
	}
	msg := calls[0].Messages[len(calls[0].Messages)-1].Text
	for _, want := range []string{"Page address: https://example.com/allas", "Page title: Állás", "Detected title: Detected", "Detected company: Minta", page} {
		if !strings.Contains(msg, want) {
			t.Errorf("the message lacks %q", want)
		}
	}
	if !strings.Contains(calls[0].System, "Never invent anything") {
		t.Error("instructions")
	}

	_, err = Extract(context.Background(), ai.NotConfigured(ai.Options{}), Input{PageText: page})
	var apiErr *apierrors.Error
	if !errors.As(err, &apiErr) || apiErr.Entry.Name != "AI_NOT_CONFIGURED" {
		t.Errorf("not configured: %v", err)
	}
}
