package extract

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

//go:embed tech.txt
var techTXT string

// Tech is one technology of the dictionary.
type Tech struct {
	Name     string
	Category string
	Implies  []string
}

type aliasMode int

const (
	modePlain     aliasMode = iota // any case, whole token
	modeCase                       // case-sensitive, whole token
	modeAmbiguous                  // case-sensitive, whole token, with technical context
	modeTagOnly                    // only as a tag
)

type alias struct {
	text string // lower case for modePlain, as written otherwise
	mode aliasMode
	tech *Tech
}

type dictionary struct {
	techs   []*Tech
	byName  map[string]*Tech
	byTag   map[string]*Tech // lower-case alias (every mode) -> tech
	aliases []alias          // text aliases, longest first
}

var dict = sync.OnceValues(func() (*dictionary, error) { return parseDictionary(techTXT) })

func techDict() *dictionary {
	d, err := dict()
	if err != nil {
		panic(err)
	}
	return d
}

func parseDictionary(src string) (*dictionary, error) {
	d := &dictionary{byName: map[string]*Tech{}, byTag: map[string]*Tech{}}
	for n, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) < 3 || len(f) > 4 {
			return nil, fmt.Errorf("tech.txt:%d: want 3 or 4 fields", n+1)
		}
		t := &Tech{Name: strings.TrimSpace(f[0]), Category: strings.TrimSpace(f[1])}
		if len(f) == 4 {
			for _, imp := range strings.Split(f[3], ",") {
				if imp = strings.TrimSpace(imp); imp != "" {
					t.Implies = append(t.Implies, imp)
				}
			}
		}
		if _, dup := d.byName[t.Name]; dup {
			return nil, fmt.Errorf("tech.txt:%d: %s twice", n+1, t.Name)
		}
		d.byName[t.Name] = t
		d.techs = append(d.techs, t)
		canonicalListed := false
		for _, raw := range strings.Split(f[2], ",") {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			a := alias{tech: t}
			switch raw[0] {
			case '=':
				a.mode, a.text = modeCase, raw[1:]
			case '~':
				a.mode, a.text = modeAmbiguous, raw[1:]
			case '!':
				a.mode, a.text = modeTagOnly, raw[1:]
			default:
				a.mode, a.text = modePlain, strings.ToLower(raw)
			}
			if strings.EqualFold(a.text, t.Name) {
				canonicalListed = true
			}
			d.addAlias(a)
		}
		if !canonicalListed {
			d.addAlias(alias{text: strings.ToLower(t.Name), mode: modePlain, tech: t})
		}
	}
	for _, t := range d.techs {
		for _, imp := range t.Implies {
			if d.byName[imp] == nil {
				return nil, fmt.Errorf("tech.txt: %s implies unknown %s", t.Name, imp)
			}
		}
	}
	slices.SortStableFunc(d.aliases, func(a, b alias) int { return len(b.text) - len(a.text) })
	return d, nil
}

func (d *dictionary) addAlias(a alias) {
	key := strings.ToLower(a.text)
	if _, taken := d.byTag[key]; !taken {
		d.byTag[key] = a.tech
	}
	if a.mode != modeTagOnly {
		d.aliases = append(d.aliases, a)
	}
}

// Technologies returns the dictionary, in file order.
func Technologies() []Tech {
	out := make([]Tech, 0, len(techDict().techs))
	for _, t := range techDict().techs {
		out = append(out, *t)
	}
	return out
}

// SkillName returns the canonical technology a search term names ("golang" -> "Go"), matched as a
// tag would be; ok is false for anything else (a role such as "backend developer", D-26).
func SkillName(term string) (string, bool) {
	t := techDict().byTag[normalTag(term)]
	if t == nil {
		return "", false
	}
	return t.Name, true
}

func normalTag(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// TechStack extracts the canonical technologies of a posting (D-14): the source's tags first (a
// tag is a technology only when it is one of the dictionary's names, whole), then the title, then
// the description. Each technology appears once, in the order it was first found, followed by
// what the found ones imply (ASP.NET implies .NET).
func TechStack(tags []string, title, description string) []string {
	d := techDict()
	var out []string
	add := func(t *Tech) {
		if !slices.Contains(out, t.Name) {
			out = append(out, t.Name)
		}
	}
	for _, tag := range tags {
		if t := d.byTag[normalTag(tag)]; t != nil {
			add(t)
		}
	}
	for _, text := range []string{title, description} {
		for _, t := range d.match(text) {
			add(t)
		}
	}
	for i := 0; i < len(out); i++ {
		for _, imp := range d.byName[out[i]].Implies {
			add(d.byName[imp])
		}
	}
	return out
}

// WordInText reports whether the text holds a word that names the technology, read loosely: any
// of its aliases (tags-only ones and those of one or two letters excepted) in any case, as a
// whole token, without the context the extraction asks for. A technology the extraction does not
// find in a text that names it loosely was looked at and refused there (or read by an earlier,
// looser rule: "vue" in "point de vue"); one the text does not name at all can only have come
// from the source's tags.
func WordInText(name, text string) bool {
	d := techDict()
	t := d.byName[name]
	if t == nil || text == "" {
		return false
	}
	lower := asciiLower(text)
	for _, a := range d.aliases {
		if a.tech != t || len(a.text) <= 2 {
			continue
		}
		if len(findTokens(lower, asciiLower(a.text), false)) > 0 {
			return true
		}
	}
	return false
}

type span struct {
	start, end int
	tech       *Tech
}

// match finds the dictionary's technologies in text, in order of appearance.
func (d *dictionary) match(text string) []*Tech {
	if text == "" {
		return nil
	}
	lower := strings.ToLower(text)
	if len(lower) != len(text) {
		// Lower-casing changed byte offsets (rare letters); fall back to an ASCII-only lower case.
		lower = asciiLower(text)
	}
	taken := make([]bool, len(text))
	var plain []span
	var ambiguous []alias
	for _, a := range d.aliases {
		if a.mode == modeAmbiguous {
			ambiguous = append(ambiguous, a)
			continue
		}
		hay := text
		if a.mode == modePlain {
			hay = lower
		}
		for _, at := range findTokens(hay, a.text, false) {
			if anyTaken(taken, at, at+len(a.text)) {
				continue
			}
			if a.mode == modeCase && slices.Contains(notBefore[a.tech.Name], nextWord(lower, at+len(a.text))) {
				continue
			}
			markTaken(taken, at, at+len(a.text))
			plain = append(plain, span{at, at + len(a.text), a.tech})
		}
	}
	spans := append([]span(nil), plain...)
	for _, a := range ambiguous {
		for _, at := range findTokens(text, a.text, true) {
			end := at + len(a.text)
			if anyTaken(taken, at, end) || !hasTechContext(text, lower, at, end, plain) {
				continue
			}
			markTaken(taken, at, end)
			spans = append(spans, span{at, end, a.tech})
		}
	}
	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })
	out := make([]*Tech, 0, len(spans))
	for _, s := range spans {
		out = append(out, s.tech)
	}
	return out
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func anyTaken(taken []bool, from, to int) bool {
	return slices.Contains(taken[from:to], true)
}

func markTaken(taken []bool, from, to int) {
	for i := from; i < to; i++ {
		taken[i] = true
	}
}

// findTokens returns where needle occurs in hay as a whole token: not preceded by a letter, digit,
// '+', '#' or a '.' that follows a letter, and not followed by a letter, digit, '+', '#', or a '.'
// that leads into a letter. strict also refuses a '-' on either side ("go-live", "Objective-C").
func findTokens(hay, needle string, strict bool) []int {
	var out []int
	for from := 0; from < len(hay); {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			break
		}
		at := from + i
		end := at + len(needle)
		if boundaryBefore(hay, at, strict) && boundaryAfter(hay, end, strict) {
			out = append(out, at)
		}
		from = at + 1
	}
	return out
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func boundaryBefore(s string, at int, strict bool) bool {
	if at == 0 {
		return true
	}
	r, size := utf8.DecodeLastRuneInString(s[:at])
	switch {
	case wordRune(r), r == '+', r == '#', r == '_':
		return false
	case r == '-':
		return !strict
	case r == '.':
		if at-size == 0 {
			return true
		}
		prev, _ := utf8.DecodeLastRuneInString(s[:at-size])
		return !wordRune(prev)
	case r == '@':
		return false
	}
	return true
}

func boundaryAfter(s string, end int, strict bool) bool {
	if end >= len(s) {
		return true
	}
	r, size := utf8.DecodeRuneInString(s[end:])
	switch {
	case wordRune(r), r == '+', r == '#', r == '_':
		return false
	case r == '-':
		return !strict
	case r == '.':
		if end+size >= len(s) {
			return true
		}
		next, _ := utf8.DecodeRuneInString(s[end+size:])
		return !wordRune(next)
	}
	return true
}

// Words after a case-sensitive name that make it something else: "React to ..." is the verb,
// "Unity Catalog" is Databricks' catalogue, not the game engine.
var notBefore = map[string][]string{
	"React": {"to"}, "Unity": {"catalog"},
}

// Words after an ambiguous name that make it a technology ("Go developer", "C programming").
var roleWords = map[string]bool{
	"developer": true, "developers": true, "engineer": true, "engineers": true, "programmer": true,
	"programmers": true, "programming": true, "dev": true, "devs": true, "developer/engineer": true,
	"backend": true, "back-end": true, "microservices": true, "services": true, "language": true,
	"code": true, "codebase": true, "stack": true, "expert": true, "experience": true, "skills": true,
	"knowledge": true, "fejleszto": true, "fejlesztő": true, "programozo": true, "programozó": true,
	"entwickler": true, "entwickler:in": true, "entwicklerin": true, "kenntnisse": true, "lead": true,
	"architect": true, "sdk": true, "modules": true, "applications": true, "apps": true, "preferred": true,
}

// Words before an ambiguous name that make it a technology ("written in Go", "experience with C").
var leadWords = map[string]bool{
	"in": true, "with": true, "using": true, "of": true, "senior": true, "junior": true, "mid": true,
	"lead": true, "staff": true, "principal": true, "modern": true, "idiomatic": true, "learn": true,
	"like": true, "including": true, "mit": true, "és": true,
}

// hasTechContext decides whether an ambiguous name at text[at:end] means the technology.
func hasTechContext(text, lower string, at, end int, plain []span) bool {
	// "(Go)" or "[Go]".
	before := strings.TrimRight(text[:at], " ")
	after := strings.TrimLeft(text[end:], " ")
	if (strings.HasSuffix(before, "(") && strings.HasPrefix(after, ")")) ||
		(strings.HasSuffix(before, "[") && strings.HasPrefix(after, "]")) {
		return true
	}
	if w := nextWord(lower, end); roleWords[w] {
		return true
	}
	if w := prevWord(lower, at); leadWords[w] {
		return true
	}
	// Next to another technology in a list: "Go/Golang", "C/C++", "Python, Go and Rust".
	if neighbourIsTech(text, end, plain, true) || neighbourIsTech(text, at, plain, false) {
		return true
	}
	return false
}

// nextWord is the lower-case word after position end (skipping spaces), with trailing
// punctuation removed.
func nextWord(lower string, end int) string {
	rest := strings.TrimLeft(lower[end:], " \t")
	if i := strings.IndexAny(rest, " \t\n,;:)(.!?"); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

func prevWord(lower string, at int) string {
	head := strings.TrimRight(lower[:at], " \t")
	if i := strings.LastIndexAny(head, " \t\n,;:)(.!?"); i >= 0 {
		head = head[i+1:]
	}
	return head
}

// listSeparators join items of a list of technologies.
var listWords = []string{"and", "or", "und", "oder", "és", "vagy", "&"}

// neighbourIsTech reports whether the list item next to position pos (forward: the one after it;
// otherwise the one before it) is a plainly matched technology.
func neighbourIsTech(text string, pos int, plain []span, forward bool) bool {
	if forward {
		rest := text[pos:]
		trimmed := strings.TrimLeft(rest, " ")
		sep := false
		if trimmed != "" && strings.ContainsRune(",/|;", rune(trimmed[0])) {
			trimmed, sep = strings.TrimLeft(trimmed[1:], " "), true
		} else {
			for _, w := range listWords {
				if strings.HasPrefix(strings.ToLower(trimmed), w+" ") {
					trimmed, sep = strings.TrimLeft(trimmed[len(w):], " "), true
					break
				}
			}
		}
		if !sep {
			return false
		}
		start := pos + len(rest) - len(trimmed)
		for _, s := range plain {
			if s.start == start {
				return true
			}
		}
		return false
	}
	head := text[:pos]
	trimmed := strings.TrimRight(head, " ")
	sep := false
	if trimmed != "" && strings.ContainsRune(",/|;", rune(trimmed[len(trimmed)-1])) {
		trimmed, sep = strings.TrimRight(trimmed[:len(trimmed)-1], " "), true
	} else {
		for _, w := range listWords {
			if strings.HasSuffix(strings.ToLower(trimmed), " "+w) {
				trimmed, sep = strings.TrimRight(trimmed[:len(trimmed)-len(w)], " "), true
				break
			}
		}
	}
	if !sep {
		return false
	}
	for _, s := range plain {
		if s.end == len(trimmed) {
			return true
		}
	}
	return false
}
