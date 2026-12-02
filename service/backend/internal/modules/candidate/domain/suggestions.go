package domain

import (
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Statuses of an analysis run and of its AI part.
const (
	RunPending = "pending"
	RunReady   = "ready"

	AIPending       = "pending"
	AIReady         = "ready"
	AIFailed        = "failed"
	AINotConfigured = "not_configured"
)

// Sources of a suggestion.
const (
	SourceAI    = "ai"
	SourceCheck = "check"
)

// States of a suggestion.
const (
	SuggestionOpen      = "open"
	SuggestionAccepted  = "accepted"
	SuggestionDismissed = "dismissed"
)

// SuggestionRun is one analysis of the main CV (D-10): the checks that need no AI at once, the AI's
// suggestions when it has answered.
type SuggestionRun struct {
	ID      uuid.UUID
	OwnerID uuid.UUID
	Status  string
	// AIStatus is the AI part's status; AIError the catalogue name of why it failed.
	AIStatus string
	AIError  string
	// Locale is the language of the AI's explanations.
	Locale string
	// CVRevision is the main CV revision analysed (0: the sample).
	CVRevision int
	// Document is what the AI analyses; cleared once it has answered.
	Document *cvdoc.Document
	Items    []Suggestion
	Dropped  SuggestionsDropped
	// CreatedAt and CompletedAt (nil while the AI is working).
	CreatedAt   time.Time
	CompletedAt *time.Time
	LeaseUntil  *time.Time
	Attempts    int
}

// Suggestion is one improvement for one field of the main CV.
type Suggestion struct {
	Source      string     `json:"source"`
	ItemID      *uuid.UUID `json:"item_id"`
	Section     string     `json:"section"`
	Field       string     `json:"field"`
	Kind        string     `json:"kind"`
	MessageCode string     `json:"message_code"`
	Original    string     `json:"original"`
	Proposed    *string    `json:"proposed"`
	Rationale   *string    `json:"rationale"`
	Applicable  bool       `json:"applicable"`
	State       string     `json:"state"`
	FinalText   *string    `json:"final_text"`
	DecidedAt   *time.Time `json:"decided_at"`
}

// SuggestionsDropped counts the AI's suggestions the checks left out.
type SuggestionsDropped struct {
	// UnknownField: about an item or field the CV does not have.
	UnknownField int `json:"unknown_field"`
	// NewNumbers: proposals removed because they brought in numbers the original does not have.
	NewNumbers int `json:"new_numbers"`
}

// Lease is how long a worker may hold a claimed import or analysis; MaxAttempts how often one is
// claimed before it fails.
const (
	Lease       = 5 * time.Minute
	MaxAttempts = 3
)
