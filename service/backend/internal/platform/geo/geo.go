// Package geo is the one shared model of places (general rules §5: one shared type per shared
// concept): countries with their ISO 3166-1 codes and names in English, Hungarian and German,
// regions and the countries they hold, standard UTC offsets, the structured remote scope of a
// listing (Scope) and a gazetteer of cities with coordinates.
//
// The listings module resolves what a posting says about places through it, and the alerts
// module answers its questions with the same data ("does a scope of EMEA allow HU?", "is
// Eisenstadt within 40 km of Sopron?"), so the two never disagree. The data files are generated
// from GeoNames (CC BY 4.0) by gen/ and embedded; see README.md.
package geo

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Fold is the comparison form of a place name (or any short text): lower case, accents removed
// (Kraków and Krakow, Győr and Gyor fold alike), letters such as ß, ł and ø spelled out,
// punctuation turned into spaces and runs of spaces collapsed.
func Fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	stripped, _, err := transform.String(t, s)
	if err != nil {
		stripped = s
	}
	var b strings.Builder
	space := true
	for _, r := range strings.ToLower(stripped) {
		if repl, ok := spelled[r]; ok {
			b.WriteString(repl)
			space = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Letters that do not decompose into a base letter plus a mark.
var spelled = map[rune]string{
	'ß': "ss", 'ł': "l", 'đ': "d", 'ø': "o", 'æ': "ae", 'œ': "oe", 'ı': "i", 'þ': "th", 'ð': "d",
}
