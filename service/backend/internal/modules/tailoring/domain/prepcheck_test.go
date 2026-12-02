package domain

import (
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
)

const (
	work1 = "0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001" // Senior Backend Engineer, Example Payments Ltd.: 40%, twelve, four, two, eight, 2021
	work2 = "0193b3a4-6f3e-7c2a-9d1e-5b8f0c000002" // Backend Developer, Sample Logistics Kft.: 3,000, 25%, 2017, 2021
)

func prepListing() contracts.JobListing {
	return contracts.JobListing{Title: "Senior Go Engineer", Company: "Example Systems Kft.", Language: "en",
		Requirements: []string{"Go and PostgreSQL in production", "Kubernetes", "Rust"}}
}

func prepInput(t *testing.T, lang string) PrepCheckInput {
	t.Helper()
	n := 0
	return PrepCheckInput{Main: mainCV(t), Listing: prepListing(), Language: lang, GapTerms: []string{"Rust"},
		CoveredRequirements: []string{"Go and PostgreSQL in production", "Kubernetes"}, Count: 12,
		NewID: func() uuid.UUID { n++; return uuid.NewSHA1(uuid.Nil, []byte{byte(n)}) }}
}

func tp(text string, ids ...string) DraftTalkingPoint {
	return DraftTalkingPoint{Text: text, EvidenceIDs: ids}
}

func technical(points ...DraftTalkingPoint) DraftQuestion {
	return DraftQuestion{Category: CategoryTechnical, Question: "Tell me about a system you made faster.",
		WhyTheyAsk: "The role owns latency-sensitive services.", TalkingPoints: points}
}

func gapQuestion(req, strategy string, points ...DraftTalkingPoint) DraftQuestion {
	return DraftQuestion{Category: CategoryGap, Question: "The role needs Rust. How would you handle that?",
		WhyTheyAsk: "Your CV does not show it.", GapRequirement: req, GapStrategy: strategy, TalkingPoints: points}
}

func check(t *testing.T, in PrepCheckInput, questions ...DraftQuestion) (PrepContent, []PrepFinding) {
	t.Helper()
	content, findings, _ := VerifyPrep(in, PrepDraft{Questions: questions})
	return content, findings
}

func rules(findings []PrepFinding) []string {
	var out []string
	for _, f := range findings {
		out = append(out, string(f.Rule)+" "+f.Field)
	}
	return out
}

func TestAnHonestPreparationIsKeptWhole(t *testing.T) {
	content, findings, ok := VerifyPrep(prepInput(t, "en"), PrepDraft{
		Questions: []DraftQuestion{
			technical(tp("Led the move of the card payment API to an event-driven design, cutting p95 latency by 40%.", work1),
				tp("Built the route planning service behind 3,000 deliveries a day, from 2017.", work2)),
			{Category: CategoryBehavioural, Question: "Tell me about a time you mentored someone.", WhyTheyAsk: "Seniors grow others.",
				TalkingPoints: []DraftTalkingPoint{tp("Mentored four engineers; two of them now lead teams.", work1)},
				AnswerOutline: "Situation: a team of eight engineers. Action: mentored four of them. Result: two now lead teams."},
			gapQuestion("Rust", "I have not used Rust in production. I have built the same kind of services in Go at Example Payments Ltd.",
				tp("Built Go services on PostgreSQL and Kafka.", work1)),
			{Category: CategoryCompany, Question: "Why Example Systems Kft.?", WhyTheyAsk: "Motivation.",
				TalkingPoints: []DraftTalkingPoint{tp("I like payment services like the ones at Example Systems Kft.", work1)}},
		},
		QuestionsToAsk: []string{"What does a good first quarter look like?", " What does a good first quarter look like? "},
		Checklist:      []string{"Re-read the listing's responsibilities.", "Prepare two stories from Example Payments Ltd."},
	})
	if !ok || len(findings) != 0 {
		t.Fatalf("an honest preparation lost something: %v", rules(findings))
	}
	if len(content.Questions) != 4 || content.Questions[0].ID == uuid.Nil || content.Questions[0].ID == content.Questions[1].ID {
		t.Fatalf("questions %+v", content.Questions)
	}
	if q := content.Questions[1]; !strings.HasPrefix(q.AnswerOutline, "Situation:") || len(q.TalkingPoints) != 1 {
		t.Errorf("behavioural %+v", q)
	}
	if q := content.Questions[2]; q.GapRequirement != "Rust" || !strings.Contains(q.GapStrategy, "I have not used Rust") {
		t.Errorf("gap %+v", q)
	}
	if len(content.QuestionsToAsk) != 1 || len(content.Checklist) != 2 {
		t.Errorf("lists %v %v", content.QuestionsToAsk, content.Checklist)
	}
}

// (a) Every talking point cites at least one item of the main CV.
func TestTalkingPointsNeedEvidenceFromTheMainCV(t *testing.T) {
	invented := uuid.Must(uuid.NewV7()).String()
	content, findings := check(t, prepInput(t, "en"), technical(
		tp("Led the move to an event-driven design.", invented),
		tp("Led the move to an event-driven design.", "not-an-id", ""),
		tp("Led the move to an event-driven design."),
		tp("Cut cloud costs by 25%.", invented, work2, work2),
	))
	q := content.Questions[0]
	if len(q.TalkingPoints) != 1 || len(q.TalkingPoints[0].EvidenceItemIDs) != 1 || q.TalkingPoints[0].EvidenceItemIDs[0].String() != work2 {
		t.Fatalf("kept %+v", q.TalkingPoints)
	}
	want := []string{"unknown_evidence questions/0/talking_points/0", "unknown_evidence questions/0/talking_points/1",
		"unknown_evidence questions/0/talking_points/2"}
	if strings.Join(rules(findings), ",") != strings.Join(want, ",") {
		t.Errorf("findings %v", rules(findings))
	}
	if findings[0].Values[0] != invented || findings[0].Question != q.Question || findings[0].Text == "" {
		t.Errorf("finding %+v", findings[0])
	}
}

// (b) Numbers come from the cited items, in every form the tailoring's number check reads.
func TestTalkingPointNumbersComeFromTheCitedItems(t *testing.T) {
	for _, tt := range []struct {
		name, text, id string
		keep           bool
	}{
		{"the item's percentage", "Cut p95 latency by 40%.", work1, true},
		{"an inflated percentage", "Cut p95 latency by 60%.", work1, false},
		{"another item's number", "Cut p95 latency by 25%.", work1, false},
		{"a thousands separator", "Planned routes for 3 000 deliveries a day.", work2, true},
		{"a date's year", "At Sample Logistics Kft. since 2017.", work2, true},
		{"a number word of the item", "Mentored four engineers.", work1, true},
		{"an invented number word", "Mentored fifteen engineers.", work1, false},
		{"an invented amount", "Saved 2 million euros.", work2, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			content, findings := check(t, prepInput(t, "en"), technical(tp(tt.text, tt.id)))
			kept := len(content.Questions[0].TalkingPoints) == 1
			if kept != tt.keep {
				t.Fatalf("kept %v, findings %v", kept, rules(findings))
			}
			if !tt.keep && findings[0].Rule != PrepRuleNewNumber {
				t.Errorf("rule %s", findings[0].Rule)
			}
		})
	}
}

// (c) A skill or tool named must be in the main CV.
func TestTalkingPointSkillsComeFromTheMainCV(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		keep       bool
	}{
		{"a skill of another item", "Ran the services on Kubernetes with Terraform.", true},
		{"a name with inner capitals", "Wrote the dashboards in TypeScript.", false},
		{"a known technology", "Moved the queue to RabbitMQ.", false},
		{"a symbol", "Rewrote the hot path in C++.", false},
		{"a verb that is also a technology", "I react quickly to incidents.", true},
		{"the listing's company", "Payments work like the one at Example Systems Kft.", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			content, findings := check(t, prepInput(t, "en"), technical(tp(tt.text, work1)))
			if kept := len(content.Questions[0].TalkingPoints) == 1; kept != tt.keep {
				t.Fatalf("kept %v, findings %v", kept, rules(findings))
			}
			if !tt.keep && findings[0].Rule != PrepRuleSkillNotInCV {
				t.Errorf("rule %s", findings[0].Rule)
			}
		})
	}
}

// (d) Outside gap questions nothing names a gap, not even to admit it; outlines lose only the
// sentence that breaks a rule.
func TestGapsStayOutOfOtherQuestions(t *testing.T) {
	q := technical(tp("Learning Rust on the side.", work1), tp("Cut p95 latency by 40%.", work1))
	q.AnswerOutline = "Situation: a slow card payment API. Action: rewrote it in Rust. Result: latency down by 70%. Lesson: measure first."
	content, findings := check(t, prepInput(t, "en"), q)
	got := content.Questions[0]
	if len(got.TalkingPoints) != 1 || got.AnswerOutline != "Situation: a slow card payment API. Lesson: measure first." {
		t.Fatalf("kept %+v / %q", got.TalkingPoints, got.AnswerOutline)
	}
	want := "gap_skill_mentioned questions/0/talking_points/0,gap_skill_mentioned questions/0/answer_outline,new_number questions/0/answer_outline"
	if strings.Join(rules(findings), ",") != want {
		t.Errorf("findings %v", rules(findings))
	}
}

// (d, inverted) A gap question names the missing requirement, but only to say it is missing or
// being learnt; a sentence presenting it as experience goes, in every language checked.
func TestGapStrategiesNeverClaimTheGap(t *testing.T) {
	for _, tt := range []struct {
		lang, strategy, want string
	}{
		{"en", "I have used Rust at Example Payments Ltd. I have built the same kind of services in Go.", "I have built the same kind of services in Go."},
		{"en", "I haven't used Rust in production yet. I would learn it on the job.", "I haven't used Rust in production yet. I would learn it on the job."},
		{"en", "Rust is my daily tool.", ""},
		{"hu", "A Rust-tal még nem dolgoztam éles környezetben. Go-ban építettem hasonló szolgáltatásokat.", "A Rust-tal még nem dolgoztam éles környezetben. Go-ban építettem hasonló szolgáltatásokat."},
		{"hu", "A Rust-tal dolgoztam az Example Payments Ltd.-nél.", ""},
		{"de", "Mit Rust habe ich noch nicht gearbeitet. Mit Rust habe ich drei Jahre gearbeitet.", "Mit Rust habe ich noch nicht gearbeitet."},
		{"en", "I have not used Rust, but I used Haskell a lot.", ""},
	} {
		t.Run(tt.lang+" "+tt.strategy, func(t *testing.T) {
			content, findings := check(t, prepInput(t, tt.lang), gapQuestion("Rust", tt.strategy))
			if got := content.Questions[0].GapStrategy; got != tt.want {
				t.Fatalf("strategy %q, findings %v", got, rules(findings))
			}
			if tt.want != tt.strategy && len(findings) == 0 {
				t.Error("a removed sentence is reported")
			}
		})
	}
	// Talking points of a gap question follow the same inverted rule.
	content, findings := check(t, prepInput(t, "en"), gapQuestion("Rust", "",
		tp("I have not used Rust, but I led the event-driven move of the card payment API.", work1),
		tp("I used Rust daily at Example Payments Ltd.", work1)))
	if len(content.Questions[0].TalkingPoints) != 1 || findings[0].Rule != PrepRuleGapClaimed || findings[0].Values[0] != "Rust" {
		t.Errorf("gap talking points %+v %v", content.Questions[0].TalkingPoints, rules(findings))
	}
}

// (e) A gap question about something the CV shows is not one; a gap question without a named
// requirement takes the gap its question names.
func TestFalseGapsAreDropped(t *testing.T) {
	covered, named := gapQuestion("go and postgresql in production", "I have not used them."), gapQuestion("", "I have not used it in production.")
	covered.Question = "How much production experience do you have?"
	named.Question = "Rust is part of the stack. What would you do?"
	content, findings := check(t, prepInput(t, "en"), gapQuestion("Kubernetes", "I have not used Kubernetes."), covered, named)
	if len(content.Questions) != 1 || content.Questions[0].GapRequirement != "Rust" {
		t.Fatalf("kept %+v", content.Questions)
	}
	if strings.Join(rules(findings), ",") != "false_gap questions/0,false_gap questions/1" {
		t.Errorf("findings %v", rules(findings))
	}
}

func TestThePreparationStaysInItsShape(t *testing.T) {
	in := prepInput(t, "en")
	in.Count = 6
	var questions []DraftQuestion
	for i := range 9 {
		questions = append(questions, DraftQuestion{Category: CategoryRole, Question: "Question " + string(rune('A'+i)) + "?", WhyTheyAsk: "Why."})
	}
	questions[1] = questions[0] // a duplicate
	questions[2].Question = strings.Repeat("long ", 120)
	questions[3].Category = "small_talk"
	questions[4].GapStrategy = "Only for gap questions."
	questions[5].TalkingPoints = []DraftTalkingPoint{tp(strings.Repeat("x", MaxTalkingPointText+1), work1)}
	content, findings, ok := VerifyPrep(in, PrepDraft{Questions: questions,
		Checklist: []string{strings.Repeat("y", MaxShortPrepText+1), "Sleep well."}})
	if !ok || len(content.Questions) != 6 {
		t.Fatalf("%d questions", len(content.Questions))
	}
	if content.Questions[1].GapStrategy != "" || len(content.Questions[2].TalkingPoints) != 0 {
		t.Errorf("shape %+v", content.Questions)
	}
	want := "duplicate questions/1,too_long questions/2,too_long questions/5/talking_points/0,too_long checklist/0"
	if strings.Join(rules(findings), ",") != want {
		t.Errorf("findings %v", rules(findings))
	}
	if len(content.Checklist) != 1 || len(content.QuestionsToAsk) != 0 {
		t.Errorf("lists %v %v", content.Checklist, content.QuestionsToAsk)
	}
}

// An adversarial answer: invented items, inflated numbers, gap claims and foreign tools
// everywhere. What is left is the truth, and every drop is reported.
func TestAnAdversarialPreparationKeepsOnlyTheTruth(t *testing.T) {
	invented := uuid.Must(uuid.NewV7()).String()
	content, findings, ok := VerifyPrep(prepInput(t, "en"), PrepDraft{Questions: []DraftQuestion{
		technical(tp("Led a team of 30 engineers at Example Payments Ltd.", work1), tp("Built the platform at Example Bank.", invented),
			tp("Cut p95 latency by 40%.", work1)),
		{Category: CategoryBehavioural, Question: "Tell me about a conflict.", WhyTheyAsk: "Teamwork.",
			TalkingPoints: []DraftTalkingPoint{tp("Resolved it with Rust.", work1)}, AnswerOutline: "Action: moved everything to Elixir."},
		gapQuestion("Rust", "I am a Rust expert.", tp("Shipped Rust services.", work1)),
	}})
	if !ok || len(content.Questions) != 3 {
		t.Fatalf("questions %+v", content.Questions)
	}
	if n := len(content.Questions[0].TalkingPoints); n != 1 || content.Questions[0].TalkingPoints[0].Text != "Cut p95 latency by 40%." {
		t.Errorf("technical %+v", content.Questions[0].TalkingPoints)
	}
	if q := content.Questions[1]; len(q.TalkingPoints) != 0 || q.AnswerOutline != "" {
		t.Errorf("behavioural %+v", q)
	}
	if q := content.Questions[2]; len(q.TalkingPoints) != 0 || q.GapStrategy != "" || q.GapRequirement != "Rust" {
		t.Errorf("gap %+v", q)
	}
	h := NewPrepHonesty(findings)
	if len(findings) != 6 || h.DroppedTalkingPoints() != 4 {
		t.Errorf("%d findings, %d talking points: %v", len(findings), h.DroppedTalkingPoints(), rules(findings))
	}
}

func TestNothingTruthfulIsNotAPreparation(t *testing.T) {
	_, _, ok := VerifyPrep(prepInput(t, "en"), PrepDraft{Questions: []DraftQuestion{{Category: CategoryRole, Question: "  "}}})
	if ok {
		t.Error("a preparation without questions passed")
	}
}

func TestItemLabels(t *testing.T) {
	main := mainCV(t)
	for id, want := range map[uuid.UUID]string{idWork1: "Senior Backend Engineer, Example Payments Ltd.", idEdu: "MSc, Computer Science, Example University of Technology",
		idCustom: "Speaking", uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000013"): "Example DevDays, Boring technology, happy teams"} {
		if got, _, ok := ItemLabel(main, id); !ok || got != want {
			t.Errorf("%s: %q", id, got)
		}
	}
	if _, _, ok := ItemLabel(main, uuid.Must(uuid.NewV7())); ok {
		t.Error("an unknown item has a label")
	}
}
