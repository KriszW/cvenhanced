package suggesting

import (
	"regexp"
	"slices"
	"strings"
)

// placeholderPattern is a placeholder the owner fills in: square brackets around a short text,
// such as "[X%]", "[number]" or "[N users]".
var placeholderPattern = regexp.MustCompile(`\[[^\[\]\n]{1,40}\]`)

var digitRun = regexp.MustCompile(`\p{Nd}+`)

// Placeholders returns the placeholders of a proposal, each once, in order.
func Placeholders(proposed string) []string {
	var out []string
	for _, p := range placeholderPattern.FindAllString(proposed, -1) {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// IntroducesNumbers reports whether a proposal brings in a number the original does not have,
// outside a placeholder: "Cut costs by 30%" for "Cut costs" does, "Cut costs by [X%]" does not.
// Numbers are compared as runs of digits.
func IntroducesNumbers(original, proposed string) bool {
	have := map[string]bool{}
	for _, d := range digitRun.FindAllString(original, -1) {
		have[d] = true
	}
	for _, d := range digitRun.FindAllString(placeholderPattern.ReplaceAllString(proposed, " "), -1) {
		if !have[d] {
			return true
		}
	}
	return false
}

// HasPlaceholder reports whether text still holds one of the proposal's placeholders.
func HasPlaceholder(proposed, text string) bool {
	for _, p := range Placeholders(proposed) {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}
