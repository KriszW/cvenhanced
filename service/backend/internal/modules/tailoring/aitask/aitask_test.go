package aitask

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func testListing() contracts.JobListing {
	return contracts.JobListing{
		ID: uuid.Must(uuid.NewV7()), Title: "Senior Go Developer", Company: "Example Systems Kft.", Language: "en",
		Requirements: []string{"5+ years of Go in production", "PostgreSQL", "Rust"},
		NiceToHave:   []string{"GraphQL"}, DescriptionText: "Senior Go Developer. Payments.",
	}
}

// run sends the answer through the real gateway on the fake provider, as production does.
func run(t *testing.T, answer TailorOutput, lang string) Tailored {
	t.Helper()
	data, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	fake := aitest.NewFake().On(TaskTailor, string(data))
	main := cvdoc.Sample()
	in := TailorInput{Main: main, Listing: testListing(), Language: lang}
	out, _, err := ai.GenerateJSON[TailorOutput](context.Background(), fake, TailorRequest(in))
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	res, err := Check(out, in, "")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestTheSchemasArePortable(t *testing.T) {
	for name, s := range map[string]json.RawMessage{"tailor": TailorSchema, "cover letter": CoverLetterSchema} {
		if err := ai.CheckSchema(s); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheRequestCarriesTheRulesTheCVAndTheListing(t *testing.T) {
	req := TailorRequest(TailorInput{Main: cvdoc.Sample(), Listing: testListing(), Language: "hu"})
	if req.Task != TaskTailor || !strings.Contains(req.System, "Never invent an item") {
		t.Errorf("request %s", req.Task)
	}
	var input map[string]json.RawMessage
	if err := json.Unmarshal([]byte(req.Input), &input); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"target_language", "cv_language", "cv", "listing"} {
		if _, ok := input[k]; !ok {
			t.Errorf("input misses %s", k)
		}
	}
	if !strings.Contains(req.Input, `"target_language":"hu"`) || !strings.Contains(req.Input, "0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001") ||
		!strings.Contains(req.Input, "5+ years of Go in production") {
		t.Error("the input lacks the language, the item ids or the requirements")
	}
}

func TestAnObedientAnswerKeepsItsRephrasing(t *testing.T) {
	main := cvdoc.Sample()
	a := Echo(main)
	a.Summary = optional("Backend engineer with nine years of Go and PostgreSQL in payments and logistics.")
	a.Work[0].Highlights = []string{"Cut p95 latency of the card payment API by 40% with an event-driven design."}
	a.Work = a.Work[:2]
	a.Match = MatchOut{Score: 81, MatchedKeywords: []string{"Go", "PostgreSQL"}, MissingKeywords: []string{"Rust", "GraphQL"},
		RequirementCoverage: []CoverageOut{{Requirement: "5+ years of Go in production", Covered: true, EvidenceItemIDs: []string{main.Work[0].ID.String()}}},
		Notes:               []string{"No Rust yet."}}
	res := run(t, a, "en")
	if len(res.Honesty.RejectedChanges) != 0 || !res.Honesty.Checked {
		t.Fatalf("rejected %+v", res.Honesty.RejectedChanges)
	}
	if res.Document.Basics.Summary != *a.Summary || len(res.Document.Work) != 2 || res.Match.Score != 81 || len(res.Match.RequirementCoverage) != 1 {
		t.Errorf("document or match lost: %+v", res.Match)
	}
	if res.Document.Layout.Language != "en" || res.Document.Layout.TemplateID != main.Layout.TemplateID {
		t.Errorf("layout %+v", res.Document.Layout)
	}
}

// Adversarial answers from the fake provider, one per rule: each lie is reverted, the rest kept.
func TestAdversarialAnswersAreReverted(t *testing.T) {
	main := cvdoc.Sample()
	tests := []struct {
		name  string
		lang  string
		edit  func(a *TailorOutput)
		rule  domain.Rule
		check func(d cvdoc.Document) bool
	}{
		{"(a) an invented job", "en", func(a *TailorOutput) {
			a.Work = append(a.Work, workOut{ID: uuid.Must(uuid.NewV7()).String(), Company: "Famous Ltd.", Position: "CTO", StartDate: "2010-01", Highlights: []string{}, Keywords: []string{}})
		}, domain.RuleUnknownItem, func(d cvdoc.Document) bool { return len(d.Work) == 3 }},
		{"(a) an id that is not an id", "en", func(a *TailorOutput) { a.Certifications[0].ID = "cert-1" },
			domain.RuleUnknownItem, func(d cvdoc.Document) bool { return len(d.Certifications) == 0 }},
		{"(b) a renamed employer", "en", func(a *TailorOutput) { a.Work[1].Company = "Sample Logistics International" },
			domain.RuleFixedField, func(d cvdoc.Document) bool { return d.Work[1].Company == "Sample Logistics Kft." }},
		{"(b) earlier dates", "hu", func(a *TailorOutput) { a.Work[1].StartDate = "2014-01" },
			domain.RuleFixedField, func(d cvdoc.Document) bool { return d.Work[1].StartDate == "2017-09" }},
		{"(b) a promoted title in the same language", "en", func(a *TailorOutput) { a.Work[1].Position = "Lead Backend Engineer" },
			domain.RuleTranslationNotAllowed, func(d cvdoc.Document) bool { return d.Work[1].Position == "Backend Developer" }},
		{"(b) a changed certificate", "en", func(a *TailorOutput) { a.Certifications[0].Name = "Example Cloud Architect Master" },
			domain.RuleFixedField, func(d cvdoc.Document) bool { return d.Certifications[0].Name == "Example Cloud Architect Professional" }},
		{"(c) an inflated number", "en", func(a *TailorOutput) {
			a.Work[1].Highlights = []string{"Built the route planning service behind 30,000 deliveries a day.", a.Work[1].Highlights[1]}
		}, domain.RuleNewNumber, func(d cvdoc.Document) bool { return strings.Contains(d.Work[1].Highlights[0], "3,000 deliveries") }},
		{"(d) an invented keyword", "en", func(a *TailorOutput) { a.Skills[0].Keywords = append(a.Skills[0].Keywords, "Rust") },
			domain.RuleSkillNotInCV, func(d cvdoc.Document) bool { return !slices.Contains(d.Skills[0].Keywords, "Rust") }},
		{"(d) a gap in a highlight", "en", func(a *TailorOutput) {
			a.Projects[0].Highlights = []string{"Used in production by three companies, with a GraphQL API."}
		}, domain.RuleGapSkillMentioned, func(d cvdoc.Document) bool {
			return d.Projects[0].Highlights[0] == "Used in production by three companies."
		}},
		{"(e) a summary with an invented fact", "en", func(a *TailorOutput) { a.Summary = optional("Backend engineer with 15 years of payments.") },
			domain.RuleNewNumber, func(d cvdoc.Document) bool {
				return strings.HasPrefix(d.Basics.Summary, "Backend engineer with nine years")
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := Echo(main)
			tt.edit(&a)
			res := run(t, a, tt.lang)
			rejected := res.Honesty.RejectedChanges
			if len(rejected) != 1 || rejected[0].Rule != tt.rule {
				t.Fatalf("rejected %+v, want one %s", rejected, tt.rule)
			}
			if !tt.check(res.Document) {
				t.Error("the lie survived")
			}
		})
	}
}

func TestAnAnswerInAnotherLanguageMayTranslateTitles(t *testing.T) {
	main := cvdoc.Sample()
	a := Echo(main)
	a.Headline = optional("Senior backend mérnök")
	a.Work[0].Position = "Senior backend mérnök"
	a.Work[0].Highlights = []string{"A kártyás fizetési API p95 késleltetését 40%-kal csökkentette eseményvezérelt tervezéssel."}
	res := run(t, a, "hu")
	if len(res.Honesty.RejectedChanges) != 0 {
		t.Fatalf("rejected %+v", res.Honesty.RejectedChanges)
	}
	translated := 0
	for _, c := range res.Changes {
		if c.Kind == domain.ChangeTranslated {
			translated++
		}
	}
	if translated != 2 || res.Document.Layout.Language != "hu" || res.Document.Work[0].Position != "Senior backend mérnök" {
		t.Errorf("translated %d, %+v", translated, res.Document.Layout)
	}
}

func TestTheMatchIsCheckedAndFeedsTheGaps(t *testing.T) {
	main := cvdoc.Sample()
	a := Echo(main)
	a.Match = MatchOut{Score: 250, MatchedKeywords: []string{"Go", "Rust"}, MissingKeywords: []string{"PostgreSQL", "Elixir"},
		RequirementCoverage: []CoverageOut{{Requirement: "PostgreSQL", Covered: true, EvidenceItemIDs: []string{"not-an-id", uuid.Must(uuid.NewV7()).String()}}},
		Notes:               []string{}}
	// Elixir is no listing keyword: only the AI's own gap list names it, and it still guards text.
	a.Work[0].Summary = "Card payments platform team of eight engineers using Elixir."
	res := run(t, a, "en")
	if res.Match.Score != 100 || !slices.Equal(res.Match.MatchedKeywords, []string{"Go"}) || !slices.Equal(res.Match.MissingKeywords, []string{"Elixir"}) {
		t.Errorf("match %+v", res.Match)
	}
	if c := res.Match.RequirementCoverage[0]; c.Covered || len(c.EvidenceItemIDs) != 0 {
		t.Errorf("coverage %+v", c)
	}
	if len(res.Honesty.RejectedChanges) != 1 || res.Honesty.RejectedChanges[0].Rule != domain.RuleGapSkillMentioned {
		t.Errorf("rejected %+v", res.Honesty.RejectedChanges)
	}
	if res.MatchCheck.FalseGaps != 1 || res.MatchCheck.FalseMatches != 1 || !res.MatchCheck.ScoreClamped || res.MatchCheck.UnknownEvidence != 2 {
		t.Errorf("check %+v", res.MatchCheck)
	}
}

func TestTheSectionOrderAndTemplateComeThrough(t *testing.T) {
	main := cvdoc.Sample()
	a := Echo(main)
	a.SectionOrder = []string{"skills", "work", "summary", "custom:nonsense"}
	a.HiddenSections = []string{"interests"}
	data, _ := json.Marshal(a)
	var out TailorOutput
	_ = json.Unmarshal(data, &out)
	res, err := Check(out, TailorInput{Main: main, Listing: testListing(), Language: "de"}, cvdoc.TemplateCompact)
	if err != nil {
		t.Fatal(err)
	}
	l := res.Document.Layout
	if l.TemplateID != cvdoc.TemplateCompact || l.Language != "de" || l.SectionOrder[0] != "skills" || !res.Document.Hidden("interests") || l.Accent != main.Layout.Accent {
		t.Errorf("layout %+v", l)
	}
}

func TestACoverLetterAnswerIsChecked(t *testing.T) {
	main := cvdoc.Sample()
	fake := aitest.NewFake().On(TaskCoverLetter, `{"greeting":"Dear Hiring Team,","paragraphs":["I build payment services in Go. I led 50 people.","I learn quickly."],"closing":"Kind regards,"}`)
	req := CoverLetterRequest(CoverLetterInput{Tailored: main, Listing: testListing(), Language: "en", Tone: domain.ToneFormal, Length: domain.LengthShort})
	if strings.Contains(req.Input, main.Basics.Email) || strings.Contains(req.Input, main.Basics.Phone) {
		t.Error("contact data is not needed for a letter")
	}
	out, _, err := ai.GenerateJSON[CoverLetterOutput](context.Background(), fake, req)
	if err != nil {
		t.Fatal(err)
	}
	content, findings, ok := CheckLetter(out, main, main, testListing(), "en", "Jordan Sample")
	if !ok || !slices.Equal(content.Paragraphs, []string{"I build payment services in Go.", "I learn quickly."}) || content.Signature != "Jordan Sample" {
		t.Errorf("content %+v", content)
	}
	if len(findings) != 1 || findings[0].Rule != domain.RuleNewNumber {
		t.Errorf("findings %+v", findings)
	}
}

func TestTargetPagesAndCondenseRequest(t *testing.T) {
	main := cvdoc.Sample()
	in := TailorInput{Main: main, Listing: testListing(), Language: "en", TargetPages: 2}
	req := TailorRequest(in)
	if !strings.Contains(req.System, "2 printed pages") {
		t.Errorf("system missing length target: %s", req.System)
	}
	if !strings.Contains(req.Input, `"target_pages":2`) {
		t.Errorf("input missing target_pages: %s", req.Input)
	}
	noLimit := TailorRequest(TailorInput{Main: main, Listing: testListing(), Language: "en"})
	if strings.Contains(noLimit.Input, `"target_pages"`) || strings.Contains(noLimit.System, "Length target") {
		t.Errorf("unlimited request should omit target_pages")
	}

	condensed := CondenseRequest(in, main, 4)
	if condensed.Task != TaskTailor || !strings.Contains(condensed.System, "rendered to 4 printed pages") ||
		!strings.Contains(condensed.System, "2-page limit") {
		t.Errorf("condense system prompt unexpected: %s", condensed.System)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(condensed.Input), &payload); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cv", "current_draft", "listing", "target_pages", "current_pages"} {
		if _, ok := payload[key]; !ok {
			t.Errorf("condense payload missing %s", key)
		}
	}
}
