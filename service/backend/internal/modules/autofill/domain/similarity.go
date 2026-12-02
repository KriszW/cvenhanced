package domain

import (
	"slices"
	"strings"
	"unicode"
)

// The answer library finds a saved answer for a question by its words: the questions are folded,
// the common words of English, Hungarian and German are left out, and two questions are compared
// by the words they have in common: the mean of the shared words' share of all the words (Dice's
// coefficient) and of the shorter question's words (the overlap coefficient), so a short saved
// question still matches a longer wording of it. The same words in the same order is the fast
// path: the question key. Names in a question ("…at Acme", "…with Kubernetes", written with a
// capital inside the sentence) must be the same in both, so an answer about one company or one
// tool is never reused for another.

// Similarity thresholds.
const (
	// MatchSimilarity is the least similarity for which a saved answer is used.
	MatchSimilarity = 0.6
	// SureSimilarity is the least similarity for which it is used without asking for a look.
	SureSimilarity = 0.85
)

var stopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an the of to for in on at by with and or your you do does did are is was were be been what which
		how why please our this that it as from have has will would can could i me my we us if any there their they
		about tell describe give provide list enter
		az es vagy hogy mi milyen miert hogyan kerjuk kerem te on van vane is be ki mit mik mennyi kell lenne rol rel nal
		ban ben nak nek ad adja add meg irja ird le
		der die das den dem des ein eine einen einem und oder ihr ihre ihren sie bitte was wie warum welche welcher wir uns
		mit fur von zu im am ist sind haben hat bei auf an aus geben beschreiben`) {
		stopWords[w] = true
	}
}

// contentWords are a question's folded words without the common ones.
func contentWords(question string) []string {
	var out []string
	for _, w := range Tokens(question) {
		if !stopWords[w] {
			out = append(out, w)
		}
	}
	return out
}

// QuestionKey is the normalised form of a question: its content words in order. Two questions
// with the same key are the same question (the library keeps one answer per key, and looks the
// key up before comparing words).
func QuestionKey(question string) string {
	words := contentWords(question)
	if len(words) == 0 {
		words = Tokens(question)
	}
	return strings.Join(words, " ")
}

// Similarity is how alike two questions are, 0 to 1 (1 for the same key).
func Similarity(a, b string) float64 {
	ka, kb := QuestionKey(a), QuestionKey(b)
	if ka == "" || kb == "" {
		return 0
	}
	if !slices.Equal(nameWords(a), nameWords(b)) {
		return 0
	}
	if ka == kb {
		return 1
	}
	sa, sb := wordSet(strings.Fields(ka)), wordSet(strings.Fields(kb))
	shared := 0
	for w := range sa {
		if sb[w] {
			shared++
		}
	}
	dice := 2 * float64(shared) / float64(len(sa)+len(sb))
	overlap := float64(shared) / float64(min(len(sa), len(sb)))
	return (dice + overlap) / 2
}

func wordSet(words []string) map[string]bool {
	s := map[string]bool{}
	for _, w := range words {
		s[w] = true
	}
	return s
}

// commonCapitalised are words written with a capital inside a question that are not names.
var commonCapitalised = map[string]bool{"i": true, "sie": true, "ihr": true, "ihre": true, "ihnen": true, "on": true,
	"ont": true, "onnek": true, "onnel": true, "ok": true, "cv": true, "eu": true}

// nameWords are the folded words written with a capital inside the question (not its first
// word), sorted: company, product and tool names.
func nameWords(question string) []string {
	var out []string
	first := true
	for _, field := range strings.FieldsFunc(question, func(r rune) bool { return unicode.IsSpace(r) || r == '/' || r == '(' || r == ')' }) {
		word := strings.TrimFunc(field, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '#' })
		if word == "" {
			continue
		}
		wasFirst := first
		first = strings.ContainsAny(field[len(field)-1:], ".?!:")
		if wasFirst {
			continue
		}
		r := []rune(word)
		if !unicode.IsUpper(r[0]) {
			continue
		}
		folded := Fold(word)
		if commonCapitalised[folded] || stopWords[folded] {
			continue
		}
		out = append(out, folded)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// LibraryMatch is the best saved answer for a question.
type LibraryMatch struct {
	Answer     Answer
	Similarity float64
}

// BestAnswer finds the saved answer for a question: the same key first, else the most similar at
// MatchSimilarity or above. An answer written in another language than the form (both known) is
// never used.
func BestAnswer(question, lang string, answers []Answer, byKey map[string]int) (LibraryMatch, bool) {
	if strings.TrimSpace(question) == "" {
		return LibraryMatch{}, false
	}
	usable := func(a Answer) bool {
		return a.Language == "" || lang == "" || baseLanguage(a.Language) == baseLanguage(lang)
	}
	if i, ok := byKey[QuestionKey(question)]; ok && usable(answers[i]) && slices.Equal(nameWords(question), nameWords(answers[i].Question)) {
		return LibraryMatch{Answer: answers[i], Similarity: 1}, true
	}
	best, bestScore := -1, 0.0
	for i, a := range answers {
		if !usable(a) {
			continue
		}
		if s := Similarity(question, a.Question); s > bestScore {
			best, bestScore = i, s
		}
	}
	if best < 0 || bestScore < MatchSimilarity {
		return LibraryMatch{}, false
	}
	return LibraryMatch{Answer: answers[best], Similarity: bestScore}, true
}

// IndexAnswers maps question keys to the answers' positions.
func IndexAnswers(answers []Answer) map[string]int {
	m := make(map[string]int, len(answers))
	for i, a := range answers {
		if _, taken := m[a.QuestionKey]; !taken {
			m[a.QuestionKey] = i
		}
	}
	return m
}
