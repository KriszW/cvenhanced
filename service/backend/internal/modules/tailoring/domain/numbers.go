package domain

import (
	"strings"
	"unicode"
)

// Numbers are the most common invented fact ("cut latency by 60%" when the CV says 40%), so a
// rephrased text may only use numbers its source has (rule c of D-09). A number is compared by
// value, not by how it is written: thousands separators (3,000 · 3 000 · 3.000) and decimal commas
// (1,5) are read per the text's language, leading zeros and trailing decimal zeros are dropped,
// and an ordinal ending (1st, 2nd) is ignored. Digits glued to letters are compared as the whole
// term ("p95", "s3", "ipv6"). Number words (nine, kilenc, neun, …) count as their value; words
// that are also an article or another common word ("one", "egy", "ein", "hét") are read in the
// source but not looked for in the rephrased text.

// NumberSet is the set of numbers a text may use.
type NumberSet map[string]bool

// Add puts the numbers of text (written in lang) into the set.
func (s NumberSet) Add(text, lang string) {
	for _, n := range extractNumbers(text, lang, true) {
		s[n] = true
	}
}

// NumbersOf is the set of numbers of the texts.
func NumbersOf(lang string, texts ...string) NumberSet {
	s := NumberSet{}
	for _, t := range texts {
		s.Add(t, lang)
	}
	return s
}

// Missing returns the numbers of text (written in lang) that are not in the set, in order, once.
func (s NumberSet) Missing(text, lang string) []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range extractNumbers(text, lang, false) {
		if !s[n] && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// ExtractNumbers returns the numbers of text, canonical, in order (for tests and reports).
func ExtractNumbers(text, lang string) []string { return extractNumbers(text, lang, false) }

func isSpaceSep(r rune) bool {
	return r == ' ' || r == '\u00a0' || r == '\u202f' || r == '\'' || r == '\u2009'
}

func extractNumbers(text, lang string, source bool) []string {
	var out []string
	rs := []rune(text)
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case unicode.IsDigit(r):
			// A token with letters glued to digits is a term ("p95", "ipv6", "1st").
			start := i
			for start > 0 && unicode.IsLetter(rs[start-1]) {
				start--
			}
			end, raw := scanNumber(rs, i)
			suffixEnd := end
			for suffixEnd < len(rs) && unicode.IsLetter(rs[suffixEnd]) {
				suffixEnd++
			}
			prefix, suffix := string(rs[start:i]), strings.ToLower(string(rs[end:suffixEnd]))
			switch {
			case prefix == "" && (suffix == "" || isOrdinalSuffix(suffix, lang)):
				out = append(out, canonicalNumbers(raw, lang)...)
			default:
				out = append(out, Fold(string(rs[start:suffixEnd])))
			}
			i = suffixEnd
		case unicode.IsLetter(r):
			j := i
			for j < len(rs) && unicode.IsLetter(rs[j]) {
				j++
			}
			if j < len(rs) && unicode.IsDigit(rs[j]) {
				i = j // the digits pick the letters up again as a prefix
				continue
			}
			if v, ok := numberWord(strings.ToLower(string(rs[i:j])), lang, source); ok {
				out = append(out, v)
			}
			i = j
		default:
			i++
		}
	}
	return out
}

// scanNumber reads digits with their separators from rs[i]; it returns where they end and the
// raw text (separators kept, spaces only as thousands separators: one space and three digits).
func scanNumber(rs []rune, i int) (int, string) {
	var b strings.Builder
	j := i
	for j < len(rs) {
		r := rs[j]
		switch {
		case unicode.IsDigit(r):
			b.WriteRune(r)
			j++
		case (r == '.' || r == ',') && j+1 < len(rs) && unicode.IsDigit(rs[j+1]):
			b.WriteRune(r)
			j++
		case isSpaceSep(r) && groupOfThree(rs, j+1) && digitsBefore(rs, j) <= 3:
			b.WriteRune(' ')
			j++
		default:
			return j, b.String()
		}
	}
	return j, b.String()
}

// groupOfThree reports whether rs[j:] starts with exactly three digits.
func groupOfThree(rs []rune, j int) bool {
	if j+3 > len(rs) {
		return false
	}
	for k := j; k < j+3; k++ {
		if !unicode.IsDigit(rs[k]) {
			return false
		}
	}
	return j+3 == len(rs) || !unicode.IsDigit(rs[j+3])
}

// digitsBefore counts the digits right before rs[j] (back to a separator).
func digitsBefore(rs []rune, j int) int {
	n := 0
	for k := j - 1; k >= 0 && unicode.IsDigit(rs[k]); k-- {
		n++
	}
	return n
}

// canonicalNumbers turns one scanned run into its number(s): "3,000" → 3000, "1,5" (de) → 1.5,
// "1,2,3" (a list) → 1, 2, 3.
func canonicalNumbers(raw, lang string) []string {
	raw = strings.ReplaceAll(raw, " ", "")
	hasDot, hasComma := strings.Contains(raw, "."), strings.Contains(raw, ",")
	switch {
	case hasDot && hasComma:
		decimal := ","
		if strings.LastIndex(raw, ".") > strings.LastIndex(raw, ",") {
			decimal = "."
		}
		thousands := map[string]string{".": ",", ",": "."}[decimal]
		raw = strings.ReplaceAll(raw, thousands, "")
		return []string{canonicalValue(strings.Replace(raw, decimal, ".", 1))}
	case hasComma:
		return splitSeparated(raw, ",", commaIsDecimal(lang))
	case hasDot:
		return splitSeparated(raw, ".", !dotIsThousands(lang))
	}
	return []string{canonicalValue(raw)}
}

// commaIsDecimal: languages that write 1,5 for one and a half.
func commaIsDecimal(lang string) bool {
	switch baseLanguage(lang) {
	case "en", "ja", "zh", "ko", "he", "th":
		return false
	}
	return true
}

// dotIsThousands: languages that write 3.000 for three thousand.
func dotIsThousands(lang string) bool { return commaIsDecimal(lang) }

// splitSeparated reads a run with one kind of separator: groups of three after the first are
// thousands; otherwise one separator is the decimal mark (when the language uses it so) and more
// of them make a list.
func splitSeparated(raw, sep string, sepIsDecimal bool) []string {
	parts := strings.Split(raw, sep)
	grouped := len(parts[0]) >= 1 && len(parts[0]) <= 3
	for _, p := range parts[1:] {
		if len(p) != 3 {
			grouped = false
		}
	}
	switch {
	case len(parts) == 2 && sepIsDecimal:
		return []string{canonicalValue(parts[0] + "." + parts[1])}
	case grouped:
		return []string{canonicalValue(strings.Join(parts, ""))}
	case len(parts) == 2:
		return []string{canonicalValue(parts[0] + "." + parts[1])}
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, canonicalValue(p))
	}
	return out
}

// canonicalValue drops leading zeros and trailing decimal zeros: "007" → "7", "1.50" → "1.5",
// "2.0" → "2".
func canonicalValue(v string) string {
	intPart, frac, hasFrac := strings.Cut(v, ".")
	intPart = strings.TrimLeft(intPart, "0")
	if intPart == "" {
		intPart = "0"
	}
	if hasFrac {
		frac = strings.TrimRight(frac, "0")
		if frac != "" {
			return intPart + "." + frac
		}
	}
	return intPart
}

func isOrdinalSuffix(s, lang string) bool {
	switch baseLanguage(lang) {
	case "en":
		return s == "st" || s == "nd" || s == "rd" || s == "th"
	}
	return false
}

// Number words per language. ambiguous ones are also an article or another common word.
var numberWords = map[string]map[string]string{
	"en": {
		"zero": "0", "one": "1", "two": "2", "three": "3", "four": "4", "five": "5", "six": "6", "seven": "7",
		"eight": "8", "nine": "9", "ten": "10", "eleven": "11", "twelve": "12", "thirteen": "13", "fourteen": "14",
		"fifteen": "15", "sixteen": "16", "seventeen": "17", "eighteen": "18", "nineteen": "19", "twenty": "20",
		"thirty": "30", "forty": "40", "fifty": "50", "sixty": "60", "seventy": "70", "eighty": "80", "ninety": "90",
		"hundred": "100", "thousand": "1000", "million": "1000000", "dozen": "12", "once": "1", "twice": "2",
		"double": "2", "triple": "3", "first": "1", "second": "2", "third": "3",
	},
	"hu": {
		"nulla": "0", "egy": "1", "kettő": "2", "két": "2", "három": "3", "négy": "4", "öt": "5", "hat": "6",
		"hét": "7", "nyolc": "8", "kilenc": "9", "tíz": "10", "húsz": "20", "harminc": "30", "negyven": "40",
		"ötven": "50", "hatvan": "60", "hetven": "70", "nyolcvan": "80", "kilencven": "90", "száz": "100",
		"ezer": "1000", "millió": "1000000", "tizenkét": "12", "tizenkettő": "12", "egyszer": "1", "kétszer": "2",
		"kétszeres": "2", "háromszor": "3",
	},
	"de": {
		"null": "0", "eins": "1", "ein": "1", "eine": "1", "zwei": "2", "drei": "3", "vier": "4", "fünf": "5",
		"sechs": "6", "sieben": "7", "acht": "8", "neun": "9", "zehn": "10", "elf": "11", "zwölf": "12",
		"zwanzig": "20", "dreißig": "30", "vierzig": "40", "fünfzig": "50", "hundert": "100", "tausend": "1000",
		"million": "1000000", "doppelt": "2", "dutzend": "12",
	},
}

var ambiguousNumberWords = map[string]map[string]bool{
	"en": {"one": true, "first": true, "second": true, "once": true, "double": true},
	"hu": {"egy": true, "hét": true, "egyszer": true},
	"de": {"ein": true, "eine": true, "eins": true, "acht": true, "elf": true},
}

// numberWord is the value of a number word of lang; ambiguous words count only in a source text.
func numberWord(word, lang string, source bool) (string, bool) {
	base := baseLanguage(lang)
	v, ok := numberWords[base][word]
	if !ok {
		return "", false
	}
	if !source && ambiguousNumberWords[base][word] {
		return "", false
	}
	return v, true
}
