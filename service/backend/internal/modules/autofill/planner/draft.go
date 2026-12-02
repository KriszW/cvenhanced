package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"go.uber.org/zap"
)

// TaskDraft is the AI task of a plan: drafts for the open questions left after the profile, the
// CV and the answer library (D-16).
const TaskDraft = "autofill.draft"

// Limits of one AI request.
const (
	maxAIQuestions   = 40
	maxAIOptions     = 60
	maxQuestionChars = 500
	maxListingChars  = 8000
	// defaultMaxAnswer bounds a free-text draft when the field sets no maxlength.
	defaultMaxAnswer = 4000
	// minChoiceConfidence is the least confidence the AI must state to pick an option.
	minChoiceConfidence = 0.7
	// maxDraftConfidence caps a draft's confidence: it is always for the owner to read.
	maxDraftConfidence = 0.7
)

// DraftInstructions is the system prompt of "autofill.draft".
const DraftInstructions = `You help a job seeker fill in an application form. You get the candidate's CV, the job listing and the questions of the form that are still open. Answer them for the candidate, in the first person, in the language named in "language".

Rules (software checks every answer and removes what breaks them):
1. Use only facts the CV states, and the listing for what the job and the company are. Never add a number, amount, duration, date, employer, job title, degree, certificate, skill, tool, contact detail or web address the CV does not state. Do not claim experience with anything the listing asks for that the CV does not show.
2. Free-text questions ("kind": "text"): write a concise, specific answer drawn from the CV and the listing, at most "max_length" characters when it is given (otherwise about 80 to 150 words for motivation questions and one or two sentences for short ones). Put it in "answer"; leave "option_ids" empty and "checked" null.
3. Choice questions ("single_choice", "multiple_choice"): give the ids of the options the CV clearly supports in "option_ids" (at most one for "single_choice"). If the CV does not clearly support one, give an empty list. Leave "answer" and "checked" null.
4. Checkbox questions ("checkbox"): "checked" true or false only when the CV clearly says which, otherwise null. Leave "answer" null and "option_ids" empty.
5. When you cannot answer truthfully from the CV, give "answer" null, an empty "option_ids", "checked" null and confidence 0.
6. "confidence" (0 to 1) is how sure you are that the answer is right and the CV supports it.
7. Answer every question id exactly once.`

// DraftSchema is the answer's JSON Schema (the gateway's portable subset).
var DraftSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "answers": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "id": {"type": "string", "description": "The question's id."},
          "answer": {"type": ["string", "null"], "description": "The free-text answer, or null."},
          "option_ids": {"type": "array", "items": {"type": "string"}, "description": "The chosen options' ids."},
          "checked": {"type": ["boolean", "null"], "description": "A checkbox's state, or null."},
          "confidence": {"type": "number", "minimum": 0, "maximum": 1}
        },
        "required": ["id", "answer", "option_ids", "checked", "confidence"],
        "additionalProperties": false
      }
    }
  },
  "required": ["answers"],
  "additionalProperties": false
}`)

// The question kinds of the request.
const (
	questionText     = "text"
	questionSingle   = "single_choice"
	questionMultiple = "multiple_choice"
	questionCheckbox = "checkbox"
)

type draftOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type draftQuestion struct {
	ID        string        `json:"id"`
	Question  string        `json:"question"`
	HelpText  string        `json:"help_text,omitempty"`
	Section   string        `json:"section,omitempty"`
	Kind      string        `json:"kind"`
	Options   []draftOption `json:"options,omitempty"`
	MaxLength int           `json:"max_length,omitempty"`
	Required  bool          `json:"required"`
}

type draftListing struct {
	Title            string   `json:"title"`
	Company          string   `json:"company"`
	Location         string   `json:"location,omitempty"`
	Requirements     []string `json:"requirements"`
	NiceToHave       []string `json:"nice_to_have"`
	Responsibilities []string `json:"responsibilities"`
	Description      string   `json:"description"`
}

type draftInput struct {
	Language  string          `json:"language"`
	Listing   *draftListing   `json:"listing,omitempty"`
	CV        cvdoc.Document  `json:"cv"`
	Questions []draftQuestion `json:"questions"`
}

// DraftAnswer is one answer of "autofill.draft".
type DraftAnswer struct {
	ID         string   `json:"id"`
	Answer     *string  `json:"answer"`
	OptionIDs  []string `json:"option_ids"`
	Checked    *bool    `json:"checked"`
	Confidence float64  `json:"confidence"`
}

// DraftOutput is the answer of "autofill.draft".
type DraftOutput struct {
	Answers []DraftAnswer `json:"answers"`
}

// questionKind is how the AI is asked a field; "" when it is not asked (numbers, dates, e-mail
// and phone fields are facts, never drafted).
func questionKind(f domain.Field) string {
	switch f.Type {
	case domain.TypeText, domain.TypeTextarea, domain.TypeOther, domain.TypeURL:
		return questionText
	case domain.TypeCombobox:
		if len(f.Options) > 0 {
			return questionSingle
		}
		return questionText
	case domain.TypeSelect, domain.TypeRadio:
		return questionSingle
	case domain.TypeCheckboxGroup:
		return questionMultiple
	case domain.TypeCheckbox:
		return questionCheckbox
	}
	return ""
}

func cut(s string, maxChars int) string {
	if utf8.RuneCountInString(s) <= maxChars {
		return s
	}
	return string([]rune(s)[:maxChars])
}

// askable are the fields the AI may answer: still open, of a kind open questions are, with a
// question, not sensitive (those are final already), of a type it can answer.
func askable(m domain.Mapped) bool {
	return !m.Final && m.Kind.AIMayAnswer() && !m.Fill.Sensitive && questionKind(m.Field) != "" &&
		strings.TrimSpace(m.Field.Question()) != ""
}

// draft asks the AI for the open questions and writes its checked answers into the fills.
func (p *Planner) draft(ctx context.Context, mapped []domain.Mapped, facts *domain.Facts) (domain.AIStatus, int) {
	var asked []int
	for i, m := range mapped {
		if askable(m) {
			asked = append(asked, i)
		}
	}
	if len(asked) == 0 {
		return domain.AINotNeeded, 0
	}
	doc := facts.Tailored
	if doc == nil {
		doc = facts.MainCV
	}
	if doc == nil {
		// Without a CV there is nothing truthful to draft from.
		return domain.AINotNeeded, 0
	}
	if !p.d.AI.Configured() {
		for _, i := range asked {
			mapped[i].Fill = domain.Skip(mapped[i].Field.Key, domain.ReasonAINotConfigured, mapped[i].Field.Required)
		}
		return domain.AINotConfigured, 0
	}

	in := draftInput{Language: facts.Language, CV: draftCV(*doc)}
	if in.Language == "" {
		in.Language = "en"
	}
	if l := facts.Listing; l != nil {
		in.Listing = &draftListing{Title: l.Title, Company: l.Company, Location: l.Location, Requirements: l.Requirements,
			NiceToHave: l.NiceToHave, Responsibilities: l.Responsibilities, Description: cut(l.DescriptionText, maxListingChars)}
	}
	byID := map[string]int{}
	options := map[string]map[string]int{}
	for _, i := range asked {
		m := mapped[i]
		kind := questionKind(m.Field)
		if len(in.Questions) == maxAIQuestions || (kind != questionText && len(m.Field.Options) > maxAIOptions) {
			mapped[i].Fill = domain.Skip(m.Field.Key, domain.ReasonAISkippedLimit, true)
			continue
		}
		id := fmt.Sprintf("q%d", len(in.Questions)+1)
		q := draftQuestion{ID: id, Question: cut(m.Field.Question(), maxQuestionChars), HelpText: cut(m.Field.HelpText, maxQuestionChars),
			Section: cut(m.Field.SectionHeading, 200), Kind: kind, Required: m.Field.Required}
		if kind == questionText {
			q.MaxLength = min(maxAnswer(m.Field), defaultMaxAnswer)
		}
		if kind == questionSingle || kind == questionMultiple {
			options[id] = map[string]int{}
			for j, o := range m.Field.Options {
				if domain.IsPlaceholder(o) {
					continue
				}
				oid := fmt.Sprintf("o%d", len(q.Options)+1)
				q.Options = append(q.Options, draftOption{ID: oid, Label: cut(o.Label, 200)})
				options[id][oid] = j
			}
		}
		in.Questions = append(in.Questions, q)
		byID[id] = i
	}
	if len(in.Questions) == 0 {
		return domain.AINotNeeded, 0
	}
	data, err := json.Marshal(in)
	if err != nil {
		return p.failed(mapped, byID, err), len(in.Questions)
	}
	ctx, cancel := context.WithTimeout(ctx, p.d.AITimeout)
	defer cancel()
	out, _, err := ai.GenerateJSON[DraftOutput](ctx, p.d.AI, ai.Request{Task: TaskDraft, System: DraftInstructions,
		Input: string(data), Schema: DraftSchema})
	if err != nil {
		return p.failed(mapped, byID, err), len(in.Questions)
	}
	check := domain.NewDraftCheck(doc, facts.Listing, facts.Profile, facts.Today)
	answered := map[string]bool{}
	for _, a := range out.Answers {
		i, ok := byID[a.ID]
		if !ok || answered[a.ID] {
			continue
		}
		answered[a.ID] = true
		mapped[i].Fill = applyDraft(mapped[i].Field, a, options[a.ID], check)
		mapped[i].Final = true
	}
	for id, i := range byID {
		if !answered[id] {
			mapped[i].Fill = domain.Skip(mapped[i].Field.Key, domain.ReasonAINoAnswer, true)
		}
	}
	return domain.AIUsed, len(in.Questions)
}

// failed skips the asked fields after a failed AI call: AI_NOT_CONFIGURED, else AI_FAILED.
func (p *Planner) failed(mapped []domain.Mapped, byID map[string]int, err error) domain.AIStatus {
	reason, status := domain.ReasonAIFailed, domain.AIFailed
	if entry, ok := ai.Code(err); ok && entry.Code == apierrors.AINotConfigured.Code {
		reason, status = domain.ReasonAINotConfigured, domain.AINotConfigured
	}
	if errors.Is(err, context.Canceled) {
		p.d.Logger.Info("autofill draft canceled")
	} else {
		p.d.Logger.Warn("autofill draft failed; the open questions are skipped", zap.Error(err))
	}
	for _, i := range byID {
		mapped[i].Fill = domain.Skip(mapped[i].Field.Key, reason, true)
	}
	return status
}

func maxAnswer(f domain.Field) int {
	if f.MaxLength > 0 {
		return f.MaxLength
	}
	return defaultMaxAnswer
}

// draftCV is the CV as the AI gets it: without contact details, address and photo (a draft needs
// none of them, so they are not sent).
func draftCV(d cvdoc.Document) cvdoc.Document {
	d.Basics.Email, d.Basics.Phone, d.Basics.Location, d.Basics.PhotoID = "", "", cvdoc.Location{}, nil
	d.Basics.Profiles = nil
	d.Layout = cvdoc.Layout{Language: d.Layout.Language}
	return d
}

// applyDraft checks one AI answer and writes it into the field.
func applyDraft(f domain.Field, a DraftAnswer, options map[string]int, check *domain.DraftCheck) domain.Fill {
	confidence := min(max(a.Confidence, 0), maxDraftConfidence)
	fill := domain.Fill{Key: f.Key, Source: domain.SourceAIDraft, Confidence: round2(confidence), NeedsReview: true}
	switch questionKind(f) {
	case questionText:
		if a.Answer == nil || strings.TrimSpace(*a.Answer) == "" {
			return domain.Skip(f.Key, domain.ReasonAINoAnswer, true)
		}
		kept, removed := check.Check(strings.TrimSpace(*a.Answer))
		if kept == "" {
			return domain.Skip(f.Key, domain.ReasonAIAnswerRejected, true)
		}
		short, ok := domain.Shorten(kept, maxAnswer(f))
		if !ok {
			return domain.Skip(f.Key, domain.ReasonAIAnswerRejected, true)
		}
		if removed > 0 || short != kept {
			fill.Reason = domain.ReasonAIAnswerShortened
		}
		if f.Type == domain.TypeURL && !strings.HasPrefix(strings.ToLower(short), "http") {
			return domain.Skip(f.Key, domain.ReasonAINoAnswer, true)
		}
		fill.Action, fill.Value = domain.ActionSet, short
		return fill
	case questionSingle:
		if len(a.OptionIDs) != 1 || a.Confidence < minChoiceConfidence {
			return domain.Skip(f.Key, domain.ReasonAINoAnswer, true)
		}
		j, ok := options[a.OptionIDs[0]]
		if !ok {
			return domain.Skip(f.Key, domain.ReasonAINoAnswer, true)
		}
		value := f.Options[j].Value
		fill.Action, fill.OptionValue, fill.Value = domain.ActionSelect, &value, f.Options[j].Label
		return fill
	case questionMultiple:
		if len(a.OptionIDs) == 0 || a.Confidence < minChoiceConfidence {
			return domain.Skip(f.Key, domain.ReasonAINoAnswer, true)
		}
		var values []string
		for _, id := range a.OptionIDs {
			j, ok := options[id]
			if !ok {
				return domain.Skip(f.Key, domain.ReasonAINoAnswer, true)
			}
			if !slices.Contains(values, f.Options[j].Value) {
				values = append(values, f.Options[j].Value)
			}
		}
		fill.Action, fill.OptionValues = domain.ActionCheck, values
		return fill
	case questionCheckbox:
		if a.Checked == nil || a.Confidence < minChoiceConfidence {
			return domain.Skip(f.Key, domain.ReasonAINoAnswer, true)
		}
		b := *a.Checked
		fill.Action, fill.Checked = domain.ActionCheck, &b
		return fill
	}
	return domain.Skip(f.Key, domain.ReasonAINoAnswer, true)
}
