// Package roles is the role dictionary of the CV import (D-27): software job titles in English,
// Hungarian and German (roles.txt), and the matching that finds them in a CV's text and names the
// role a search term means, seniority words dropped ("Senior Backend Engineer" is
// "backend engineer"). Pure functions, no LLM (D-14).
package roles

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

//go:embed roles.txt
var rolesTXT string

// Role is one role of the dictionary.
type Role struct {
	Name     string // as a suggestion and a search term say it
	Language string // en, hu, de
}

type alias struct {
	words  []string // folded
	prefix bool     // the last word may go on
	role   *Role
}

type dictionary struct {
	roles   []*Role
	byFirst map[string][]alias // by first word, longest first
	// prefixFirst holds the one-word prefix aliases ("szoftverfejleszto*"), which no exact first
	// word can index.
	prefixFirst []alias
}

var dict = sync.OnceValues(func() (*dictionary, error) { return parse(rolesTXT) })

func roleDict() *dictionary {
	d, err := dict()
	if err != nil {
		panic(err)
	}
	return d
}

func parse(src string) (*dictionary, error) {
	d := &dictionary{byFirst: map[string][]alias{}}
	seen := map[string]*Role{}
	for n, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 3 {
			return nil, fmt.Errorf("roles.txt:%d: want 3 fields", n+1)
		}
		r := &Role{Name: strings.TrimSpace(f[0]), Language: strings.TrimSpace(f[1])}
		if r.Name == "" || (r.Language != "en" && r.Language != "hu" && r.Language != "de") {
			return nil, fmt.Errorf("roles.txt:%d: a role needs a name and en, hu or de", n+1)
		}
		d.roles = append(d.roles, r)
		for _, raw := range append([]string{r.Name}, strings.Split(f[2], ",")...) {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			a := alias{role: r, prefix: strings.HasSuffix(raw, "*")}
			a.words = strings.Fields(geo.Fold(strings.TrimSuffix(raw, "*")))
			if len(a.words) == 0 {
				return nil, fmt.Errorf("roles.txt:%d: alias %q has no words", n+1, raw)
			}
			key := strings.Join(a.words, " ")
			if other := seen[key]; other != nil && other != r {
				return nil, fmt.Errorf("roles.txt:%d: %q is an alias of %s and %s", n+1, raw, other.Name, r.Name)
			}
			seen[key] = r
			if a.prefix && len(a.words) == 1 {
				d.prefixFirst = append(d.prefixFirst, a)
				continue
			}
			d.byFirst[a.words[0]] = append(d.byFirst[a.words[0]], a)
		}
	}
	longestFirst := func(a, b alias) int {
		if len(a.words) != len(b.words) {
			return len(b.words) - len(a.words)
		}
		return len(strings.Join(b.words, " ")) - len(strings.Join(a.words, " "))
	}
	for k := range d.byFirst {
		slices.SortStableFunc(d.byFirst[k], longestFirst)
	}
	slices.SortStableFunc(d.prefixFirst, longestFirst)
	return d, nil
}

// Roles returns the dictionary, in file order.
func Roles() []Role {
	out := make([]Role, 0, len(roleDict().roles))
	for _, r := range roleDict().roles {
		out = append(out, *r)
	}
	return out
}

// Mention is a role found in a text and how often it was found.
type Mention struct {
	Role  string
	Count int
}

// Find returns the roles text names, in order of first appearance, with how often each appears.
// Matching is on whole words of the folded text, longest alias first, never overlapping.
func Find(text string) []Mention {
	d := roleDict()
	words := strings.Fields(geo.Fold(text))
	var out []Mention
	index := map[string]int{}
	for i := 0; i < len(words); {
		a, n := d.matchAt(words, i)
		if n == 0 {
			i++
			continue
		}
		if at, ok := index[a.role.Name]; ok {
			out[at].Count++
		} else {
			index[a.role.Name] = len(out)
			out = append(out, Mention{Role: a.role.Name, Count: 1})
		}
		i += n
	}
	return out
}

// matchAt is the longest alias starting at words[i] and how many words it takes (0: none).
func (d *dictionary) matchAt(words []string, i int) (alias, int) {
	var best alias
	bestLen := 0
	try := func(a alias) {
		if len(a.words) > len(words)-i || len(a.words) <= bestLen {
			return
		}
		last := len(a.words) - 1
		for j, w := range a.words[:last] {
			if words[i+j] != w {
				return
			}
		}
		got, want := words[i+last], a.words[last]
		switch {
		case got == want, !a.prefix && got == want+"s", a.prefix && strings.HasPrefix(got, want):
			best, bestLen = a, len(a.words)
		}
	}
	for _, a := range d.byFirst[words[i]] {
		try(a)
	}
	for _, a := range d.prefixFirst {
		try(a)
	}
	return best, bestLen
}

// Seniority and similar words a job title may carry, folded; they are never part of a role.
var seniority = map[string]bool{
	"senior": true, "sr": true, "junior": true, "jr": true, "medior": true, "mid": true, "level": true,
	"intermediate": true, "principal": true, "staff": true, "intern": true, "internship": true, "trainee": true,
	"entry": true, "experienced": true, "graduate": true, "associate": true, "i": true, "ii": true, "iii": true,
	"gyakornok": true, "palyakezdo": true, "tapasztalt": true, "szenior": true,
	"erfahrener": true, "erfahrene": true, "werkstudent": true, "praktikant": true, "berufseinsteiger": true,
}

// Canonical names the role a search term means, when the whole term (seniority words and gender
// markers aside) is one alias of the dictionary: "Senior Back-End Engineer" is "backend engineer",
// "Softwareentwicklerin (m/w/d)" is "Softwareentwickler". ok is false for anything else.
func Canonical(term string) (string, bool) {
	words := strings.Fields(geo.Fold(extract.CleanTitle(term)))
	words = slices.DeleteFunc(words, func(w string) bool { return seniority[w] })
	if len(words) == 0 {
		return "", false
	}
	a, n := roleDict().matchAt(words, 0)
	if n == 0 || n != len(words) {
		return "", false
	}
	return a.role.Name, true
}
