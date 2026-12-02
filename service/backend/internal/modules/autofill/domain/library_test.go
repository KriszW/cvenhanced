package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func TestQuestionKeys(t *testing.T) {
	for _, pair := range [][2]string{
		{"Why do you want to work at Acme?", "Why do you want to work for Acme"},
		{"How did you hear about us?", "How did you hear about us"},
		{"Miért szeretnél nálunk dolgozni?", "miert szeretnel nalunk dolgozni"},
		{"Warum möchten Sie bei uns arbeiten?", "Warum mochten Sie bei uns arbeiten"},
	} {
		if QuestionKey(pair[0]) != QuestionKey(pair[1]) {
			t.Errorf("%q and %q have different keys: %q %q", pair[0], pair[1], QuestionKey(pair[0]), QuestionKey(pair[1]))
		}
	}
	if QuestionKey("Why?") != "why" {
		t.Errorf("a question of stop words keeps its words: %q", QuestionKey("Why?"))
	}
}

func TestSimilarity(t *testing.T) {
	tests := []struct {
		a, b     string
		min, max float64
	}{
		{"How did you hear about us?", "How did you hear about this job?", MatchSimilarity, 1},
		{"Why do you want to work at Acme?", "Why do you want to work for Acme?", 1, 1},
		{"Why do you want to work at Acme?", "Why do you want to join Acme?", MatchSimilarity, SureSimilarity},
		// Names must be the same: an answer about one company or one tool is not reused for another.
		{"Why do you want to work at Acme?", "Why do you want to work at Globex?", 0, 0},
		{"Why do you want to work at Acme?", "Why do you want to work here?", 0, 0},
		{"Describe your experience with Kubernetes", "Describe your experience with Terraform", 0, 0},
		{"What are your salary expectations?", "Describe a difficult project", 0, 0.3},
		{"", "How did you hear about us?", 0, 0},
	}
	for _, tt := range tests {
		if got := Similarity(tt.a, tt.b); got < tt.min || got > tt.max {
			t.Errorf("Similarity(%q, %q) = %.2f, want %.2f..%.2f", tt.a, tt.b, got, tt.min, tt.max)
		}
	}
}

func TestBestAnswer(t *testing.T) {
	mk := func(q, a, lang string) Answer {
		return Answer{ID: uuid.Must(uuid.NewV7()), Question: q, QuestionKey: QuestionKey(q), Answer: a, Language: lang}
	}
	answers := []Answer{
		mk("How did you hear about us?", "From a former colleague.", "en"),
		mk("Honnan hallottál rólunk?", "Egy volt kollégától.", "hu"),
		mk("Why do you want to work at Acme?", "Acme builds payment tools.", ""),
	}
	byKey := IndexAnswers(answers)
	m, ok := BestAnswer("How did you hear about us", "en", answers, byKey)
	if !ok || m.Similarity != 1 || m.Answer.Answer != "From a former colleague." {
		t.Errorf("exact key %+v %v", m, ok)
	}
	m, ok = BestAnswer("How did you first hear about this opening?", "en", answers, byKey)
	if !ok || m.Answer.Language != "en" || m.Similarity >= SureSimilarity {
		t.Errorf("similar %+v %v", m, ok)
	}
	if _, ok := BestAnswer("How did you hear about us?", "de", answers[:1], IndexAnswers(answers[:1])); ok {
		t.Error("an English answer is not used on a German form")
	}
	if m, ok := BestAnswer("Honnan hallottál rólunk?", "hu", answers, byKey); !ok || m.Answer.Language != "hu" {
		t.Errorf("hungarian %+v %v", m, ok)
	}
	if _, ok := BestAnswer("Why do you want to work at Globex?", "en", answers, byKey); ok {
		t.Error("another company's answer is not reused")
	}
	if _, ok := BestAnswer("Describe a time you failed", "en", answers, byKey); ok {
		t.Error("an unrelated question has no answer")
	}
}

func TestLearnDecision(t *testing.T) {
	tests := []struct {
		question, answer string
		t                FieldType
		want             LearnOutcome
	}{
		{"Why do you want to work here?", "Because…", TypeTextarea, LearnKeep},
		{"How did you hear about us?", "A friend", TypeSelect, LearnKeep},
		{"Years of experience with Go", "6", TypeNumber, LearnKeep},
		{"Citizenship", "Hungarian", TypeText, LearnKeep},
		{"Gender", "Female", TypeSelect, LearnDropSensitive},
		{"Are you a protected veteran?", "No", TypeRadio, LearnDropSensitive},
		{"Date of birth", "1990-01-01", TypeDate, LearnDropSensitive},
		{"Születési dátum", "1990.01.01.", TypeText, LearnDropSensitive},
		{"Familienstand", "ledig", TypeText, LearnDropSensitive},
		{"First name", "Alex", TypeText, LearnDropProfile},
		{"Email", "alex@example.com", TypeEmail, LearnDropProfile},
		{"Years of experience", "10", TypeNumber, LearnDropProfile},
		{"LinkedIn profile", "https://www.linkedin.com/in/x", TypeURL, LearnDropProfile},
		{"Why do you want to work here?", "  ", TypeTextarea, LearnDropEmpty},
		{"?", "Yes", TypeText, LearnDropEmpty},
	}
	for _, tt := range tests {
		if got := LearnDecision(tt.question, tt.answer, tt.t); got != tt.want {
			t.Errorf("LearnDecision(%q) = %s, want %s", tt.question, got, tt.want)
		}
	}
}

func TestNormaliseAnswerInput(t *testing.T) {
	in := AnswerInput{Question: "  How did you hear about us? ", Answer: " A friend ", Tags: []string{" general ", "General", "", "x"}}
	if errs := NormaliseAnswerInput(&in); len(errs) != 0 {
		t.Fatal(errs)
	}
	if in.Question != "How did you hear about us?" || in.Answer != "A friend" || strings.Join(in.Tags, ",") != "general,x" {
		t.Errorf("%+v", in)
	}
	bad := AnswerInput{Question: " ", Answer: strings.Repeat("a", MaxAnswerChars+1), Tags: []string{strings.Repeat("t", 51)}}
	errs := NormaliseAnswerInput(&bad)
	if len(errs) != 3 || errs[0].Field != "/question" || errs[1].Field != "/answer" || errs[2].Field != "/tags/0" {
		t.Errorf("%+v", errs)
	}
	if errs := NormaliseAnswerInput(&AnswerInput{Question: "?!", Answer: "x"}); len(errs) != 1 || errs[0].Reason != "has no words" {
		t.Errorf("%+v", errs)
	}
}

// An AI draft keeps only what the CV, the profile and the listing back, sentence by sentence.
func TestDraftCheck(t *testing.T) {
	cv := cvdoc.Sample()
	listing := &contracts.JobListing{Title: "Senior Go Developer", Company: "Acme", Requirements: []string{
		"5+ years of Go", "Experience with Rust and GraphQL", "PostgreSQL"}, NiceToHave: []string{"Node.js", "AWS"}}
	check := NewDraftCheck(&cv, listing, testProfile(), time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC))
	tests := []struct {
		name, draft, kept string
		removed           int
	}{
		{"backed", "I led the move of the card payment API to an event-driven design. I mentored four engineers.",
			"I led the move of the card payment API to an event-driven design. I mentored four engineers.", 0},
		{"cv numbers", "I cut p95 latency by 40% and built a service behind 3,000 deliveries a day.",
			"I cut p95 latency by 40% and built a service behind 3,000 deliveries a day.", 0},
		{"computed years", "I have 10 years of experience building backend services.", "I have 10 years of experience building backend services.", 0},
		{"summary number word", "I have nine years of building payment services.", "I have nine years of building payment services.", 0},
		{"listing numbers", "Your listing asks for 5+ years of Go, which I have.", "Your listing asks for 5+ years of Go, which I have.", 0},
		{"year range", "Between 2017 - 2021 I built route planning.", "Between 2017 - 2021 I built route planning.", 0},
		{"inflated number", "I cut latency by 60%. I like calm teams.", "I like calm teams.", 1},
		{"invented amount", "I saved the company €2M a year.", "", 1},
		{"number word", "I mentored seven engineers. I like Go.", "I like Go.", 1},
		{"foreign email", "Write to me at someone@else.example.org.", "", 1},
		{"own email", "Write to me at alex@example.com.", "Write to me at alex@example.com.", 0},
		{"foreign url", "See https://evil.example.net/me for more.", "", 1},
		{"own url", "See https://github.com/alex-example for my code.", "See https://github.com/alex-example for my code.", 0},
		{"foreign phone", "Call me on +44 20 7946 0000.", "", 1},
		{"gap skill", "I have shipped Rust services. I write Go every day.", "I write Go every day.", 1},
		{"gap symbol term", "I know Node.js well. I know PostgreSQL well.", "I know PostgreSQL well.", 1},
		{"cv term not a gap", "I run services on AWS.", "I run services on AWS.", 0},
		{"lines", "First line.\nSecond line with 99 problems.\nThird line.", "First line.\nThird line.", 1},
	}
	for _, tt := range tests {
		kept, removed := check.Check(tt.draft)
		if kept != tt.kept || removed != tt.removed {
			t.Errorf("%s: kept %q removed %d; want %q %d", tt.name, kept, removed, tt.kept, tt.removed)
		}
	}
}

func TestShorten(t *testing.T) {
	text := "First sentence here. Second sentence is longer than the rest."
	if got, ok := Shorten(text, 30); !ok || got != "First sentence here." {
		t.Errorf("%q %v", got, ok)
	}
	if got, ok := Shorten("one two three four", 9); !ok || got != "one two" {
		t.Errorf("%q %v", got, ok)
	}
	if _, ok := Shorten("abcdefghijkl", 5); ok {
		t.Error("nothing fits")
	}
	if got, _ := Shorten(text, 0); got != text {
		t.Error("no limit")
	}
}

func TestSummaryCountsFills(t *testing.T) {
	p := Plan{Fills: []Fill{
		{Action: ActionSet, Source: SourceProfile}, {Action: ActionSelect, Source: SourceCV, NeedsReview: true},
		{Action: ActionSkip, Source: SourceNone, Sensitive: true, NeedsReview: true}, {Action: ActionSet, Source: SourceAIDraft, NeedsReview: true},
	}}
	s := p.Summary()
	if s.Fields != 4 || s.Filled != 3 || s.Skipped != 1 || s.Sensitive != 1 || s.NeedsReview != 3 || s.BySource[SourceProfile] != 1 ||
		s.BySource[SourceAIDraft] != 1 || s.BySource[SourceListing] != 0 {
		t.Errorf("%+v", s)
	}
}
