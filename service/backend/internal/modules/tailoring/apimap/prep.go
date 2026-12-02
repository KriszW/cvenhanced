package apimap

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/google/uuid"
)

// InterviewPrep is the API's view of an interview preparation, with the owner's notes.
func InterviewPrep(p domain.InterviewPrep) api.InterviewPrep {
	out := api.InterviewPrep{
		Id: p.ID, TailoringId: p.TailoringID, Version: int32Of(p.Version), Status: api.TailoringStatus(p.Status),
		Focus: make([]api.InterviewQuestionCategory, 0, len(p.Focus)), Count: int32Of(p.Count), Language: p.Language,
		Questions: []api.InterviewQuestion{}, QuestionsToAskThem: []string{}, Checklist: []api.InterviewChecklistItem{},
		ErrorCode: optString(p.ErrorCode), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, CompletedAt: p.CompletedAt,
	}
	for _, f := range p.Focus {
		out.Focus = append(out.Focus, api.InterviewQuestionCategory(f))
	}
	if c := p.Content; c != nil {
		for _, q := range c.Questions {
			out.Questions = append(out.Questions, question(q, p.Notes.Questions[q.ID]))
		}
		out.QuestionsToAskThem = nonNil(c.QuestionsToAsk)
		for i, item := range c.Checklist {
			out.Checklist = append(out.Checklist, api.InterviewChecklistItem{Text: item, Checked: p.Notes.Checked(i)})
		}
	}
	if p.Honesty != nil {
		h := PrepHonesty(*p.Honesty)
		out.HonestyReport = &h
	}
	return out
}

func question(q domain.Question, notes domain.QuestionNotes) api.InterviewQuestion {
	out := api.InterviewQuestion{
		Id: q.ID, Category: api.InterviewQuestionCategory(q.Category), Question: q.Question, WhyTheyAsk: q.WhyTheyAsk,
		TalkingPoints: make([]api.InterviewTalkingPoint, 0, len(q.TalkingPoints)), AnswerOutline: optString(q.AnswerOutline),
		GapRequirement: optString(q.GapRequirement), GapStrategy: optString(q.GapStrategy),
		Notes: notes.Notes, AnswerDraft: notes.AnswerDraft,
	}
	for _, tp := range q.TalkingPoints {
		ids := tp.EvidenceItemIDs
		if ids == nil {
			ids = []uuid.UUID{}
		}
		out.TalkingPoints = append(out.TalkingPoints, api.InterviewTalkingPoint{Text: tp.Text, EvidenceItemIds: ids})
	}
	if !notes.UpdatedAt.IsZero() {
		at := notes.UpdatedAt
		out.NotesUpdatedAt = &at
	}
	return out
}

// PrepHonesty is the API's view of an interview preparation's honesty report.
func PrepHonesty(h domain.PrepHonesty) api.InterviewPrepHonesty {
	out := api.InterviewPrepHonesty{Checked: h.Checked, Dropped: make([]api.InterviewPrepFinding, 0, len(h.Dropped))}
	for _, f := range h.Dropped {
		out.Dropped = append(out.Dropped, api.InterviewPrepFinding{Rule: api.InterviewPrepRule(f.Rule), Field: f.Field,
			Question: optString(f.Question), Text: f.Text, Values: nonNil(f.Values)})
	}
	return out
}

// PrepVersion is the list's view of an interview preparation.
func PrepVersion(v domain.PrepVersion) api.InterviewPrepVersion {
	return api.InterviewPrepVersion{Id: v.ID, Version: int32Of(v.Version), Status: api.TailoringStatus(v.Status),
		QuestionCount: int32Of(v.QuestionCount), CreatedAt: v.CreatedAt, CompletedAt: v.CompletedAt}
}

// BasicPrep is the API's view of the AI-free interview preparation.
func BasicPrep(tailoringID uuid.UUID, b domain.BasicPrep) api.BasicInterviewPrep {
	out := api.BasicInterviewPrep{TailoringId: tailoringID, Questions: make([]api.BasicInterviewQuestion, 0, len(b.Questions)),
		QuestionsToAskThem: make([]api.BasicInterviewAskCode, 0, len(b.QuestionsToAsk)),
		Checklist:          make([]api.BasicInterviewChecklistCode, 0, len(b.Checklist))}
	for _, q := range b.Questions {
		ids := q.EvidenceItemIDs
		if ids == nil {
			ids = []uuid.UUID{}
		}
		out.Questions = append(out.Questions, api.BasicInterviewQuestion{Id: q.ID, Category: api.InterviewQuestionCategory(q.Category),
			Code: api.BasicInterviewQuestionCode(q.Code), HintCode: api.BasicInterviewHintCode(q.HintCode), EvidenceItemIds: ids,
			Params: api.BasicInterviewParams{Requirement: optString(q.Requirement), Title: optString(q.Title), Company: optString(q.Company)}})
	}
	for _, c := range b.QuestionsToAsk {
		out.QuestionsToAskThem = append(out.QuestionsToAskThem, api.BasicInterviewAskCode(c))
	}
	for _, c := range b.Checklist {
		out.Checklist = append(out.Checklist, api.BasicInterviewChecklistCode(c))
	}
	return out
}
