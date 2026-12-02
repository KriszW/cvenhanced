package aitask

import (
	"encoding/json"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// TaskInterviewPrep is the AI task of an interview preparation.
const TaskInterviewPrep = "tailoring.interview_prep"

// InterviewPrepInstructions is the system prompt of "tailoring.interview_prep". The rules are also
// checked by the backend (domain.VerifyPrep): what breaks them is dropped.
const InterviewPrepInstructions = `You prepare a candidate for a job interview for one job listing, honestly, from the candidate's CV.

Write the requested number of likely interview questions ("count"), leaning on the categories in "focus" when it is not empty, in the target language. For each question give:
- "category": role, technical, behavioural, motivation, company or gap;
- "question" and "why_they_ask" (what the interviewer wants to learn);
- "talking_points": what the candidate can say, each with "evidence_item_ids", the ids of the CV items that state it (at least one);
- "answer_outline": a short outline of an answer from the CV (for behavioural questions in the STAR form: situation, task, action, result, from one CV item), or null;
- for category "gap" only (a requirement of the listing the CV does not show; see "gaps"): "gap_requirement" names it, and "gap_strategy" proposes an honest framing: say plainly that the candidate has not done it, and name the related experience the CV does show ("I have not used X in production; I have used the related Y in ..."). Both are null for the other categories.
Then "questions_to_ask_them" (three to six questions for the candidate to ask the employer) and a "checklist" (four to eight short preparation steps, e.g. "Re-read the listing's responsibilities").

Rules (software checks the answer and drops every talking point and sentence that breaks them):
1. Talking points and outlines use only facts of the CV items they cite: never a number, percentage, amount, duration or year those items do not state; never an employer, title, degree, skill, tool or result the CV does not show.
2. Outside gap questions, never mention a skill the listing asks for that the CV does not show.
3. In gap questions, never present the missing requirement as experience: name it only to say it is missing or being learnt.
4. Never make a gap question about something the CV does show.
5. Write every text in the target language; keep skill and tool names as the CV writes them.`

// InterviewPrepInput is what a preparation is made from.
type InterviewPrepInput struct {
	// Main is the main CV the tailoring was made from; Tailored the tailored CV (its items are the
	// ones the employer saw).
	Main     cvdoc.Document
	Tailored cvdoc.Document
	Listing  contracts.JobListing
	Match    *domain.Match
	Language string
	Focus    []domain.QuestionCategory
	Count    int
}

// InterviewPrepRequest builds the "tailoring.interview_prep" request.
func InterviewPrepRequest(in InterviewPrepInput) ai.Request {
	description := in.Listing.DescriptionText
	if r := []rune(description); len(r) > maxListingText/2 {
		description = string(r[:maxListingText/2])
	}
	cv := in.Main
	cv.Basics.PhotoID = nil
	cv.Basics.Email, cv.Basics.Phone, cv.Basics.Location = "", "", cvdoc.Location{}
	cv.Layout = cvdoc.Layout{SectionOrder: cv.SectionOrder(), HiddenSections: cv.Layout.HiddenSections, Language: in.Main.Layout.Language}
	focus := in.Focus
	if focus == nil {
		focus = []domain.QuestionCategory{}
	}
	gaps, coverage := []string{}, []map[string]any{}
	addGap := func(g string) {
		for _, have := range gaps {
			if strings.EqualFold(have, g) {
				return
			}
		}
		gaps = append(gaps, g)
	}
	if in.Match != nil {
		for _, k := range in.Match.MissingKeywords {
			addGap(k)
		}
		for _, c := range in.Match.RequirementCoverage {
			if !c.Covered {
				addGap(c.Requirement)
			}
			coverage = append(coverage, map[string]any{"requirement": c.Requirement, "covered": c.Covered, "evidence_item_ids": c.EvidenceItemIDs})
		}
	}
	payload := map[string]any{
		"target_language": in.Language,
		"cv_language":     in.Main.Layout.Language,
		"count":           in.Count,
		"focus":           focus,
		"cv":              cv,
		"shown_item_ids":  shownItemIDs(in.Tailored),
		"listing": map[string]any{
			"title": in.Listing.Title, "company": in.Listing.Company, "requirements": in.Listing.Requirements,
			"nice_to_have": in.Listing.NiceToHave, "responsibilities": in.Listing.Responsibilities, "description": description,
		},
		"gaps":                 gaps,
		"requirement_coverage": coverage,
	}
	data, _ := json.Marshal(payload) // maps, strings and the CV document always encode
	return ai.Request{Task: TaskInterviewPrep, System: InterviewPrepInstructions, Input: string(data), Schema: InterviewPrepSchema}
}

// shownItemIDs are the ids of the items the tailored CV shows.
func shownItemIDs(d cvdoc.Document) []uuid.UUID {
	ids := []uuid.UUID{}
	add := func(id uuid.UUID) { ids = append(ids, id) }
	for _, w := range d.Work {
		add(w.ID)
	}
	for _, e := range d.Education {
		add(e.ID)
	}
	for _, s := range d.Skills {
		add(s.ID)
	}
	for _, p := range d.Projects {
		add(p.ID)
	}
	for _, c := range d.Certifications {
		add(c.ID)
	}
	for _, l := range d.Languages {
		add(l.ID)
	}
	for _, a := range d.Awards {
		add(a.ID)
	}
	for _, p := range d.Publications {
		add(p.ID)
	}
	for _, v := range d.Volunteer {
		add(v.ID)
	}
	for _, i := range d.Interests {
		add(i.ID)
	}
	for _, s := range d.CustomSections {
		for _, it := range s.Items {
			add(it.ID)
		}
	}
	return ids
}

// InterviewPrepSchema is the JSON Schema of the "tailoring.interview_prep" answer.
var InterviewPrepSchema = mustJSON(object([][2]any{
	{"questions", array(object([][2]any{
		{"category", node{"type": "string", "enum": []any{"role", "technical", "behavioural", "motivation", "company", "gap"}}},
		{"question", text("The interviewer's question.")},
		{"why_they_ask", text("What the interviewer wants to learn, in one or two sentences.")},
		{"talking_points", array(object([][2]any{
			{"text", text("What the candidate can say: only facts of the cited CV items.")},
			{"evidence_item_ids", texts("Ids of the CV items that state it (at least one).")},
		}), "Two to four talking points.")},
		{"answer_outline", nullableText("A short outline of an answer (STAR for behavioural questions), only facts of the cited items.")},
		{"gap_requirement", nullableText("Gap questions only: the missing requirement, as the listing says it.")},
		{"gap_strategy", nullableText("Gap questions only: an honest framing that never claims the missing requirement as experience.")},
	}), "The likely interview questions.")},
	{"questions_to_ask_them", texts("Questions for the candidate to ask the employer.")},
	{"checklist", texts("Short preparation steps.")},
}))

// InterviewPrepOutput is the "tailoring.interview_prep" answer.
type InterviewPrepOutput struct {
	Questions          []prepQuestionOut `json:"questions"`
	QuestionsToAskThem []string          `json:"questions_to_ask_them"`
	Checklist          []string          `json:"checklist"`
}

type prepQuestionOut struct {
	Category       string            `json:"category"`
	Question       string            `json:"question"`
	WhyTheyAsk     string            `json:"why_they_ask"`
	TalkingPoints  []talkingPointOut `json:"talking_points"`
	AnswerOutline  *string           `json:"answer_outline"`
	GapRequirement *string           `json:"gap_requirement"`
	GapStrategy    *string           `json:"gap_strategy"`
}

type talkingPointOut struct {
	Text            string   `json:"text"`
	EvidenceItemIDs []string `json:"evidence_item_ids"`
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Draft turns the answer into the draft the honesty check reads.
func (o InterviewPrepOutput) Draft() domain.PrepDraft {
	d := domain.PrepDraft{QuestionsToAsk: o.QuestionsToAskThem, Checklist: o.Checklist}
	for _, q := range o.Questions {
		dq := domain.DraftQuestion{Category: domain.QuestionCategory(strings.TrimSpace(q.Category)), Question: q.Question, WhyTheyAsk: q.WhyTheyAsk,
			AnswerOutline: deref(q.AnswerOutline), GapRequirement: deref(q.GapRequirement), GapStrategy: deref(q.GapStrategy)}
		for _, tp := range q.TalkingPoints {
			dq.TalkingPoints = append(dq.TalkingPoints, domain.DraftTalkingPoint{Text: tp.Text, EvidenceIDs: tp.EvidenceItemIDs})
		}
		d.Questions = append(d.Questions, dq)
	}
	return d
}

// CheckedPrep is a checked preparation.
type CheckedPrep struct {
	Content domain.PrepContent
	Honesty domain.PrepHonesty
	// OK is false when no question is left.
	OK bool
}

// CheckInterviewPrep turns an answer into the truthful preparation (domain.VerifyPrep). Like Check,
// it never changes in.Main.
func CheckInterviewPrep(out InterviewPrepOutput, in InterviewPrepInput, newID func() uuid.UUID) CheckedPrep {
	main := in.Main.Clone()
	main.Normalise()
	keywords := domain.MatchKeywords(domain.ListingKeywords(in.Listing), domain.NewCorpus(domain.DocumentTexts(main)...))
	var covered []string
	if in.Match != nil {
		for _, c := range in.Match.RequirementCoverage {
			if c.Covered {
				covered = append(covered, c.Requirement)
			}
		}
	}
	content, findings, ok := domain.VerifyPrep(domain.PrepCheckInput{
		Main: main, Listing: in.Listing, Language: in.Language, GapTerms: domain.GapTerms(keywords.Missing, in.Match),
		CoveredRequirements: covered, Count: in.Count, NewID: newID,
	}, out.Draft())
	return CheckedPrep{Content: content, Honesty: domain.NewPrepHonesty(findings), OK: ok}
}
