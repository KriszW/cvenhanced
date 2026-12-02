package domain

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

// Limits of a saved answer (the contract states them too).
const (
	MaxQuestionChars = 1000
	MaxAnswerChars   = 10000
	MaxTags          = 20
	MaxTagChars      = 50
)

// AnswerInput is a question and its answer as the owner saves them.
type AnswerInput struct {
	Question string
	Answer   string
	Language string
	Tags     []string
}

// NormaliseAnswerInput trims the texts and the tags (dropping empty and repeated tags, compared
// without case) and returns the field errors of what is still wrong (pointers into the body).
func NormaliseAnswerInput(in *AnswerInput) []apierrors.FieldError {
	in.Question = strings.TrimSpace(in.Question)
	in.Answer = strings.TrimSpace(in.Answer)
	in.Language = strings.TrimSpace(in.Language)
	var tags []string
	seen := map[string]bool{}
	for _, t := range in.Tags {
		t = strings.TrimSpace(t)
		if t == "" || seen[strings.ToLower(t)] {
			continue
		}
		seen[strings.ToLower(t)] = true
		tags = append(tags, t)
	}
	if tags == nil {
		tags = []string{}
	}
	in.Tags = tags
	var errs []apierrors.FieldError
	add := func(field, reason string) {
		errs = append(errs, apierrors.FieldError{Location: "body", Field: field, Reason: reason})
	}
	switch {
	case in.Question == "":
		add("/question", "must not be blank")
	case utf8.RuneCountInString(in.Question) > MaxQuestionChars:
		add("/question", fmt.Sprintf("is longer than %d characters", MaxQuestionChars))
	case QuestionKey(in.Question) == "":
		add("/question", "has no words")
	}
	switch {
	case in.Answer == "":
		add("/answer", "must not be blank")
	case utf8.RuneCountInString(in.Answer) > MaxAnswerChars:
		add("/answer", fmt.Sprintf("is longer than %d characters", MaxAnswerChars))
	}
	if len(tags) > MaxTags {
		add("/tags", fmt.Sprintf("has more than %d tags", MaxTags))
	}
	for i, t := range tags {
		if utf8.RuneCountInString(t) > MaxTagChars {
			add(fmt.Sprintf("/tags/%d", i), fmt.Sprintf("is longer than %d characters", MaxTagChars))
		}
	}
	return errs
}

// LearnOutcome is what "Save answers" does with one question.
type LearnOutcome string

// The outcomes of a question sent by "Save answers".
const (
	LearnKeep          LearnOutcome = "keep"
	LearnDropSensitive LearnOutcome = "dropped_sensitive"
	LearnDropProfile   LearnOutcome = "dropped_profile"
	LearnDropEmpty     LearnOutcome = "dropped_empty"
)

// LearnDecision says whether the answer to a form's question may be kept in the library: never
// a sensitive question's (D-17), nor one the profile or the CV answers anyway (name, e-mail, …),
// nor an empty one.
func LearnDecision(question, answer string, t FieldType) LearnOutcome {
	question, answer = strings.TrimSpace(question), strings.TrimSpace(answer)
	if answer == "" || QuestionKey(question) == "" {
		return LearnDropEmpty
	}
	f := Field{Label: question, Type: t}
	if _, ok := ClassifySensitive(f); ok {
		return LearnDropSensitive
	}
	k, _ := classifyKind(f)
	switch k {
	case KindUnknown, KindHowDidYouHear, KindCoverLetterText, KindCitizenship, KindCurrentSalary, KindOtherPerson:
		return LearnKeep
	case KindYearsExperience:
		if !generalExperienceQuestion(f) {
			return LearnKeep // "Years of experience with Go": the CV's dates cannot answer it
		}
	}
	return LearnDropProfile
}
