package roles

import (
	"reflect"
	"strings"
	"testing"
)

func TestFind(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []Mention
	}{
		{"seniority is not part of the role", "Senior Backend Engineer at Acme", []Mention{{"backend engineer", 1}}},
		{"spellings and plurals count as one role", "Back-End Engineer. Backend engineers. BACKEND ENGINEER",
			[]Mention{{"backend engineer", 3}}},
		{"order of first appearance", "Software Engineer, then Backend Developer, then Software Engineer again",
			[]Mention{{"software engineer", 2}, {"backend developer", 1}}},
		{"the longest alias wins", "Embedded Software Engineer", []Mention{{"embedded software engineer", 1}}},
		{"full stack in three spellings", "Full-Stack Developer, fullstack developer, full stack developer",
			[]Mention{{"full stack developer", 3}}},
		{"abbreviations", "SRE on call; formerly SDET", []Mention{{"site reliability engineer", 1}, {"test automation engineer", 1}}},
		{"technology roles", "Golang Developer and Go engineer", []Mention{{"go developer", 2}}},
		{"Hungarian with inflections", "Szoftverfejlesztő. Backend fejlesztőként dolgoztam, rendszermérnöki munka",
			[]Mention{{"szoftverfejlesztő", 1}, {"backend fejlesztő", 1}, {"rendszermérnök", 1}}},
		{"Hungarian without accents", "szoftverfejleszto", []Mention{{"szoftverfejlesztő", 1}}},
		{"German with inflections and gender markers", "Softwareentwicklerin; Backend-Entwickler (m/w/d); Software-Entwickler",
			[]Mention{{"Softwareentwickler", 2}, {"Backend-Entwickler", 1}}},
		{"German with für", "Fachinformatiker für Anwendungsentwicklung", []Mention{{"Fachinformatiker Anwendungsentwicklung", 1}}},
		{"whole words only", "softwareengineering, backendengineer, the engineer", nil},
		{"no role", "Go, PostgreSQL, Kubernetes", nil},
		{"empty", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Find(tt.text); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Find(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

func TestCanonical(t *testing.T) {
	tests := []struct {
		term, want string
		ok         bool
	}{
		{"Senior Backend Engineer", "backend engineer", true},
		{"backend engineer", "backend engineer", true},
		{"Sr. Back-End Engineers", "backend engineer", true},
		{"Software Engineer II", "software engineer", true},
		{"Junior Full Stack Developer (m/w/d)", "full stack developer", true},
		{"go developer", "go developer", true},
		{"Senior Softwareentwicklerin (m/w/d)", "Softwareentwickler", true},
		{"szenior backend fejlesztő", "backend fejlesztő", true},
		{"Lead Developer", "tech lead", true},
		{"backend engineer at Acme", "", false},
		{"golang", "", false},
		{"senior", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		got, ok := Canonical(tt.term)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Canonical(%q) = %q, %v; want %q, %v", tt.term, got, ok, tt.want, tt.ok)
		}
	}
}

// Every role of the file names itself, so a role saved into the profile is recognised again.
func TestEveryRoleIsItsOwnCanonicalName(t *testing.T) {
	all := Roles()
	if len(all) < 60 {
		t.Fatalf("%d roles; the dictionary did not load whole", len(all))
	}
	langs := map[string]int{}
	for _, r := range all {
		langs[r.Language]++
		if got, ok := Canonical(r.Name); !ok || got != r.Name {
			t.Errorf("Canonical(%q) = %q, %v", r.Name, got, ok)
		}
	}
	for _, l := range []string{"en", "hu", "de"} {
		if langs[l] == 0 {
			t.Errorf("no %s roles", l)
		}
	}
}

func TestParseRefusesABrokenDictionary(t *testing.T) {
	for name, src := range map[string]string{
		"two fields":                 "backend engineer | en",
		"unknown language":           "backend engineer | fr |",
		"one alias for two roles":    "backend engineer | en | backend dev\nbackend developer | en | backend dev",
		"an alias without any words": "backend engineer | en | --",
	} {
		if _, err := parse(src); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
	if _, err := parse(strings.ReplaceAll(rolesTXT, "\r", "")); err != nil {
		t.Errorf("roles.txt: %v", err)
	}
}
