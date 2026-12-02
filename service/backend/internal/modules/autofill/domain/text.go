package domain

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Text is compared the same way everywhere in this package: folded (lower case, accents removed,
// ß as ss) and cut into word tokens of letters and digits. Attribute values (name, id) are also
// cut at camelCase, underscores, dashes and brackets: "jobApplication[first_name]" reads
// "job application first name".

// stripMarks is made for every call: a transform chain keeps state and must not be shared between
// goroutines.
func stripMarks() transform.Transformer {
	return transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
}

// Fold lower-cases s and removes accents: "Vezetéknév" → "vezeteknev", "Straße" → "strasse".
func Fold(s string) string {
	out, _, err := transform.String(stripMarks(), s)
	if err != nil {
		out = s
	}
	return strings.ReplaceAll(strings.ToLower(out), "ß", "ss")
}

// Tokens folds s and cuts it into words of letters and digits.
func Tokens(s string) []string {
	return strings.FieldsFunc(Fold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// AttrTokens cuts an attribute value (a name or an id) into words: camelCase humps, digits and
// every other character separate them.
func AttrTokens(s string) []string {
	var b strings.Builder
	var prev rune
	for i, r := range s {
		if i > 0 && unicode.IsUpper(r) && (unicode.IsLower(prev) || unicode.IsDigit(prev)) {
			b.WriteRune(' ')
		}
		if unicode.IsLetter(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
		prev = r
	}
	return Tokens(b.String())
}

// Normalise is the folded words of s joined by single spaces.
func Normalise(s string) string { return strings.Join(Tokens(s), " ") }

type patternKind int

const (
	// anywhere: the words in a row, anywhere in the text.
	anywhere patternKind = iota
	// whole: the text is exactly these words.
	whole
	// allOf: every word somewhere in the text, in any order.
	allOf
)

type patternToken struct {
	text   string
	prefix bool
}

// Pattern is a phrase looked for in a text's words. Written as a spec: "first name" (the words
// in a row, anywhere), "=name" (the whole text), "years+experience" (every word, any order); a
// word ending in "*" matches every word that starts with it ("telefon*" matches "telefonszam").
// Specs are folded like the texts, so they may be written with accents.
type Pattern struct {
	kind   patternKind
	tokens []patternToken
	// weight is how specific the pattern is: the characters of its words.
	weight int
	spec   string
}

// P parses a pattern spec (see Pattern); it panics on an empty one (patterns are package data).
func P(spec string) Pattern {
	p := Pattern{kind: anywhere, spec: spec}
	rest := spec
	if strings.HasPrefix(rest, "=") {
		p.kind, rest = whole, rest[1:]
	}
	sep := " "
	if strings.Contains(rest, "+") {
		p.kind, sep = allOf, "+"
	}
	for _, word := range strings.Split(rest, sep) {
		prefix := strings.HasSuffix(word, "*")
		word = strings.TrimSuffix(word, "*")
		toks := Tokens(word)
		for i, t := range toks {
			p.tokens = append(p.tokens, patternToken{text: t, prefix: prefix && i == len(toks)-1})
			p.weight += len(t)
		}
	}
	if len(p.tokens) == 0 {
		panic("autofill: empty pattern " + spec)
	}
	return p
}

// Ps parses several pattern specs.
func Ps(specs ...string) []Pattern {
	out := make([]Pattern, 0, len(specs))
	for _, s := range specs {
		out = append(out, P(s))
	}
	return out
}

func (t patternToken) matches(word string) bool {
	if t.prefix {
		return strings.HasPrefix(word, t.text)
	}
	return word == t.text
}

// Match reports whether the words contain the pattern.
func (p Pattern) Match(words []string) bool {
	switch p.kind {
	case whole:
		if len(words) != len(p.tokens) {
			return false
		}
		for i, t := range p.tokens {
			if !t.matches(words[i]) {
				return false
			}
		}
		return true
	case allOf:
		for _, t := range p.tokens {
			found := false
			for _, w := range words {
				if t.matches(w) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	for i := 0; i+len(p.tokens) <= len(words); i++ {
		ok := true
		for j, t := range p.tokens {
			if !t.matches(words[i+j]) {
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

// Whole reports whether the pattern must equal the whole text.
func (p Pattern) Whole() bool { return p.kind == whole }

// String is the pattern's spec.
func (p Pattern) String() string { return p.spec }

// bestMatch returns the most specific pattern of ps the words contain (weight 0: none).
func bestMatch(ps []Pattern, words []string) (Pattern, bool) {
	var best Pattern
	found := false
	for _, p := range ps {
		if p.Match(words) && (!found || p.weight > best.weight || (p.kind == whole && best.kind != whole && p.weight == best.weight)) {
			best, found = p, true
		}
	}
	return best, found
}

// anyMatch reports whether the words contain any of the patterns.
func anyMatch(ps []Pattern, words []string) bool {
	_, ok := bestMatch(ps, words)
	return ok
}
