package domain

import (
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Text cleaning mirrors cleanText, cleanLine and isHttpUrl of extension/src/shared/listing.ts, so
// a listing reads the same whether the extension or the backend cleaned it. JavaScript counts and
// cuts strings in UTF-16 code units, and so do these functions (never splitting a character).

// isJSSpace is JavaScript's \s (and String.prototype.trim): WhiteSpace and LineTerminator.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u1680', '\u2028', '\u2029', '\u202f', '\u205f', '\u3000', '\ufeff':
		return true
	}
	return r >= '\u2000' && r <= '\u200a'
}

// isInlineSpace is the character class [\t\f\v\u00a0\u2000-\u200b\u202f\u205f\u3000 ] of cleanText.
func isInlineSpace(r rune) bool {
	switch r {
	case '\t', '\f', '\v', '\u00a0', '\u202f', '\u205f', '\u3000', ' ':
		return true
	}
	return r >= '\u2000' && r <= '\u200b'
}

func trimJS(s string) string { return strings.TrimFunc(s, isJSSpace) }

// units is how many UTF-16 code units r takes.
func units(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

// Len is the length of s in UTF-16 code units (JavaScript's String.length).
func Len(s string) int {
	n := 0
	for _, r := range s {
		n += units(r)
	}
	return n
}

// capUnits cuts s to at most max UTF-16 code units, at a character boundary.
func capUnits(s string, max int) string {
	n := 0
	for i, r := range s {
		if n+units(r) > max {
			return s[:i]
		}
		n += units(r)
	}
	return s
}

var (
	lineBreaks   = regexp.MustCompile(`\r\n?`)
	spacesAround = regexp.MustCompile(` *\n *`)
	manyBreaks   = regexp.MustCompile(`\n{3,}`)
)

// CleanText collapses runs of spaces and tabs, keeps single line breaks (at most one empty line),
// trims, and caps the length (cleanText).
func CleanText(value string, max int) string {
	text := lineBreaks.ReplaceAllString(toValidUTF8(value), "\n")
	var b strings.Builder
	inRun := false
	for _, r := range text {
		if isInlineSpace(r) {
			if !inRun {
				b.WriteByte(' ')
			}
			inRun = true
			continue
		}
		inRun = false
		b.WriteRune(r)
	}
	text = spacesAround.ReplaceAllString(b.String(), "\n")
	text = manyBreaks.ReplaceAllString(text, "\n\n")
	text = trimJS(text)
	if Len(text) > max {
		return strings.TrimRightFunc(capUnits(text, max), isJSSpace)
	}
	return text
}

// UncappedText cleans like CleanText without cutting, so a caller can refuse what is too long.
func UncappedText(value string) string { return CleanText(value, math.MaxInt) }

// CleanLine makes one-line text: every whitespace run becomes one space; trimmed and capped
// (cleanLine).
func CleanLine(value string, max int) string {
	var b strings.Builder
	inRun := false
	for _, r := range toValidUTF8(value) {
		if isJSSpace(r) {
			if !inRun {
				b.WriteByte(' ')
			}
			inRun = true
			continue
		}
		inRun = false
		b.WriteRune(r)
	}
	text := trimJS(b.String())
	if Len(text) > max {
		return strings.TrimRightFunc(capUnits(text, max), isJSSpace)
	}
	return text
}

func toValidUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, "\ufffd")
}

// IsHTTPURL reports whether value is an http or https address without credentials (isHttpUrl).
func IsHTTPURL(value string) bool {
	u, err := url.Parse(trimJS(value))
	if err != nil || u.Host == "" || u.Opaque != "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if u.User != nil {
		_, hasPassword := u.User.Password()
		if u.User.Username() != "" || hasPassword {
			return false
		}
	}
	return true
}

var languageTag = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)

// ValidLanguage reports whether tag looks like a BCP 47 language tag (the extension's check).
func ValidLanguage(tag string) bool { return languageTag.MatchString(tag) }

// ParseDate reads a date the extension sends (RFC 3339; a plain date is midnight UTC; a date and
// time without a zone is UTC). The result is UTC, at PostgreSQL's microsecond precision.
func ParseDate(value string) (time.Time, bool) {
	if Len(value) > MaxDate {
		return time.Time{}, false
	}
	value = trimJS(value)
	if value == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC().Truncate(time.Microsecond), true
		}
	}
	return time.Time{}, false
}
