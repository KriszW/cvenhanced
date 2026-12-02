package domain

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func TestExtractNumbers(t *testing.T) {
	tests := []struct {
		text, lang string
		want       []string
	}{
		{"Cut p95 latency by 40%.", "en", []string{"p95", "40"}},
		{"3,000 deliveries; 1,234,567 rows; 1.5 days", "en", []string{"3000", "1234567", "1.5"}},
		{"3 000 kiszállítás, 1,5 nap, 3.000 sor", "hu", []string{"3000", "1.5", "3000"}},
		{"3.000 Lieferungen, 1,5 Tage", "de", []string{"3000", "1.5"}},
		{"EUR 250,000.50 and 1.250.000,75", "en", []string{"250000.5", "1250000.75"}},
		{"2017–2021, March 2021", "en", []string{"2017", "2021", "2021"}},
		{"the 1st and the 22nd", "en", []string{"1", "22"}},
		{"IPv6, S3, K8s and Java 17", "en", []string{"ipv6", "s3", "k8s", "17"}},
		{"nine years, twelve services, ten teams", "en", []string{"9", "12", "10"}},
		{"one of the best", "en", nil},
		{"kilenc év, négy mérnök, egy csapat", "hu", []string{"9", "4"}},
		{"neun Jahre, ein Team", "de", []string{"9"}},
		{"007 and 2.50", "en", []string{"7", "2.5"}},
		{"1,2,3", "en", []string{"1", "2", "3"}},
		{"no numbers here", "en", nil},
	}
	for _, tt := range tests {
		if got := ExtractNumbers(tt.text, tt.lang); !slices.Equal(got, tt.want) {
			t.Errorf("ExtractNumbers(%q, %s) = %q, want %q", tt.text, tt.lang, got, tt.want)
		}
	}
}

func TestANumberSetReadsWordsInTheSource(t *testing.T) {
	s := NumbersOf("en", "Mentored one engineer for nine months.")
	if missing := s.Missing("Mentored 1 engineer for 9 months.", "en"); len(missing) != 0 {
		t.Errorf("missing %v", missing)
	}
	if missing := s.Missing("Mentored 2 engineers for 10 months.", "en"); !slices.Equal(missing, []string{"2", "10"}) {
		t.Errorf("missing %v", missing)
	}
}

func TestTokensAndCorpus(t *testing.T) {
	if got := Tokens("Event-driven design with Node.js, C++, C# and .NET; Árvíztűrő."); !slices.Equal(got,
		[]string{"event", "driven", "design", "with", "node.js", "c++", "c#", "and", "net", "arvizturo"}) {
		t.Errorf("tokens %q", got)
	}
	c := NewCorpus("Led the move to an event-driven design.", "PostgreSQL")
	for phrase, want := range map[string]bool{
		"event driven design": true, "Event-Driven": true, "postgresql": true, "driven design postgresql": false,
		"design": true, "desig": false, "": false,
	} {
		if got := c.HasPhrase(phrase); got != want {
			t.Errorf("HasPhrase(%q) = %v", phrase, got)
		}
	}
	if !c.HasAllWords("design the move") || c.HasAllWords("design rust") {
		t.Error("HasAllWords")
	}
}

// The job and the requests fold text at the same time: folding must be safe for concurrent use.
func TestFoldIsSafeForConcurrentUse(t *testing.T) {
	texts := map[string]string{"Árvíztűrő tükörfúrógép": "arvizturo tukorfurogep", "Größe, Übung": "große, ubung", "ﬁle №5": "file no5", "Plain ASCII": "plain ascii"}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 500 {
				for in, want := range texts {
					if got := Fold(in); got != want {
						t.Errorf("Fold(%q) = %q, want %q", in, got, want)
						return
					}
				}
			}
		})
	}
	wg.Wait()
}

func listing() contracts.JobListing {
	return contracts.JobListing{
		ID: uuid.Must(uuid.NewV7()), Title: "Senior Go Developer", Company: "Example Systems Kft.", Language: "en",
		Requirements: []string{
			"5+ years of Go in production",
			"PostgreSQL",
			"Experience with Kubernetes and Terraform",
			"Strong knowledge of event-driven design with Kafka",
			"Experience with CI/CD pipelines and AWS",
			"Rust",
			"A driving licence",
		},
		NiceToHave:      []string{"GraphQL", "Experience with Google Cloud Platform"},
		DescriptionText: "Senior Go Developer at Example Systems Kft. We build payment services.",
	}
}

func TestListingKeywords(t *testing.T) {
	got := ListingKeywords(listing())
	want := []string{"Go", "PostgreSQL", "Kubernetes", "Terraform", "Kafka", "CI/CD", "AWS", "Rust", "GraphQL", "Google Cloud Platform"}
	if !slices.Equal(got, want) {
		t.Errorf("keywords %q, want %q", got, want)
	}
	de := contracts.JobListing{Language: "de", Requirements: []string{"Erfahrung mit Kubernetes und Docker", "Sehr gute Kenntnisse in PostgreSQL"}}
	if got := ListingKeywords(de); !slices.Equal(got, []string{"Kubernetes", "Docker", "PostgreSQL"}) {
		t.Errorf("de keywords %q", got)
	}
	none := contracts.JobListing{DescriptionText: "We need someone with Python.\nAnd SQL."}
	if got := ListingKeywords(none); !slices.Equal(got, []string{"Python", "SQL"}) {
		t.Errorf("description keywords %q", got)
	}
}

func TestMatchKeywords(t *testing.T) {
	cv := NewCorpus(DocumentTexts(cvdoc.Sample())...)
	m := MatchKeywords(ListingKeywords(listing()), cv)
	if !slices.Equal(m.Matched, []string{"Go", "PostgreSQL", "Kubernetes", "Terraform", "Kafka", "AWS"}) ||
		!slices.Equal(m.Missing, []string{"CI/CD", "Rust", "GraphQL", "Google Cloud Platform"}) || m.Score != 60 {
		t.Errorf("match %+v", m)
	}
	if empty := MatchKeywords(nil, cv); empty.Score != 0 || empty.Matched == nil || empty.Missing == nil {
		t.Errorf("no keywords %+v", empty)
	}
}

func TestSanitiseMatch(t *testing.T) {
	main := cvdoc.Sample()
	unknown := uuid.Must(uuid.NewV7())
	in := Match{
		Score:           140,
		MatchedKeywords: []string{"Go", "Rust", "go", "Kafka"},
		MissingKeywords: []string{"PostgreSQL", "GraphQL", "graphql", "Rust"},
		RequirementCoverage: []Coverage{
			{Requirement: "5+ years of Go in production", Covered: true, EvidenceItemIDs: []uuid.UUID{idWork1, unknown, idWork1}},
			{Requirement: "Rust", Covered: true, EvidenceItemIDs: []uuid.UUID{unknown}},
			{Requirement: "Ten years of Haskell", Covered: false, EvidenceItemIDs: []uuid.UUID{}},
			{Requirement: "PostgreSQL", Covered: true, EvidenceItemIDs: []uuid.UUID{idProject, idSkill1}},
		},
		Notes: []string{"  Strong payments background.  ", ""},
	}
	out, check := SanitiseMatch(in, main, listing())
	if out.Score != 100 || !check.ScoreClamped {
		t.Errorf("score %d", out.Score)
	}
	if !slices.Equal(out.MatchedKeywords, []string{"Go", "Kafka"}) || check.FalseMatches != 1 {
		t.Errorf("matched %q (%d false)", out.MatchedKeywords, check.FalseMatches)
	}
	if !slices.Equal(out.MissingKeywords, []string{"GraphQL", "Rust"}) || check.FalseGaps != 1 {
		t.Errorf("missing %q (%d false gaps)", out.MissingKeywords, check.FalseGaps)
	}
	if len(out.RequirementCoverage) != 3 || check.InventedRequires != 1 || check.UnknownEvidence != 2 {
		t.Fatalf("coverage %+v, check %+v", out.RequirementCoverage, check)
	}
	if c := out.RequirementCoverage[0]; !c.Covered || !slices.Equal(c.EvidenceItemIDs, []uuid.UUID{idWork1}) {
		t.Errorf("covered with evidence %+v", c)
	}
	if c := out.RequirementCoverage[1]; c.Covered || len(c.EvidenceItemIDs) != 0 {
		t.Errorf("covered without evidence must not stay covered: %+v", c)
	}
	if !slices.Equal(out.Notes, []string{"Strong payments background."}) {
		t.Errorf("notes %q", out.Notes)
	}
	low, _ := SanitiseMatch(Match{Score: -5}, main, listing())
	if low.Score != 0 || low.MatchedKeywords == nil || low.RequirementCoverage == nil || low.Notes == nil {
		t.Errorf("low %+v", low)
	}
	if got := GapTerms([]string{"Rust", "CI/CD"}, &Match{MissingKeywords: []string{"rust", "GraphQL"}}); !slices.Equal(got, []string{"Rust", "CI/CD", "GraphQL"}) {
		t.Errorf("gap terms %q", got)
	}
}

func TestVerifyLetter(t *testing.T) {
	main := cvdoc.Sample()
	tailored := cvdoc.Sample()
	in := LetterInput{
		Main: main, Tailored: tailored, Language: "en", GapTerms: []string{"Rust", "Kafka"},
		Content: LetterContent{
			Greeting: "Dear Hiring Team,",
			Paragraphs: []string{
				"I have built payment services in Go for nine years. I cut p95 latency by 40%. I also led 30 engineers.",
				"I am fluent in Rust.",
				"I would be glad to talk.",
			},
			Closing:   "Best regards from 2026,",
			Signature: "Jordan Sample",
		},
	}
	out, findings, ok := VerifyLetter(in)
	if !ok {
		t.Fatal("letter refused")
	}
	if !slices.Equal(out.Paragraphs, []string{"I have built payment services in Go for nine years. I cut p95 latency by 40%.", "I would be glad to talk."}) {
		t.Errorf("paragraphs %q", out.Paragraphs)
	}
	if out.Greeting != "Dear Hiring Team," || out.Closing != "" || out.Signature != "Jordan Sample" {
		t.Errorf("lines %+v", out)
	}
	rules := map[Rule]int{}
	for _, f := range findings {
		rules[f.Rule]++
		if f.Section != "cover_letter" {
			t.Errorf("section %s", f.Section)
		}
	}
	if rules[RuleNewNumber] != 2 || rules[RuleGapSkillMentioned] != 1 || len(findings) != 3 {
		t.Errorf("findings %+v", findings)
	}

	_, _, ok = VerifyLetter(LetterInput{Main: main, Tailored: tailored, Language: "en", GapTerms: []string{"Rust"},
		Content: LetterContent{Paragraphs: []string{"I have 20 years of Rust."}}})
	if ok {
		t.Error("a letter with nothing truthful is refused")
	}
}

func TestVerifyLetterRemovesGapSkills(t *testing.T) {
	main := cvdoc.Sample()
	out, findings, ok := VerifyLetter(LetterInput{Main: main, Tailored: main, Language: "en", GapTerms: []string{"Rust", "GraphQL"},
		Content: LetterContent{Paragraphs: []string{"I write Go and Rust daily. I enjoy calm teams!"}}})
	if !ok || !slices.Equal(out.Paragraphs, []string{"I enjoy calm teams!"}) || len(findings) != 1 || findings[0].Rule != RuleGapSkillMentioned {
		t.Errorf("out %q, findings %+v", out.Paragraphs, findings)
	}
}

func TestSentences(t *testing.T) {
	got := Sentences(`First one. Second "quoted." Third? Version 3.5 is fine! Last`)
	want := []string{"First one. ", `Second "quoted." `, "Third? ", "Version 3.5 is fine! ", "Last"}
	if !slices.Equal(got, want) {
		t.Errorf("sentences %q", got)
	}
}

func TestExportFilename(t *testing.T) {
	tests := []struct {
		name, company, title, suffix, ext, want string
	}{
		{"Jordan Sample", "Example Systems Kft.", "Senior Go Developer", "", "pdf", "Jordan Sample - Example Systems Kft - Senior Go Developer.pdf"},
		{"Jordan Sample", "A/B: Testing <Co>", "Dev ops?*", "", "docx", "Jordan Sample - A B Testing Co - Dev ops.docx"},
		{"Kovács Péter", "Példa Zrt.", "Fejlesztő", "Motivációs levél", "pdf", "Kovács Péter - Példa Zrt - Fejlesztő - Motivációs levél.pdf"},
		{"", "", "", "", "pdf", "CV.pdf"},
		{"Jordan", "", "Go\x00Dev", "", "pdf", "Jordan - Go Dev.pdf"},
		{"Jordan", "Co", "..", "", "pdf", "Jordan - Co.pdf"},
	}
	for _, tt := range tests {
		if got := ExportFilename(tt.name, tt.company, tt.title, tt.suffix, tt.ext); got != tt.want {
			t.Errorf("ExportFilename(%q, %q, %q) = %q, want %q", tt.name, tt.company, tt.title, got, tt.want)
		}
	}
	long := ExportFilename("Jordan", "Co", strings.Repeat("Engineer ", 30), "", "pdf")
	if len([]rune(long)) > 100 || !strings.HasPrefix(long, "Jordan - Co - Engineer Engineer") || !strings.HasSuffix(long, "r.pdf") {
		t.Errorf("long title %q", long)
	}
}
