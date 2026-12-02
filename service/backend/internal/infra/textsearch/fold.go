// Package textsearch normalises text for simple accent- and case-insensitive search without
// Postgres extensions: values are folded in Go on write, search terms the same way on read.
package textsearch

import (
	"strings"
	"unicode"
)

var accents = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ä': 'a', 'ã': 'a', 'å': 'a',
	'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ò': 'o', 'ô': 'o', 'ö': 'o', 'ő': 'o', 'õ': 'o', 'ø': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u', 'ű': 'u',
	'ý': 'y', 'ÿ': 'y', 'ç': 'c', 'ñ': 'n', 'ß': 's',
}

// Fold lower-cases s, removes accents and collapses whitespace: "Árvíztűrő  Tükör" → "arvizturo tukor".
func Fold(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if plain, ok := accents[r]; ok {
			r = plain
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Words folds s and splits it into words, for "every word must match" searches.
func Words(s string) []string {
	return strings.Fields(Fold(s))
}

// LikePattern escapes a folded word for use in `LIKE '%' || pattern || '%' ESCAPE '\'`.
func LikePattern(word string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(word) + "%"
}

// Slugify folds s and joins its letters and digits with single dashes, for URLs and file names:
// "Übermachen S4 Konkurrenz" → "ubermachen-s4-konkurrenz", "Ryder-Graves" → "ryder-graves".
func Slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range Fold(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			continue
		}
		dash = true
	}
	return b.String()
}
