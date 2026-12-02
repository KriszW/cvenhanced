// Package domain holds the autofill module's types and rules: a form field as the extension
// reads it, the fill plan, the sensitive-question classifier (D-17, always first), the
// recognition of what a field asks for, the values the profile and the CV give and how they are
// written into a field or matched to its options, the years of experience, and the answer
// library's question matching. It imports no SQL, no HTTP and no generated API types.
package domain

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/google/uuid"
)

// FieldType is what kind of control a form field is.
type FieldType string

// The field types (the contract's FormFieldType).
const (
	TypeText          FieldType = "text"
	TypeEmail         FieldType = "email"
	TypeTel           FieldType = "tel"
	TypeURL           FieldType = "url"
	TypeNumber        FieldType = "number"
	TypeDate          FieldType = "date"
	TypeMonth         FieldType = "month"
	TypeTextarea      FieldType = "textarea"
	TypeSelect        FieldType = "select"
	TypeRadio         FieldType = "radio"
	TypeCheckbox      FieldType = "checkbox"
	TypeCheckboxGroup FieldType = "checkbox_group"
	TypeFile          FieldType = "file"
	TypeCombobox      FieldType = "combobox"
	TypeOther         FieldType = "other"
)

// FieldTypes lists every field type.
var FieldTypes = []FieldType{TypeText, TypeEmail, TypeTel, TypeURL, TypeNumber, TypeDate, TypeMonth, TypeTextarea,
	TypeSelect, TypeRadio, TypeCheckbox, TypeCheckboxGroup, TypeFile, TypeCombobox, TypeOther}

// Option is one choice of a select, radio group, checkbox group or combobox.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Field is one field of an application form, as the extension's content script read it.
type Field struct {
	Key            string    `json:"key"`
	Label          string    `json:"label"`
	Name           string    `json:"name,omitempty"`
	IDAttr         string    `json:"id_attr,omitempty"`
	Placeholder    string    `json:"placeholder,omitempty"`
	AriaLabel      string    `json:"aria_label,omitempty"`
	HelpText       string    `json:"help_text,omitempty"`
	SectionHeading string    `json:"section_heading,omitempty"`
	Type           FieldType `json:"type"`
	Options        []Option  `json:"options,omitempty"`
	Required       bool      `json:"required"`
	// MaxLength is the control's maxlength; 0 when it has none.
	MaxLength    int    `json:"max_length,omitempty"`
	CurrentValue string `json:"current_value,omitempty"`
	Autocomplete string `json:"autocomplete_attr,omitempty"`
	Accept       string `json:"accept,omitempty"`
}

// Choice reports whether the field is answered by choosing among options.
func (f Field) Choice() bool {
	switch f.Type {
	case TypeSelect, TypeRadio, TypeCheckboxGroup:
		return true
	case TypeCombobox:
		return len(f.Options) > 0
	}
	return false
}

// Question is the field's question as a person reads it: the label, else the accessible name,
// else the placeholder.
func (f Field) Question() string {
	for _, s := range []string{f.Label, f.AriaLabel, f.Placeholder} {
		if s != "" {
			return s
		}
	}
	return ""
}

// Action is what the extension does with a field.
type Action string

// The actions.
const (
	ActionSet        Action = "set"
	ActionSelect     Action = "select"
	ActionCheck      Action = "check"
	ActionAttachFile Action = "attach_file"
	ActionSkip       Action = "skip"
)

// Source is where a fill's value comes from.
type Source string

// The sources.
const (
	SourceProfile       Source = "profile"
	SourceCV            Source = "cv"
	SourceTailoredCV    Source = "tailored_cv"
	SourceListing       Source = "listing"
	SourceAnswerLibrary Source = "answer_library"
	SourceAIDraft       Source = "ai_draft"
	SourceNone          Source = "none"
)

// Sources lists the sources a fill can have (not none), in the order the summary counts them.
var Sources = []Source{SourceProfile, SourceCV, SourceTailoredCV, SourceListing, SourceAnswerLibrary, SourceAIDraft}

// Reason says why a field is skipped or needs a look (the contract's FillReasonCode).
type Reason string

// The reasons.
const (
	ReasonSensitive            Reason = "SENSITIVE_QUESTION"
	ReasonConsent              Reason = "CONSENT_REQUIRED"
	ReasonNoData               Reason = "NO_DATA"
	ReasonNoMatchingOption     Reason = "NO_MATCHING_OPTION"
	ReasonAlreadyFilled        Reason = "ALREADY_FILLED"
	ReasonReplacesCurrentValue Reason = "REPLACES_CURRENT_VALUE"
	ReasonValueTooLong         Reason = "VALUE_TOO_LONG"
	ReasonDerivedValue         Reason = "DERIVED_VALUE"
	ReasonAINotConfigured      Reason = "AI_NOT_CONFIGURED"
	ReasonAIFailed             Reason = "AI_FAILED"
	ReasonAINoAnswer           Reason = "AI_NO_ANSWER"
	ReasonAIAnswerRejected     Reason = "AI_ANSWER_REJECTED"
	ReasonAIAnswerShortened    Reason = "AI_ANSWER_SHORTENED"
	ReasonAISkippedLimit       Reason = "AI_SKIPPED_LIMIT"
	ReasonFileNotRecognised    Reason = "FILE_NOT_RECOGNISED"
	ReasonNoCVFile             Reason = "NO_CV_FILE"
	ReasonCoverLetterFile      Reason = "COVER_LETTER_FILE_UNAVAILABLE"
	ReasonUnsupportedField     Reason = "UNSUPPORTED_FIELD"
)

// Fill is what to do with one field.
type Fill struct {
	Key    string `json:"key"`
	Action Action `json:"action"`
	// Value is the text to enter (set) or the chosen option's label (select).
	Value string `json:"value,omitempty"`
	// OptionValue is the value of the option to choose (select); nil otherwise.
	OptionValue *string `json:"option_value,omitempty"`
	// OptionValues are the options to tick on a checkbox group (check).
	OptionValues []string `json:"option_values,omitempty"`
	// Checked is the state to give a single checkbox (check).
	Checked           *bool             `json:"checked,omitempty"`
	Source            Source            `json:"source"`
	Confidence        float64           `json:"confidence"`
	NeedsReview       bool              `json:"needs_review"`
	Sensitive         bool              `json:"sensitive"`
	SensitiveCategory SensitiveCategory `json:"sensitive_category,omitempty"`
	Reason            Reason            `json:"reason_code,omitempty"`
	AnswerID          *uuid.UUID        `json:"answer_id,omitempty"`
	// FileKind says which of the plan's files an attach_file fill attaches.
	FileKind AttachKind `json:"file_kind,omitempty"`
}

// AttachKind is which of the plan's files an attach_file fill attaches.
type AttachKind string

// The attach kinds: the plan's CV file, or its cover letter file.
const (
	AttachCV          AttachKind = "cv"
	AttachCoverLetter AttachKind = "cover_letter"
)

// Skip is a fill that leaves the field alone for a reason.
func Skip(key string, reason Reason, needsReview bool) Fill {
	return Fill{Key: key, Action: ActionSkip, Source: SourceNone, Reason: reason, NeedsReview: needsReview}
}

// FileKind names a file the plan attaches (the CV kinds) or getFillFile hands out (all three).
type FileKind string

// The file kinds.
const (
	FileTailoredCV FileKind = "tailored_cv"
	FileMainCV     FileKind = "main_cv"
	// FileCoverLetter is the cover letter of a ready tailoring; a plan names it in
	// CoverLetterFile, never in File.
	FileCoverLetter FileKind = "cover_letter"
)

// PlanFile is the CV file the plan attaches to upload fields.
type PlanFile struct {
	Kind        FileKind   `json:"kind"`
	TailoringID *uuid.UUID `json:"tailoring_id,omitempty"`
	Filename    string     `json:"filename"`
}

// PlanCoverLetterFile is the cover letter the plan attaches to cover letter upload fields: the
// written letter of the listing's ready tailored CV.
type PlanCoverLetterFile struct {
	TailoringID uuid.UUID `json:"tailoring_id"`
	Filename    string    `json:"filename"`
}

// AIStatus says whether the AI drafted anything for a plan.
type AIStatus string

// The AI statuses.
const (
	AIUsed          AIStatus = "used"
	AINotNeeded     AIStatus = "not_needed"
	AINotConfigured AIStatus = "not_configured"
	AIFailed        AIStatus = "failed"
)

// Plan is the fill plan of one form scan.
type Plan struct {
	ID        uuid.UUID
	OwnerID   uuid.UUID
	ListingID *uuid.UUID
	PageURL   string
	PageTitle string
	// Language is the language the plan's texts are written in (BCP 47; "" when unknown).
	Language string
	Fills    []Fill
	File     *PlanFile
	// CoverLetterFile is the cover letter a fill attaches (nil when none does).
	CoverLetterFile *PlanCoverLetterFile
	AIStatus        AIStatus
	// AnswersUsed are the library answers the plan used.
	AnswersUsed []uuid.UUID
	CreatedAt   time.Time
}

// Summary counts a plan's fills.
type Summary struct {
	Fields      int            `json:"fields"`
	Filled      int            `json:"filled"`
	Skipped     int            `json:"skipped"`
	Sensitive   int            `json:"sensitive"`
	NeedsReview int            `json:"needs_review"`
	BySource    map[Source]int `json:"by_source"`
}

// Summary counts the plan's fills.
func (p Plan) Summary() Summary {
	s := Summary{Fields: len(p.Fills), BySource: map[Source]int{}}
	for _, src := range Sources {
		s.BySource[src] = 0
	}
	for _, f := range p.Fills {
		if f.Action == ActionSkip {
			s.Skipped++
		} else {
			s.Filled++
			s.BySource[f.Source]++
		}
		if f.Sensitive {
			s.Sensitive++
		}
		if f.NeedsReview {
			s.NeedsReview++
		}
	}
	return s
}

// Origin says how an answer came into the library.
type Origin string

// The origins.
const (
	OriginManual  Origin = "manual"
	OriginLearned Origin = "learned"
)

// Answer is a saved answer of the library.
type Answer struct {
	ID      uuid.UUID
	OwnerID uuid.UUID
	// Question is as the owner (or the form) wrote it; QuestionKey its normalised form (unique
	// among the owner's active answers).
	Question    string
	QuestionKey string
	Answer      string
	// Language is a BCP 47 tag, "" when not given.
	Language   string
	Tags       []string
	Origin     Origin
	WasAIDraft bool
	// FieldType is the type of the field it was learned from ("" when added by hand).
	FieldType  FieldType
	SourceHost string
	ListingID  *uuid.UUID
	TimesUsed  int
	LastUsedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
	RetiredAt  *time.Time
}

// OwnerIDFrom is the owner the request acts for (every identity is the owner's, D-19).
func OwnerIDFrom(ctx context.Context) (uuid.UUID, bool) {
	identity := auth.Current(ctx)
	if identity == nil {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(identity.Id)
	return id, err == nil
}

// Now is the clock's time in UTC, to the microsecond (what PostgreSQL keeps).
func Now(clock func() time.Time) time.Time { return clock().UTC().Truncate(time.Microsecond) }
