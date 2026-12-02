// Package extract holds the listings module's metadata extraction (D-14): pure functions, rules
// and an embedded dictionary, no LLM. Structured fields from the source (and schema.org JobPosting
// JSON-LD) win; keyword rules in English, Hungarian and German fill in the rest.
package extract

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// MaxDescriptionRunes caps a stored description (characters).
const MaxDescriptionRunes = 20_000

// Text turns a description into plain text: HTML is parsed (block elements become line breaks,
// list items "- " lines, scripts and styles are dropped, entities decoded); whitespace is
// collapsed (no empty lines); the result is cut at MaxDescriptionRunes.
func Text(s string, isHTML bool) string {
	if isHTML || looksLikeHTML(s) {
		s = htmlText(s)
		// Some sources escape their HTML once more ("&lt;p&gt;"): decoding leaves tags behind.
		if looksLikeHTML(s) {
			s = htmlText(s)
		}
	}
	return Truncate(collapse(s), MaxDescriptionRunes)
}

func looksLikeHTML(s string) bool {
	return strings.Contains(s, "</") || strings.Contains(s, "<br") || strings.Contains(s, "<p>")
}

var blockTags = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "ul": true, "ol": true, "h1": true, "h2": true, "h3": true,
	"h4": true, "h5": true, "h6": true, "tr": true, "table": true, "section": true, "article": true,
	"header": true, "footer": true, "blockquote": true, "pre": true, "hr": true,
}

func htmlText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b bytes.Buffer
	skip := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return b.String()
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			tag := string(name)
			switch {
			case tag == "script" || tag == "style":
				skip++
			case tag == "li":
				b.WriteString("\n- ")
			case blockTags[tag]:
				b.WriteString("\n")
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			tag := string(name)
			switch {
			case tag == "script" || tag == "style":
				if skip > 0 {
					skip--
				}
			case blockTags[tag]:
				b.WriteString("\n")
			}
		}
	}
}

// collapse turns runs of spaces into one, trims every line and drops empty lines.
func collapse(s string) string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		line = strings.Join(strings.FieldsFunc(line, unicode.IsSpace), " ")
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// Truncate cuts s to at most n characters (runes), never inside a character.
func Truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

// OneLine is a short plain-text field (title, company, location): HTML entities and tags removed,
// whitespace collapsed to single spaces.
func OneLine(s string) string {
	if strings.ContainsAny(s, "<&") {
		s = htmlText(s)
	}
	return strings.Join(strings.Fields(s), " ")
}
