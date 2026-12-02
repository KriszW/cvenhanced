package domain

import (
	"strconv"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// The basic interview preparation needs no AI: it is built from the listing's requirements and
// the tailoring's (already checked) match analysis. Each covered requirement becomes "tell me
// about your experience with <requirement>" with the main CV's items that show it as talking
// points; each gap a gap question with a neutral framing hint; then a few standard motivation and
// behavioural questions, questions to ask and a checklist. The backend sends message codes and
// their parameters, never text (general rules §12): the web app words them.

// The codes of basic questions, hints, questions to ask and checklist entries (the contract's
// BasicInterview* enums).
const (
	BasicExperienceWith      = "experience_with"
	BasicGap                 = "gap"
	BasicTellMeAboutYourself = "tell_me_about_yourself"
	BasicWhyThisRole         = "why_this_role"
	BasicWhyThisCompany      = "why_this_company"
	BasicProudAchievement    = "proud_achievement"
	BasicHandledConflict     = "handled_conflict"
	BasicLearnedFromMistake  = "learned_from_mistake"

	HintPickAnExample = "pick_an_example"
	HintGapFraming    = "gap_framing"
	HintStar          = "star"
	HintMotivation    = "motivation"
	HintShortStory    = "short_story"
)

// BasicQuestionsToAsk and BasicChecklist are the codes of the basic set's questions to ask and
// checklist entries, in order.
var (
	BasicQuestionsToAsk = []string{"team_and_day", "first_months", "biggest_challenge", "next_steps"}
	BasicChecklist      = []string{"reread_listing", "research_company", "prepare_examples", "prepare_questions", "check_logistics"}
)

// Limits of the basic set.
const (
	MaxBasicRequirements = 8
	MaxBasicGaps         = 5
	maxBasicEvidence     = 3
)

// BasicQuestion is one question of the basic set: a message code and its parameters.
type BasicQuestion struct {
	ID              string
	Category        QuestionCategory
	Code            string
	Requirement     string
	Title           string
	Company         string
	EvidenceItemIDs []uuid.UUID
	HintCode        string
}

// BasicPrep is the AI-free interview preparation of a tailoring.
type BasicPrep struct {
	Questions      []BasicQuestion
	QuestionsToAsk []string
	Checklist      []string
}

// BasicPrepInput is what the basic set is built from.
type BasicPrepInput struct {
	// Main is the main CV the tailoring was made from.
	Main cvdoc.Document
	// Listing is the listing as it is now; nil when it is gone (the match analysis is used alone).
	Listing *contracts.JobListing
	// Match is the tailoring's checked match analysis; nil or without requirements: the
	// listing's requirements are matched with the CV deterministically.
	Match *Match
	// Title and Company are the listing's, as the tailoring kept them.
	Title   string
	Company string
}

type basicRequirement struct {
	text     string
	covered  bool
	evidence []uuid.UUID
}

// BuildBasicPrep builds the basic set; it is deterministic (the same input gives the same set).
func BuildBasicPrep(in BasicPrepInput) BasicPrep {
	items := documentItemList(in.Main)
	reqs := basicRequirements(in, items)

	out := BasicPrep{Questions: []BasicQuestion{}, QuestionsToAsk: append([]string{}, BasicQuestionsToAsk...),
		Checklist: append([]string{}, BasicChecklist...)}
	var covered, gaps []BasicQuestion
	var gapTexts []string
	for _, r := range reqs {
		switch {
		case r.covered && len(covered) < MaxBasicRequirements:
			category := CategoryRole
			for _, k := range itemKeywords(r.text, listingLanguage(in.Listing)) {
				if techLike(k) || techTerms[strings.Join(Tokens(k), " ")] {
					category = CategoryTechnical
				}
			}
			covered = append(covered, BasicQuestion{Category: category, Code: BasicExperienceWith, Requirement: r.text,
				EvidenceItemIDs: r.evidence, HintCode: HintPickAnExample})
		case !r.covered && len(gaps) < MaxBasicGaps:
			gaps = append(gaps, BasicQuestion{Category: CategoryGap, Code: BasicGap, Requirement: r.text, EvidenceItemIDs: []uuid.UUID{},
				HintCode: HintGapFraming})
			gapTexts = append(gapTexts, r.text)
		}
	}
	// Missing keywords the uncovered requirements do not already name are gaps of their own.
	cv := NewCorpus(DocumentTexts(in.Main)...)
	for _, k := range basicMissingKeywords(in, cv) {
		if len(gaps) == MaxBasicGaps {
			break
		}
		if namedIn(k, gapTexts) || cv.HasPhrase(k) {
			continue
		}
		gaps = append(gaps, BasicQuestion{Category: CategoryGap, Code: BasicGap, Requirement: k, EvidenceItemIDs: []uuid.UUID{},
			HintCode: HintGapFraming})
		gapTexts = append(gapTexts, k)
	}
	for i := range covered {
		covered[i].ID = "requirement-" + strconv.Itoa(i+1)
	}
	for i := range gaps {
		gaps[i].ID = "gap-" + strconv.Itoa(i+1)
	}
	out.Questions = append(append(out.Questions, covered...), gaps...)

	standard := []BasicQuestion{
		{Category: CategoryRole, Code: BasicTellMeAboutYourself, HintCode: HintShortStory},
		{Category: CategoryMotivation, Code: BasicWhyThisRole, Title: strings.TrimSpace(in.Title), HintCode: HintMotivation},
	}
	if company := strings.TrimSpace(in.Company); company != "" {
		standard = append(standard, BasicQuestion{Category: CategoryCompany, Code: BasicWhyThisCompany, Company: company, HintCode: HintMotivation})
	}
	standard = append(standard,
		BasicQuestion{Category: CategoryBehavioural, Code: BasicProudAchievement, HintCode: HintStar},
		BasicQuestion{Category: CategoryBehavioural, Code: BasicHandledConflict, HintCode: HintStar},
		BasicQuestion{Category: CategoryBehavioural, Code: BasicLearnedFromMistake, HintCode: HintStar},
	)
	for _, q := range standard {
		q.ID = "standard-" + q.Code
		q.EvidenceItemIDs = []uuid.UUID{}
		out.Questions = append(out.Questions, q)
	}
	return out
}

func listingLanguage(l *contracts.JobListing) string {
	if l == nil {
		return ""
	}
	return l.Language
}

// basicRequirements are the requirements with their evidence: the match analysis's when it has
// any, else the listing's requirements and nice-to-haves matched by their keywords.
func basicRequirements(in BasicPrepInput, items []itemFacts) []basicRequirement {
	var out []basicRequirement
	seen := map[string]bool{}
	add := func(r basicRequirement) {
		r.text = strings.TrimSpace(r.text)
		key := strings.Join(Tokens(r.text), " ")
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, r)
	}
	corpora := make([]*Corpus, len(items))
	for i, f := range items {
		corpora[i] = NewCorpus(f.texts...)
	}
	lang := listingLanguage(in.Listing)
	// keywordEvidence are the items that mention a requirement's keywords (nil without keywords).
	keywordEvidence := func(r string) ([]uuid.UUID, bool) {
		keywords := itemKeywords(r, lang)
		if len(keywords) == 0 {
			return nil, false
		}
		evidence := []uuid.UUID{}
		for _, k := range keywords {
			for i, c := range corpora {
				if len(evidence) == maxBasicEvidence {
					break
				}
				if c.HasPhrase(k) && !containsID(evidence, items[i].id) {
					evidence = append(evidence, items[i].id)
				}
			}
		}
		return evidence, true
	}
	if in.Match != nil && len(in.Match.RequirementCoverage) > 0 {
		known := map[uuid.UUID]bool{}
		for _, f := range items {
			known[f.id] = true
		}
		for _, cov := range in.Match.RequirementCoverage {
			evidence := []uuid.UUID{}
			for _, id := range cov.EvidenceItemIDs {
				if known[id] && !containsID(evidence, id) && len(evidence) < maxBasicEvidence {
					evidence = append(evidence, id)
				}
			}
			if !cov.Covered || len(evidence) == 0 {
				// Never a gap question about what the CV does mention.
				if found, ok := keywordEvidence(cov.Requirement); ok && len(found) > 0 {
					evidence = found
				} else {
					evidence = []uuid.UUID{}
				}
			}
			add(basicRequirement{text: cov.Requirement, covered: len(evidence) > 0, evidence: evidence})
		}
		return out
	}
	if in.Listing == nil {
		return out
	}
	for _, r := range append(append([]string{}, in.Listing.Requirements...), in.Listing.NiceToHave...) {
		if evidence, ok := keywordEvidence(r); ok {
			add(basicRequirement{text: r, covered: len(evidence) > 0, evidence: evidence})
		}
	}
	return out
}

// basicMissingKeywords are the gaps by keyword: the match analysis's, and the listing's keywords
// the CV does not mention.
func basicMissingKeywords(in BasicPrepInput, cv *Corpus) []string {
	var terms []string
	if in.Match != nil {
		terms = append(terms, in.Match.MissingKeywords...)
	}
	if in.Listing != nil {
		terms = append(terms, MatchKeywords(ListingKeywords(*in.Listing), cv).Missing...)
	}
	return uniqueFold(terms, MaxMatchKeywords)
}

// namedIn reports whether a keyword appears in one of the texts.
func namedIn(keyword string, texts []string) bool {
	for _, t := range texts {
		if NewCorpus(t).HasPhrase(keyword) {
			return true
		}
	}
	return false
}
