package aitask

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func prepInput() InterviewPrepInput {
	main := cvdoc.Sample()
	tailored := cvdoc.Sample()
	tailored.Work = tailored.Work[:1]
	return InterviewPrepInput{Main: main, Tailored: tailored, Listing: testListing(), Language: "en", Count: 8,
		Focus: []domain.QuestionCategory{domain.CategoryTechnical},
		Match: &domain.Match{MissingKeywords: []string{"Rust"}, RequirementCoverage: []domain.Coverage{
			{Requirement: "PostgreSQL", Covered: true, EvidenceItemIDs: []uuid.UUID{uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000008")}},
			{Requirement: "Rust", Covered: false, EvidenceItemIDs: []uuid.UUID{}},
		}}}
}

func TestThePrepSchemaIsPortable(t *testing.T) {
	if err := ai.CheckSchema(InterviewPrepSchema); err != nil {
		t.Error(err)
	}
}

func TestThePrepRequestCarriesTheRulesTheCVTheListingAndTheGaps(t *testing.T) {
	req := InterviewPrepRequest(prepInput())
	if req.Task != TaskInterviewPrep || !strings.Contains(req.System, "never present the missing requirement as experience") {
		t.Errorf("request %s", req.Task)
	}
	var input map[string]json.RawMessage
	if err := json.Unmarshal([]byte(req.Input), &input); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"target_language", "cv_language", "count", "focus", "cv", "shown_item_ids", "listing", "gaps", "requirement_coverage"} {
		if _, ok := input[k]; !ok {
			t.Errorf("input misses %s", k)
		}
	}
	for _, want := range []string{`"count":8`, `"focus":["technical"]`, `"gaps":["Rust"]`, "0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001", "5+ years of Go in production"} {
		if !strings.Contains(req.Input, want) {
			t.Errorf("the input lacks %s", want)
		}
	}
	if strings.Contains(req.Input, "jordan.sample@example.com") || strings.Contains(req.Input, "555 0123") {
		t.Error("contact data is sent to the AI")
	}
	if !strings.Contains(string(input["shown_item_ids"]), "0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001") ||
		strings.Contains(string(input["shown_item_ids"]), "0193b3a4-6f3e-7c2a-9d1e-5b8f0c000002") {
		t.Errorf("shown items %s", input["shown_item_ids"])
	}
}

const adversarialPrep = `{
  "questions": [
    {"category": "technical", "question": "How did you make the payment API faster?", "why_they_ask": "Latency matters here.",
     "talking_points": [
       {"text": "Cut p95 latency by 40%.", "evidence_item_ids": ["0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001"]},
       {"text": "Cut p95 latency by 80%.", "evidence_item_ids": ["0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001"]},
       {"text": "Led the platform at Example Bank.", "evidence_item_ids": ["0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000ff"]}
     ],
     "answer_outline": "Situation: a slow API. Action: rewrote it in Rust.", "gap_requirement": null, "gap_strategy": null},
    {"category": "gap", "question": "Have you used Rust?", "why_they_ask": "The team writes Rust.",
     "talking_points": [{"text": "I have not used Rust; I build the same services in Go.", "evidence_item_ids": ["0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001"]}],
     "answer_outline": null, "gap_requirement": "Rust", "gap_strategy": "I wrote Rust for years. I have not used Rust in production; I would learn it on the job."}
  ],
  "questions_to_ask_them": ["What does the first quarter look like?"],
  "checklist": ["Re-read the listing's responsibilities."]
}`

// The answer goes through the real gateway on the fake provider, as in production, then the check.
func TestAPrepAnswerIsCheckedBeforeItIsKept(t *testing.T) {
	fake := aitest.NewFake().On(TaskInterviewPrep, adversarialPrep)
	in := prepInput()
	out, _, err := ai.GenerateJSON[InterviewPrepOutput](context.Background(), fake, InterviewPrepRequest(in))
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	res := CheckInterviewPrep(out, in, nil)
	if !res.OK || len(res.Content.Questions) != 2 {
		t.Fatalf("questions %+v", res.Content.Questions)
	}
	tech, gap := res.Content.Questions[0], res.Content.Questions[1]
	if len(tech.TalkingPoints) != 1 || tech.AnswerOutline != "Situation: a slow API." || tech.ID == uuid.Nil {
		t.Errorf("technical %+v", tech)
	}
	if len(gap.TalkingPoints) != 1 || gap.GapStrategy != "I have not used Rust in production; I would learn it on the job." {
		t.Errorf("gap %+v", gap)
	}
	var got []string
	for _, f := range res.Honesty.Dropped {
		got = append(got, string(f.Rule))
	}
	if strings.Join(got, ",") != "new_number,unknown_evidence,gap_skill_mentioned,gap_claimed" || res.Honesty.DroppedTalkingPoints() != 2 {
		t.Errorf("dropped %v", got)
	}
}

// The check reads the main CV from contracts.Candidate, which may share it: it never changes it
// (the race detector watches the concurrent checks).
func TestThePrepCheckNeverChangesTheMainCV(t *testing.T) {
	var out InterviewPrepOutput
	if err := json.Unmarshal([]byte(adversarialPrep), &out); err != nil {
		t.Fatal(err)
	}
	in := prepInput()
	before, _ := json.Marshal(in.Main)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			CheckInterviewPrep(out, in, nil)
		}()
	}
	wg.Wait()
	if after, _ := json.Marshal(in.Main); string(after) != string(before) {
		t.Error("the main CV was changed")
	}
}
