package domain

import (
	"slices"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

// AnswerRecord is what the audit log keeps of a saved answer: never its question or its text.
type AnswerRecord struct {
	Origin        Origin   `json:"origin"`
	Language      string   `json:"language,omitempty"`
	Tags          int      `json:"tags"`
	Retired       bool     `json:"retired,omitempty"`
	ChangedFields []string `json:"changed_fields,omitempty"`
}

// RecordOf is an answer's audit record.
func RecordOf(a Answer) AnswerRecord {
	return AnswerRecord{Origin: a.Origin, Language: a.Language, Tags: len(a.Tags), Retired: a.RetiredAt != nil}
}

// CheckQuestion refuses a sensitive question (D-17: such questions are never filled, so their
// answers are never kept).
func CheckQuestion(question string) error {
	if c, ok := SensitiveQuestion(question); ok {
		return apierrors.AutofillSensitiveQuestion.WithDetails(map[string]any{"category": string(c)})
	}
	return nil
}

// ChangedAnswerFields names what an edit changed (for the audit record, never the values).
func ChangedAnswerFields(before, after Answer) []string {
	var out []string
	if before.Question != after.Question {
		out = append(out, "question")
	}
	if before.Answer != after.Answer {
		out = append(out, "answer")
	}
	if before.Language != after.Language {
		out = append(out, "language")
	}
	if !slices.Equal(before.Tags, after.Tags) {
		out = append(out, "tags")
	}
	return out
}
