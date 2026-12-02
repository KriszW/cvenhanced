package domain

import (
	"reflect"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
)

func codes(b BasicPrep) []string {
	var out []string
	for _, q := range b.Questions {
		out = append(out, q.ID+" "+string(q.Category)+" "+q.Code+" "+q.Requirement)
	}
	return out
}

// From the tailoring's match analysis: covered requirements with their evidence, the gaps, the
// missing keywords no gap requirement names, then the standard questions.
func TestTheBasicSetFollowsTheMatchAnalysis(t *testing.T) {
	invented := uuid.Must(uuid.NewV7())
	listing := prepListing()
	match := &Match{
		MissingKeywords: []string{"Rust", "GraphQL"},
		RequirementCoverage: []Coverage{
			{Requirement: "Go and PostgreSQL in production", Covered: true, EvidenceItemIDs: []uuid.UUID{idWork1, invented, idProject, idWork1}},
			{Requirement: "Kubernetes", Covered: true, EvidenceItemIDs: []uuid.UUID{invented}},
			{Requirement: "Rust", Covered: false, EvidenceItemIDs: []uuid.UUID{}},
			{Requirement: "Excellent written English", Covered: true, EvidenceItemIDs: []uuid.UUID{uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c00000b")}},
		},
	}
	b := BuildBasicPrep(BasicPrepInput{Main: mainCV(t), Listing: &listing, Match: match, Title: "Senior Go Engineer", Company: "Example Systems Kft."})
	want := []string{
		"requirement-1 technical experience_with Go and PostgreSQL in production",
		"requirement-2 technical experience_with Kubernetes", // invented evidence: the CV's own items instead
		"requirement-3 role experience_with Excellent written English",
		"gap-1 gap gap Rust",
		"gap-2 gap gap GraphQL",
		"standard-tell_me_about_yourself role tell_me_about_yourself ",
		"standard-why_this_role motivation why_this_role ",
		"standard-why_this_company company why_this_company ",
		"standard-proud_achievement behavioural proud_achievement ",
		"standard-handled_conflict behavioural handled_conflict ",
		"standard-learned_from_mistake behavioural learned_from_mistake ",
	}
	if got := codes(b); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("questions:\n%s", strings.Join(got, "\n"))
	}
	if ev := b.Questions[0].EvidenceItemIDs; !reflect.DeepEqual(ev, []uuid.UUID{idWork1, idProject}) || b.Questions[0].HintCode != HintPickAnExample {
		t.Errorf("evidence %v", ev)
	}
	if ev := b.Questions[1].EvidenceItemIDs; !reflect.DeepEqual(ev, []uuid.UUID{idWork1, uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000006")}) {
		t.Errorf("kubernetes evidence %v", ev)
	}
	if q := b.Questions[3]; q.HintCode != HintGapFraming || len(q.EvidenceItemIDs) != 0 {
		t.Errorf("gap %+v", q)
	}
	if q := b.Questions[6]; q.Title != "Senior Go Engineer" || q.HintCode != HintMotivation {
		t.Errorf("why this role %+v", q)
	}
	if q := b.Questions[7]; q.Company != "Example Systems Kft." {
		t.Errorf("why this company %+v", q)
	}
	if !reflect.DeepEqual(b.QuestionsToAsk, BasicQuestionsToAsk) || !reflect.DeepEqual(b.Checklist, BasicChecklist) {
		t.Errorf("lists %v %v", b.QuestionsToAsk, b.Checklist)
	}
	if again := BuildBasicPrep(BasicPrepInput{Main: mainCV(t), Listing: &listing, Match: match, Title: "Senior Go Engineer",
		Company: "Example Systems Kft."}); !reflect.DeepEqual(again, b) {
		t.Error("the same input gave another set")
	}
}

// Without a match analysis the listing's requirements are matched with the CV by their keywords.
func TestTheBasicSetMatchesTheListingWithoutAMatchAnalysis(t *testing.T) {
	listing := contracts.JobListing{Language: "en", Requirements: []string{"Go and PostgreSQL in production", "Excellent communication", "Rust"},
		NiceToHave: []string{"GraphQL"}}
	b := BuildBasicPrep(BasicPrepInput{Main: mainCV(t), Listing: &listing})
	want := []string{
		"requirement-1 technical experience_with Go and PostgreSQL in production",
		"gap-1 gap gap Rust",
		"gap-2 gap gap GraphQL",
		"standard-tell_me_about_yourself role tell_me_about_yourself ",
		"standard-why_this_role motivation why_this_role ",
		"standard-proud_achievement behavioural proud_achievement ",
		"standard-handled_conflict behavioural handled_conflict ",
		"standard-learned_from_mistake behavioural learned_from_mistake ",
	}
	if got := codes(b); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("questions:\n%s", strings.Join(got, "\n"))
	}
	if ev := b.Questions[0].EvidenceItemIDs; len(ev) != maxBasicEvidence || ev[0] != idWork1 {
		t.Errorf("evidence %v", ev)
	}
}

func TestTheBasicSetWithoutAListingOrAMatch(t *testing.T) {
	b := BuildBasicPrep(BasicPrepInput{Main: mainCV(t)})
	if len(b.Questions) != 5 || b.Questions[0].Code != BasicTellMeAboutYourself {
		t.Errorf("questions %v", codes(b))
	}
	for _, q := range b.Questions {
		if q.EvidenceItemIDs == nil || q.HintCode == "" {
			t.Errorf("%s: %+v", q.ID, q)
		}
	}
}

func TestTheBasicSetIsBounded(t *testing.T) {
	match := &Match{}
	for i := range 20 {
		match.RequirementCoverage = append(match.RequirementCoverage,
			Coverage{Requirement: "Covered " + string(rune('A'+i)), Covered: true, EvidenceItemIDs: []uuid.UUID{idWork1}},
			Coverage{Requirement: "Gap " + string(rune('A'+i)), Covered: false})
	}
	b := BuildBasicPrep(BasicPrepInput{Main: mainCV(t), Match: match})
	covered, gaps := 0, 0
	for _, q := range b.Questions {
		switch q.Code {
		case BasicExperienceWith:
			covered++
		case BasicGap:
			gaps++
		}
	}
	if covered != MaxBasicRequirements || gaps != MaxBasicGaps {
		t.Errorf("%d covered, %d gaps", covered, gaps)
	}
}
