// Package domain holds the tailoring module's types and rules: a tailoring (one tailored CV for
// one job listing) and its cover letter, the honesty check that keeps AI output truthful to the
// main CV (D-09), the sanity check of the match analysis, the deterministic keyword match, and
// the download names. It imports no SQL, no HTTP and no generated API types.
package domain

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Status is where a tailoring (or a cover letter) is.
type Status string

// The statuses. A tailoring starts pending, the background job makes it running, and it ends
// ready or failed; a failed one may be put back to pending.
const (
	StatusPending Status = "pending"
	StatusRunning Status = "running"
	StatusReady   Status = "ready"
	StatusFailed  Status = "failed"
)

// ChangeKind says how the tailored CV differs from the main CV at one place.
type ChangeKind string

// The kinds of change.
const (
	ChangeReordered  ChangeKind = "reordered"
	ChangeRephrased  ChangeKind = "rephrased"
	ChangeHidden     ChangeKind = "hidden"
	ChangeTranslated ChangeKind = "translated"
	ChangeSummary    ChangeKind = "summary"
	ChangeUserEdit   ChangeKind = "user_edit"
)

// Change is one entry of a tailoring's change log.
type Change struct {
	Kind ChangeKind `json:"kind"`
	// Section is "basics", a section key, or "layout".
	Section string     `json:"section"`
	ItemID  *uuid.UUID `json:"item_id,omitempty"`
	Field   string     `json:"field,omitempty"`
	Before  string     `json:"before,omitempty"`
	After   string     `json:"after,omitempty"`
}

// Rule names a check of the honesty rules (D-09).
type Rule string

// The rules. A finding of AI output is reverted; a finding of the owner's edit is only reported.
const (
	RuleUnknownItem           Rule = "unknown_item"
	RuleWrongSection          Rule = "wrong_section"
	RuleDuplicateItem         Rule = "duplicate_item"
	RuleFixedField            Rule = "fixed_field"
	RuleTranslationNotAllowed Rule = "translation_not_allowed"
	RuleNewNumber             Rule = "new_number"
	RuleSkillNotInCV          Rule = "skill_not_in_cv"
	RuleGapSkillMentioned     Rule = "gap_skill_mentioned"
	RuleHighlightsAdded       Rule = "highlights_added"
	RuleTooLong               Rule = "too_long"
)

// Finding is one change the honesty check refused (AI output) or could not find in the main CV
// (the owner's edit).
type Finding struct {
	Rule    Rule       `json:"rule"`
	Section string     `json:"section"`
	ItemID  *uuid.UUID `json:"item_id,omitempty"`
	Field   string     `json:"field,omitempty"`
	// Before is what the main CV says; After what was proposed.
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// Values are the offending numbers or terms.
	Values []string `json:"values"`
}

// HonestyReport is the outcome of the honesty check.
type HonestyReport struct {
	Checked         bool      `json:"checked"`
	RejectedChanges []Finding `json:"rejected_changes"`
	UserUnverified  []Finding `json:"user_unverified"`
}

// NewHonestyReport is a checked report with the AI changes it reverted.
func NewHonestyReport(rejected []Finding) HonestyReport {
	if rejected == nil {
		rejected = []Finding{}
	}
	return HonestyReport{Checked: true, RejectedChanges: rejected, UserUnverified: []Finding{}}
}

// Match is the match analysis of a tailoring.
type Match struct {
	Score               int        `json:"score"`
	MatchedKeywords     []string   `json:"matched_keywords"`
	MissingKeywords     []string   `json:"missing_keywords"`
	RequirementCoverage []Coverage `json:"requirement_coverage"`
	Notes               []string   `json:"notes"`
}

// Coverage is one requirement of the listing and the main CV's items that show it.
type Coverage struct {
	Requirement     string      `json:"requirement"`
	Covered         bool        `json:"covered"`
	EvidenceItemIDs []uuid.UUID `json:"evidence_item_ids"`
}

// Target page count bounds for tailored CVs (0 means no fixed page limit).
const (
	MinTargetPages = 1
	MaxTargetPages = 4
)

// ValidTargetPages reports whether n is either 0 (unlimited) or within [MinTargetPages, MaxTargetPages].
func ValidTargetPages(n int) bool {
	return n == 0 || (n >= MinTargetPages && n <= MaxTargetPages)
}

// Tailoring is one tailored CV for one job listing.
type Tailoring struct {
	ID                 uuid.UUID
	OwnerID            uuid.UUID
	ListingID          uuid.UUID
	ListingTitle       string
	ListingCompany     string
	Status             Status
	Language           string
	TemplateID         cvdoc.TemplateID
	TargetPages        int
	PageCount          int
	IncludeCoverLetter bool
	// SourceRevision is the main CV's revision it was made from (0 until the job read it);
	// Source that CV's document.
	SourceRevision int
	Source         *cvdoc.Document
	// Document is the tailored CV, once ready; Revision 1 for the AI's version, more after edits.
	Document  *cvdoc.Document
	Revision  int
	Match     *Match
	ChangeLog []Change
	Honesty   *HonestyReport
	// ErrorCode is a catalogue status name, when failed.
	ErrorCode string
	// Attempts counts the job's runs; NextAttemptAt is when a pending one may run; LeaseUntil is
	// how long a running one belongs to the run that claimed it.
	Attempts      int
	NextAttemptAt time.Time
	LeaseUntil    *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	CompletedAt   *time.Time
}

// Summary is a tailoring as the list shows it.
type Summary struct {
	ID                uuid.UUID
	ListingID         uuid.UUID
	ListingTitle      string
	ListingCompany    string
	Status            Status
	Language          string
	TemplateID        cvdoc.TemplateID
	TargetPages       int
	Score             *int
	RevertedChanges   int
	ErrorCode         string
	CoverLetterStatus *Status
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// SummaryOf is the list's view of a tailoring.
func SummaryOf(t Tailoring, letter *CoverLetter) Summary {
	s := Summary{ID: t.ID, ListingID: t.ListingID, ListingTitle: t.ListingTitle, ListingCompany: t.ListingCompany,
		Status: t.Status, Language: t.Language, TemplateID: t.TemplateID, TargetPages: t.TargetPages, ErrorCode: t.ErrorCode,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
	if t.Match != nil {
		score := t.Match.Score
		s.Score = &score
	}
	if t.Honesty != nil {
		s.RevertedChanges = len(t.Honesty.RejectedChanges)
	}
	if letter != nil {
		status := letter.Status
		s.CoverLetterStatus = &status
	}
	return s
}

// Tone is how a cover letter sounds.
type Tone string

// The tones.
const (
	ToneFormal   Tone = "formal"
	ToneFriendly Tone = "friendly"
	ToneConcise  Tone = "concise"
)

// Valid reports whether t is a known tone.
func (t Tone) Valid() bool { return t == ToneFormal || t == ToneFriendly || t == ToneConcise }

// Length is how long a cover letter is.
type Length string

// The lengths.
const (
	LengthShort  Length = "short"
	LengthMedium Length = "medium"
)

// Valid reports whether l is a known length.
func (l Length) Valid() bool { return l == LengthShort || l == LengthMedium }

// LetterContent is a cover letter's text.
type LetterContent struct {
	Greeting   string   `json:"greeting"`
	Paragraphs []string `json:"paragraphs"`
	Closing    string   `json:"closing"`
	Signature  string   `json:"signature"`
}

// Limits of a cover letter (the contract's CoverLetterContent states the same).
const (
	MaxLetterLine       = 200
	MaxLetterSignature  = 100
	MaxLetterParagraph  = 3000
	MaxLetterParagraphs = 12
)

// CoverLetter is the cover letter of a tailoring (one per tailoring; earlier texts are kept as
// revisions).
type CoverLetter struct {
	TailoringID   uuid.UUID
	OwnerID       uuid.UUID
	Status        Status
	Tone          Tone
	Length        Length
	Language      string
	Revision      int
	Content       *LetterContent
	Honesty       *HonestyReport
	ErrorCode     string
	Attempts      int
	NextAttemptAt time.Time
	LeaseUntil    *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// NewCoverLetter is a pending cover letter of a ready tailoring, in its language.
func NewCoverLetter(t Tailoring, tone Tone, length Length, now time.Time) CoverLetter {
	return CoverLetter{TailoringID: t.ID, OwnerID: t.OwnerID, Status: StatusPending, Tone: tone, Length: length,
		Language: t.Language, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
}

// LetterRevision is an earlier text of a cover letter.
type LetterRevision struct {
	ID          uuid.UUID
	TailoringID uuid.UUID
	OwnerID     uuid.UUID
	Revision    int
	Content     LetterContent
	SavedAt     time.Time
	ReplacedAt  time.Time
}

// OwnerIDFrom returns the owner id of the request's identity; false when anonymous or when the
// identity's id is not a UUID.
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

// MaxChangeLog bounds a tailoring's change log; the oldest entries go first.
const MaxChangeLog = 500

// AppendChanges adds changes to a log, keeping at most MaxChangeLog entries.
func AppendChanges(log []Change, changes ...Change) []Change {
	out := append(append([]Change{}, log...), changes...)
	if len(out) > MaxChangeLog {
		out = out[len(out)-MaxChangeLog:]
	}
	return out
}
