package domain

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Interview preparation (D-30, deferred from D-10): for one tailoring (the tailored CV and its
// listing) the questions an interviewer is likely to ask, by category, why they ask them, what the
// candidate can say (talking points linked to the main CV's items), a short outline of an answer,
// an honest framing of each gap, questions to ask the employer and a checklist; all in the
// tailoring's language (D-12). Every request makes a new version; the owner's own notes, answer
// drafts and ticked checklist entries are kept with each version and never policed.

// QuestionCategory is the kind of an interview question.
type QuestionCategory string

// The categories.
const (
	CategoryRole        QuestionCategory = "role"
	CategoryTechnical   QuestionCategory = "technical"
	CategoryBehavioural QuestionCategory = "behavioural"
	CategoryMotivation  QuestionCategory = "motivation"
	CategoryCompany     QuestionCategory = "company"
	CategoryGap         QuestionCategory = "gap"
)

// QuestionCategories are the categories in the order a preparation shows them.
var QuestionCategories = []QuestionCategory{CategoryRole, CategoryTechnical, CategoryBehavioural, CategoryMotivation, CategoryCompany, CategoryGap}

// Valid reports whether c is a known category.
func (c QuestionCategory) Valid() bool { return slices.Contains(QuestionCategories, c) }

// Limits of an interview preparation (the contract's CreateInterviewPrep states the count's).
const (
	MinPrepQuestions     = 6
	MaxPrepQuestions     = 20
	DefaultPrepQuestions = 12
	MaxTalkingPoints     = 6
	MaxEvidencePerPoint  = 5
	MaxQuestionsToAsk    = 8
	MaxChecklist         = 12
	MaxQuestionText      = 500
	MaxWhyText           = 1000
	MaxTalkingPointText  = 600
	MaxOutlineText       = 2000
	MaxGapRequirement    = 300
	MaxGapStrategy       = 2000
	MaxShortPrepText     = 300
	// MaxOwnerNotes bounds the owner's notes and answer draft of one question (characters).
	MaxOwnerNotes = 10000
)

// TalkingPoint is something the candidate can say and the main CV's items that state it.
type TalkingPoint struct {
	Text            string      `json:"text"`
	EvidenceItemIDs []uuid.UUID `json:"evidence_item_ids"`
}

// Question is one likely interview question of a preparation.
type Question struct {
	ID            uuid.UUID        `json:"id"`
	Category      QuestionCategory `json:"category"`
	Question      string           `json:"question"`
	WhyTheyAsk    string           `json:"why_they_ask"`
	TalkingPoints []TalkingPoint   `json:"talking_points"`
	// AnswerOutline is a short outline (STAR-style for behavioural questions); empty: none.
	AnswerOutline string `json:"answer_outline,omitempty"`
	// GapRequirement and GapStrategy are only set for gap questions.
	GapRequirement string `json:"gap_requirement,omitempty"`
	GapStrategy    string `json:"gap_strategy,omitempty"`
}

// PrepContent is what a ready preparation says (after the honesty check).
type PrepContent struct {
	Questions      []Question `json:"questions"`
	QuestionsToAsk []string   `json:"questions_to_ask_them"`
	Checklist      []string   `json:"checklist"`
}

// HasQuestion reports whether the content has a question with this id.
func (c *PrepContent) HasQuestion(id uuid.UUID) bool {
	if c == nil {
		return false
	}
	for _, q := range c.Questions {
		if q.ID == id {
			return true
		}
	}
	return false
}

// QuestionNotes are the owner's own notes and answer draft of one question.
type QuestionNotes struct {
	Notes       string    `json:"notes"`
	AnswerDraft string    `json:"answer_draft"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// OwnerNotes are everything the owner added to a preparation: notes per question and the
// checklist entries ticked (one flag per entry, in order).
type OwnerNotes struct {
	Questions          map[uuid.UUID]QuestionNotes `json:"questions"`
	Checklist          []bool                      `json:"checklist"`
	ChecklistUpdatedAt *time.Time                  `json:"checklist_updated_at,omitempty"`
}

// Checked reports whether checklist entry i is ticked.
func (n OwnerNotes) Checked(i int) bool { return i < len(n.Checklist) && n.Checklist[i] }

// PrepRule names a check of the interview preparation's honesty rules.
type PrepRule string

// The rules (InterviewPrepRule in the contract).
const (
	PrepRuleUnknownEvidence   PrepRule = "unknown_evidence"
	PrepRuleNewNumber         PrepRule = "new_number"
	PrepRuleSkillNotInCV      PrepRule = "skill_not_in_cv"
	PrepRuleGapSkillMentioned PrepRule = "gap_skill_mentioned"
	PrepRuleGapClaimed        PrepRule = "gap_claimed"
	PrepRuleFalseGap          PrepRule = "false_gap"
	PrepRuleTooLong           PrepRule = "too_long"
	PrepRuleDuplicate         PrepRule = "duplicate"
)

// PrepFinding is one piece of the AI's preparation the honesty check dropped.
type PrepFinding struct {
	Rule PrepRule `json:"rule"`
	// Field is where it was: "questions/2/talking_points/0", "questions/4/gap_strategy", …
	Field string `json:"field"`
	// Question is the question it belonged to (empty for questions to ask and the checklist).
	Question string `json:"question,omitempty"`
	// Text is what was dropped.
	Text   string   `json:"text"`
	Values []string `json:"values"`
}

// PrepHonesty is the outcome of the preparation's honesty check.
type PrepHonesty struct {
	Checked bool          `json:"checked"`
	Dropped []PrepFinding `json:"dropped"`
}

// NewPrepHonesty is a checked report of what was dropped.
func NewPrepHonesty(dropped []PrepFinding) PrepHonesty {
	if dropped == nil {
		dropped = []PrepFinding{}
	}
	return PrepHonesty{Checked: true, Dropped: dropped}
}

// DroppedTalkingPoints counts the findings that dropped a talking point.
func (h PrepHonesty) DroppedTalkingPoints() int {
	n := 0
	for _, f := range h.Dropped {
		if strings.Contains(f.Field, "/talking_points/") {
			n++
		}
	}
	return n
}

// InterviewPrep is one version of a tailoring's interview preparation.
type InterviewPrep struct {
	ID          uuid.UUID
	TailoringID uuid.UUID
	OwnerID     uuid.UUID
	// Version is 1 for the first preparation of the tailoring, one more for each next one.
	Version  int
	Status   Status
	Focus    []QuestionCategory
	Count    int
	Language string
	// Content and Honesty are set once ready.
	Content *PrepContent
	Honesty *PrepHonesty
	Notes   OwnerNotes
	// ErrorCode is a catalogue status name, when failed.
	ErrorCode     string
	Attempts      int
	NextAttemptAt time.Time
	LeaseUntil    *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	CompletedAt   *time.Time
}

// NewInterviewPrep is a pending preparation of a ready tailoring, in its language.
func NewInterviewPrep(id uuid.UUID, t Tailoring, version int, focus []QuestionCategory, count int, now time.Time) InterviewPrep {
	if focus == nil {
		focus = []QuestionCategory{}
	}
	return InterviewPrep{ID: id, TailoringID: t.ID, OwnerID: t.OwnerID, Version: version, Status: StatusPending, Focus: focus,
		Count: count, Language: t.Language, Notes: EmptyOwnerNotes(), NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
}

// EmptyOwnerNotes are the notes of a preparation the owner has not touched.
func EmptyOwnerNotes() OwnerNotes {
	return OwnerNotes{Questions: map[uuid.UUID]QuestionNotes{}, Checklist: []bool{}}
}

// QuestionCount is how many questions the preparation has (0 until ready).
func (p InterviewPrep) QuestionCount() int {
	if p.Content == nil {
		return 0
	}
	return len(p.Content.Questions)
}

// PrepVersion is a preparation as the list of versions shows it.
type PrepVersion struct {
	ID            uuid.UUID
	Version       int
	Status        Status
	QuestionCount int
	CreatedAt     time.Time
	CompletedAt   *time.Time
}

// VersionOf is the list's view of a preparation.
func VersionOf(p InterviewPrep) PrepVersion {
	return PrepVersion{ID: p.ID, Version: p.Version, Status: p.Status, QuestionCount: p.QuestionCount(), CreatedAt: p.CreatedAt,
		CompletedAt: p.CompletedAt}
}
