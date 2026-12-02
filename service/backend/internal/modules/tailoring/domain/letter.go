package domain

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// A cover letter follows the same honesty principle as the tailored CV (D-09): it may use only
// facts of the CV. A letter has no original text to revert to, so a sentence with a number the CV
// does not have (rule c) or that names a skill the listing asks for and the CV lacks (rule d) is
// removed, and listed as a Finding; a greeting or closing that does so is cleared. A paragraph
// left empty goes; a letter left without paragraphs is not stored.

// LetterInput is what VerifyLetter checks.
type LetterInput struct {
	Content LetterContent
	// Main is the main CV the tailoring was made from; Tailored the tailored CV.
	Main     cvdoc.Document
	Tailored cvdoc.Document
	// Language is the letter's language.
	Language string
	GapTerms []string
}

// VerifyLetter returns the truthful letter and what was removed; ok is false when no paragraph
// is left.
func VerifyLetter(in LetterInput) (LetterContent, []Finding, bool) {
	numbers := DocumentNumbers(in.Main)
	for n := range DocumentNumbers(in.Tailored) {
		numbers[n] = true
	}
	cv := NewCorpus(append(DocumentTexts(in.Main), DocumentTexts(in.Tailored)...)...)
	var gaps []string
	for _, t := range in.GapTerms {
		if !cv.HasPhrase(t) {
			gaps = append(gaps, t)
		}
	}
	findings := []Finding{}
	check := func(text string) (Rule, []string) {
		if missing := numbers.Missing(text, in.Language); len(missing) > 0 {
			return RuleNewNumber, missing
		}
		if found := MentionedTerms(text, gaps); len(found) > 0 {
			return RuleGapSkillMentioned, found
		}
		return "", nil
	}
	line := func(field, text string, limit int) string {
		text = strings.TrimSpace(text)
		if runeLen(text) > limit {
			findings = append(findings, Finding{Rule: RuleTooLong, Section: "cover_letter", Field: field, After: text, Values: []string{}})
			return ""
		}
		if rule, values := check(text); rule != "" {
			findings = append(findings, Finding{Rule: rule, Section: "cover_letter", Field: field, After: text, Values: values})
			return ""
		}
		return text
	}

	out := LetterContent{
		Greeting:  line("greeting", in.Content.Greeting, MaxLetterLine),
		Closing:   line("closing", in.Content.Closing, MaxLetterLine),
		Signature: strings.TrimSpace(in.Content.Signature),
	}
	if runeLen(out.Signature) > MaxLetterSignature {
		out.Signature = string([]rune(out.Signature)[:MaxLetterSignature])
	}
	out.Paragraphs = []string{}
	for i, p := range in.Content.Paragraphs {
		field := fmt.Sprintf("paragraphs/%d", i)
		if len(out.Paragraphs) == MaxLetterParagraphs {
			findings = append(findings, Finding{Rule: RuleTooLong, Section: "cover_letter", Field: field, After: p, Values: []string{}})
			continue
		}
		var kept strings.Builder
		for _, sentence := range Sentences(p) {
			if rule, values := check(sentence); rule != "" {
				findings = append(findings, Finding{Rule: rule, Section: "cover_letter", Field: field, After: strings.TrimSpace(sentence), Values: values})
				continue
			}
			kept.WriteString(sentence)
		}
		text := strings.TrimSpace(kept.String())
		if text == "" {
			continue
		}
		if runeLen(text) > MaxLetterParagraph {
			findings = append(findings, Finding{Rule: RuleTooLong, Section: "cover_letter", Field: field, After: text, Values: []string{}})
			continue
		}
		out.Paragraphs = append(out.Paragraphs, text)
	}
	return out, findings, len(out.Paragraphs) > 0
}

// Sentences cuts a paragraph after '.', '!' or '?' (and closing quotes or brackets) followed by
// white space; each sentence keeps the white space after it, so joining them gives the paragraph.
func Sentences(p string) []string {
	rs := []rune(p)
	var out []string
	start := 0
	for i := 0; i < len(rs); i++ {
		if rs[i] != '.' && rs[i] != '!' && rs[i] != '?' && rs[i] != '…' {
			continue
		}
		j := i + 1
		for j < len(rs) && strings.ContainsRune(`"'”’)]»`, rs[j]) {
			j++
		}
		if j < len(rs) && !unicode.IsSpace(rs[j]) {
			continue
		}
		for j < len(rs) && unicode.IsSpace(rs[j]) {
			j++
		}
		out = append(out, string(rs[start:j]))
		start, i = j, j-1
	}
	if start < len(rs) {
		out = append(out, string(rs[start:]))
	}
	return out
}
