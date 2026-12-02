package importing

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/textsearch"
)

// checker answers "does the file's text contain this?" for the honesty check of an AI draft. Every
// comparison is on normalised text (case, accents, punctuation and spacing ignored) and on whole
// words, so "ACME Kft." matches "Acme kft" but "Acme" does not match "Acmesoft".
type checker struct {
	words    string   // " " + normalise(text) + " "
	segments []string // folded alphanumeric segments split on punctuation, digits and case transitions
	lower    string   // the text and the link targets in lower case, for e-mail and web addresses
	links    []string // the link targets, as comparable addresses
	numbers  map[string]bool
	digits   []string // each line's digits, for phone numbers
	tokens   []string // the text's folded tokens, for dates
}

// maxInterleaveGap bounds how many segments from another column may sit between consecutive words
// of a line-wrapped multi-word phrase (e.g. a narrow sidebar skill wrapped across two lines).
const maxInterleaveGap = 30

var (
	numberPattern = regexp.MustCompile(`\p{Nd}+(?:[.,]\p{Nd}+)*`)
	// groupedNumber is a number with spaces between groups of three ("1 200 000").
	groupedNumber = regexp.MustCompile(`\p{Nd}{1,3}(?:[ \x{00a0}\x{202f}]\p{Nd}{3})+`)
	yearPattern   = regexp.MustCompile(`^(19|20)\d{2}$`)
)

func newChecker(t Text) *checker {
	c := &checker{
		words:    " " + normalise(t.Body) + " ",
		segments: segmentWords(t.Body),
		lower:    strings.ToLower(t.Body + "\n" + strings.Join(t.Links, "\n")),
		numbers:  map[string]bool{},
	}
	for _, l := range t.Links {
		c.links = append(c.links, comparableURL(l))
	}
	for _, n := range numbers(t.Body) {
		c.numbers[n] = true
	}
	for _, g := range groupedNumber.FindAllString(t.Body, -1) {
		c.numbers[strings.Map(keepDigits, g)] = true
	}
	for _, line := range strings.Split(t.Body, "\n") {
		if d := strings.Map(keepDigits, line); d != "" {
			c.digits = append(c.digits, d)
		}
	}
	c.tokens = strings.FieldsFunc(textsearch.Fold(t.Body), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return c
}

func keepDigits(r rune) rune {
	if unicode.IsDigit(r) {
		return r
	}
	return -1
}

// numbers are the number tokens of s, with their separators removed ("1,200" → "1200").
func numbers(s string) []string {
	var out []string
	for _, n := range numberPattern.FindAllString(s, -1) {
		out = append(out, strings.Map(keepDigits, n))
	}
	return out
}

// has reports whether the text holds s as a whole run of words, tolerating common PDF text
// extraction artefacts: kerning splits inside words ("Microsof t Azure" vs "Microsoft Azure"),
// glued icon-bullet glyphs / skill badges / dates ("lAWS", "AWSRabbitMQ", "Acme2024"), and
// line-wrapped multi-word phrases interleaved across columns. Partial sub-word matches inside a
// single word ("Acm" in "ACME", "Acme" in "Acmesoft") are still rejected.
func (c *checker) has(s string) bool {
	n := normalise(s)
	if n == "" {
		return false
	}
	if strings.Contains(c.words, " "+n+" ") {
		return true
	}
	compact := strings.ReplaceAll(n, " ", "")
	if start, _ := matchSegmentsFrom(c.segments, 0, compact); start >= 0 {
		return true
	}
	words := strings.Fields(n)
	if len(words) < 2 {
		return false
	}
	return matchWordsNearby(c.segments, words, maxInterleaveGap)
}

// segmentWords splits s into folded alphanumeric segments at whitespace, punctuation, letter/digit
// transitions and camelCase/acronym boundaries (e.g. "lAWS" -> ["l", "aws"],
// "AWSRabbitMQ" -> ["aws", "rabbit", "mq"], "Acme2024" -> ["acme", "2024"]).
func segmentWords(s string) []string {
	runes := []rune(expandLigatures(s))
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) == 0 {
			return
		}
		if seg := normalise(string(cur)); seg != "" {
			out = append(out, strings.Fields(seg)...)
		}
		cur = cur[:0]
	}
	for i, r := range runes {
		isLetter := unicode.IsLetter(r)
		isDigit := unicode.IsDigit(r)
		if !isLetter && !isDigit {
			flush()
			continue
		}
		if len(cur) > 0 {
			prev := cur[len(cur)-1]
			prevLetter := unicode.IsLetter(prev)
			prevDigit := unicode.IsDigit(prev)
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			switch {
			case prevLetter != isLetter || prevDigit != isDigit:
				flush()
			case unicode.IsLower(prev) && unicode.IsUpper(r):
				flush()
			case unicode.IsUpper(prev) && unicode.IsUpper(r) && nextLower:
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return out
}

// matchSegmentsFrom finds the earliest index >= from where one or more consecutive whole segments
// concatenate to target. Returns (start, end) or (-1, -1).
func matchSegmentsFrom(segments []string, from int, target string) (int, int) {
	if target == "" {
		return -1, -1
	}
	for i := from; i < len(segments); i++ {
		if !strings.HasPrefix(target, segments[i]) {
			continue
		}
		pos := len(segments[i])
		j := i + 1
		for pos < len(target) && j < len(segments) && strings.HasPrefix(target[pos:], segments[j]) {
			pos += len(segments[j])
			j++
		}
		if pos == len(target) {
			return i, j
		}
	}
	return -1, -1
}

// matchWordsNearby reports whether every word in words matches whole segment runs in order, with
// at most maxGap segments between consecutive words (for multi-word phrases wrapped across lines
// in a multi-column PDF).
func matchWordsNearby(segments, words []string, maxGap int) bool {
	for start := 0; start < len(segments); {
		firstStart, cursor := matchSegmentsFrom(segments, start, words[0])
		if firstStart < 0 {
			return false
		}
		matched := true
		for _, w := range words[1:] {
			nextStart, nextEnd := matchSegmentsFrom(segments, cursor, w)
			if nextStart < 0 || nextStart-cursor > maxGap {
				matched = false
				break
			}
			cursor = nextEnd
		}
		if matched {
			return true
		}
		start = firstStart + 1
	}
	return false
}

// legalForms are company-form words the AI may add or drop ("Kft.", "GmbH", "Inc.").
var legalForms = map[string]bool{
	"ltd": true, "limited": true, "inc": true, "llc": true, "plc": true, "corp": true, "corporation": true, "co": true,
	"gmbh": true, "ag": true, "kg": true, "se": true, "sa": true, "sarl": true, "srl": true, "bv": true, "nv": true,
	"kft": true, "zrt": true, "nyrt": true, "bt": true, "rt": true, "ev": true, "oy": true, "ab": true, "as": true,
}

// hasOrganisation is has, also with the company form left off: "Acme Kft." matches "Acme".
func (c *checker) hasOrganisation(s string) bool {
	if c.has(s) {
		return true
	}
	words := strings.Fields(normalise(s))
	for len(words) > 1 && legalForms[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	return len(words) > 0 && c.has(strings.Join(words, " "))
}

// newNumbers returns the numbers of s that the text does not have.
func (c *checker) newNumbers(s string) []string {
	var out []string
	for _, n := range numbers(s) {
		if !c.numbers[n] && !c.numbers[strings.TrimLeft(n, "0")] {
			out = append(out, n)
		}
	}
	return out
}

func (c *checker) hasEmail(s string) bool {
	return s != "" && strings.Contains(c.lower, strings.ToLower(s))
}

// hasPhone reports whether one line of the text holds the phone number's digits in a row.
func (c *checker) hasPhone(s string) bool {
	d := strings.Map(keepDigits, s)
	if len(d) < 6 {
		return false
	}
	for _, line := range c.digits {
		if strings.Contains(line, d) {
			return true
		}
	}
	return false
}

// hasURL reports whether the text or a link target holds the address (scheme, "www." and a
// trailing slash ignored).
func (c *checker) hasURL(s string) bool {
	u := comparableURL(s)
	if u == "" {
		return false
	}
	if strings.Contains(c.lower, u) {
		return true
	}
	for _, l := range c.links {
		if l == u || strings.HasPrefix(l, u+"/") || strings.HasPrefix(l, u+"?") {
			return true
		}
	}
	return false
}

func comparableURL(s string) string {
	u := strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"https://", "http://", "mailto:"} {
		u = strings.TrimPrefix(u, p)
	}
	u = strings.TrimPrefix(u, "www.")
	return strings.TrimRight(u, "/")
}

// months are folded prefixes of month names in English, Hungarian and German, by month.
var months = [12][]string{
	{"jan"}, {"feb"}, {"mar"}, {"apr"}, {"may", "mai", "maj"}, {"jun"},
	{"jul"}, {"aug"}, {"sep", "szep"}, {"oct", "okt"}, {"nov"}, {"dec", "dez"},
}

// date checks a CV date (YYYY-MM or YYYY-MM-DD) against the text: whether its year occurs as a
// word, and whether its month is written next to one of those years (as a number or a name).
func (c *checker) date(d string) (year, month bool) {
	if len(d) < 7 {
		return false, false
	}
	y := d[:4]
	m, err := strconv.Atoi(d[5:7])
	if err != nil || m < 1 || m > 12 {
		return false, false
	}
	for i, tok := range c.tokens {
		if tok != y {
			continue
		}
		year = true
		for _, j := range []int{i - 2, i - 1, i + 1, i + 2} {
			if j < 0 || j >= len(c.tokens) {
				continue
			}
			if yearPattern.MatchString(c.tokens[j]) {
				continue
			}
			if isMonth(c.tokens[j], m) {
				return true, true
			}
		}
	}
	return year, false
}

func isMonth(tok string, m int) bool {
	if n, err := strconv.Atoi(tok); err == nil {
		return len(tok) <= 2 && n == m
	}
	if len(tok) < 3 {
		return false
	}
	for _, p := range months[m-1] {
		if strings.HasPrefix(tok, p) {
			return true
		}
	}
	return false
}
