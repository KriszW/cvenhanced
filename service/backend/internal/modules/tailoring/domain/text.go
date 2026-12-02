package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Text is compared the same way everywhere in the honesty check: folded (lower case, accents
// removed, compatibility forms unified) and cut into word tokens. A token is a run of letters,
// digits, '+' and '#' (C++, C#), with a '.' kept between letters or digits (node.js, 3.11; a
// leading dot is dropped, so .NET reads "net"). Everything else separates tokens, so
// "event-driven" and "event driven" read the same.

// stripMarks is made for every call: a transform chain keeps state and must not be shared
// between goroutines (the job and the requests fold text at the same time).
func stripMarks() transform.Transformer {
	return transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
}

// Fold lower-cases s and removes accents: "Árvíztűrő" → "arvizturo".
func Fold(s string) string {
	out, _, err := transform.String(stripMarks(), s)
	if err != nil {
		out = s
	}
	return strings.ToLower(out)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '#'
}

// Tokens folds s and cuts it into word tokens.
func Tokens(s string) []string {
	folded := Fold(s)
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for i, r := range folded {
		switch {
		case isWordRune(r):
			cur.WriteRune(r)
		case r == '.':
			next, _ := utf8.DecodeRuneInString(folded[i+1:])
			if cur.Len() > 0 && (unicode.IsLetter(next) || unicode.IsDigit(next)) {
				cur.WriteRune(r)
				continue
			}
			flush()
		default:
			flush()
		}
	}
	flush()
	return out
}

// Corpus is a body of text cut into tokens, for "does this text contain that phrase" questions.
type Corpus struct {
	tokens []string
	at     map[string][]int
}

// NewCorpus cuts the texts into one corpus. Texts never run into each other: a phrase cannot
// start in one text and end in the next.
func NewCorpus(texts ...string) *Corpus {
	c := &Corpus{at: map[string][]int{}}
	for _, t := range texts {
		c.Add(t)
	}
	return c
}

// Add puts one more text into the corpus.
func (c *Corpus) Add(text string) {
	toks := Tokens(text)
	if len(toks) == 0 {
		return
	}
	if len(c.tokens) > 0 {
		c.tokens = append(c.tokens, "") // a separator no token equals
	}
	for _, t := range toks {
		c.at[t] = append(c.at[t], len(c.tokens))
		c.tokens = append(c.tokens, t)
	}
}

// HasPhrase reports whether the corpus contains the tokens of phrase in a row (whole words,
// folded). An empty phrase is never contained.
func (c *Corpus) HasPhrase(phrase string) bool {
	return c.hasTokens(Tokens(phrase))
}

func (c *Corpus) hasTokens(want []string) bool {
	if len(want) == 0 {
		return false
	}
	for _, start := range c.at[want[0]] {
		if start+len(want) > len(c.tokens) {
			continue
		}
		ok := true
		for j := 1; j < len(want); j++ {
			if c.tokens[start+j] != want[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// HasAllWords reports whether every token of text appears somewhere in the corpus.
func (c *Corpus) HasAllWords(text string) bool {
	toks := Tokens(text)
	if len(toks) == 0 {
		return false
	}
	for _, t := range toks {
		if len(c.at[t]) == 0 {
			return false
		}
	}
	return true
}

// MentionedTerms returns the terms whose tokens appear in a row in text.
func MentionedTerms(text string, terms []string) []string {
	c := NewCorpus(text)
	var out []string
	for _, term := range terms {
		if c.HasPhrase(term) {
			out = append(out, term)
		}
	}
	return out
}

// runeLen is the number of characters of s (the CV's limits count characters).
func runeLen(s string) int { return utf8.RuneCountInString(s) }

// baseLanguage is the base language of a BCP 47 tag in lower case ("en-GB" → "en").
func baseLanguage(tag string) string {
	base, _, _ := strings.Cut(strings.TrimSpace(tag), "-")
	return strings.ToLower(base)
}

// SameLanguage reports whether two tags name the same base language.
func SameLanguage(a, b string) bool { return baseLanguage(a) == baseLanguage(b) }

// uniqueFold keeps the first of each string that folds the same, trimmed, without empty or too long
// ones (over maxKeywordLen characters), at most maxItems.
func uniqueFold(items []string, maxItems int) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" || runeLen(s) > maxKeywordLen {
			continue
		}
		key := strings.Join(Tokens(s), " ")
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
		if len(out) == maxItems {
			break
		}
	}
	return out
}
