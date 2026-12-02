// Package importing reads a CV file into a CV draft (D-06): the file's type from its content, the
// text of a PDF (Poppler pdftotext, with gopdf fallback) or a DOCX (its document.xml, read here),
// a JSON Resume mapped field by field,
// and the text structured by the AI gateway (task "candidate.import_structure") with a check that
// nothing is invented: companies, institutions, dates, numbers and contact details of the draft must
// occur in the text, or they are dropped and flagged. It also holds the rules that apply a draft to
// the main CV (replace, merge). Plain logic: no SQL, no HTTP.
package importing

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/textsearch"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
)

// Errors of reading a file.
var (
	// ErrUnsupported: not a PDF, a DOCX or a JSON document.
	ErrUnsupported = errors.New("the file is not a PDF, a DOCX or a JSON document")
	// ErrUnreadable: damaged, encrypted, or not a JSON Resume.
	ErrUnreadable = errors.New("the file could not be read")
	// ErrNoText: no text to import (a scanned PDF).
	ErrNoText = errors.New("the file has no text")
)

// MaxAIChars is how much of the text the AI is sent; a CV is far shorter.
const MaxAIChars = 60_000

// minTextChars is the least text (letters and digits) a file must have to be imported.
const minTextChars = 20

// Text is what a PDF or DOCX holds: its text, one line per paragraph or visual line, and the link
// targets it carries (PDF link annotations, DOCX hyperlinks), which are not part of the text.
type Text struct {
	Body  string
	Links []string
	// Pages is the number of pages of a PDF (0: unknown).
	Pages int
}

// Stats counts the text (never stores it).
func (t Text) Stats() domain.TextStats {
	lines := 0
	for _, l := range strings.Split(t.Body, "\n") {
		if strings.TrimSpace(l) != "" {
			lines++
		}
	}
	return domain.TextStats{
		Characters: utf8.RuneCountInString(t.Body),
		Words:      len(strings.Fields(t.Body)),
		Lines:      lines,
		Pages:      t.Pages,
		Truncated:  utf8.RuneCountInString(t.Body) > MaxAIChars,
	}
}

// cleanLines tidies extracted lines: control characters and odd spaces become plain spaces, runs of
// spaces collapse, empty lines in a row collapse to one, and the whole is trimmed.
func cleanLines(lines []string) string {
	var out []string
	blank := false
	for _, l := range lines {
		l = cleanLine(l)
		if l == "" {
			if !blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

var ligatureReplacer = strings.NewReplacer(
	"\ufb00", "ff",
	"\ufb01", "fi",
	"\ufb02", "fl",
	"\ufb03", "ffi",
	"\ufb04", "ffl",
	"\ufb05", "st",
	"\ufb06", "st",
)

func expandLigatures(s string) string {
	return ligatureReplacer.Replace(s)
}

func cleanLine(s string) string {
	s = expandLigatures(s)
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		// Drop invisible format/control smuggling characters: soft hyphens, zero-width spaces and
		// joiners, BOM, bidi overrides (U+202A-U+202E, U+2066-U+2069), and the Unicode Tags block
		// (U+E0000-U+E007F) commonly used for invisible prompt-injection smuggling.
		case unicode.Is(unicode.Cf, r) || (r >= 0xE0000 && r <= 0xE007F):
			continue
		case unicode.IsSpace(r) || unicode.IsControl(r) || r == utf8.RuneError:
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// hasText reports whether s has enough letters and digits to be worth importing.
func hasText(s string) bool {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
			if n >= minTextChars {
				return true
			}
		}
	}
	return false
}

// truncateRunes cuts s to at most n characters.
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n])
}

// normalise folds case and accents (textsearch.Fold) and turns every run of characters that are not
// letters or digits into one space, so "ACME Kft." and "Acme  kft" compare equal.
func normalise(s string) string {
	folded := textsearch.Fold(expandLigatures(s))
	var b strings.Builder
	space := false
	for _, r := range folded {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
			continue
		}
		space = true
	}
	return b.String()
}
