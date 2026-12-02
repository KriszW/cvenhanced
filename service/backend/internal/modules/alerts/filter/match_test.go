package filter_test

import (
	"errors"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// The default search profile (D-09), as the listings contract gives it.
var profile = []listing.Term{
	{Term: "golang", Kind: listing.KindSkill, Skill: "Go"},
	{Term: "go developer", Kind: listing.KindRole},
	{Term: "backend developer", Kind: listing.KindRole},
	{Term: "software engineer", Kind: listing.KindRole},
	{Term: "full stack developer", Kind: listing.KindRole},
}

func defaults(t *testing.T) filter.Filter {
	t.Helper()
	f, err := filter.Normalize(filter.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func city(name, country string) listing.Place {
	c, ok := geo.LookupCity(name, country)
	if !ok {
		panic(name + " is not in the gazetteer")
	}
	return listing.Place{Name: c.Name, Country: country, Point: &c.Point}
}

func onsite(cities ...listing.Place) listing.Listing {
	return listing.Listing{Title: "Backend Developer", WorkMode: listing.WorkModeOnsite, Cities: cities}
}

func remote(scope geo.Scope) listing.Listing {
	return listing.Listing{Title: "Backend Developer", WorkMode: listing.WorkModeRemote, RemoteScope: scope}
}

// A-13: hybrid and onsite listings in or near Budapest, Vienna or Sopron (on either side of the
// border); a country without a city counts for HU and AT and is labelled.
func TestAreas(t *testing.T) {
	f := defaults(t)
	for _, tc := range []struct {
		name    string
		l       listing.Listing
		matched bool
		area    string
		unclear bool
	}{
		{"Budapest", onsite(city("Budapest", "HU")), true, "Budapest", false},
		{"Eisenstadt through the Sopron area", onsite(city("Eisenstadt", "AT")), true, "Sopron", false},
		{"Wiener Neustadt through Vienna or Sopron", onsite(city("Wiener Neustadt", "AT")), true, "Sopron", false},
		{"Vienna by its German name, no point", onsite(listing.Place{Name: "Wien", Country: "AT"}), true, "Vienna", false},
		{"Graz is too far", onsite(city("Graz", "AT")), false, "", false},
		{"Debrecen is too far", onsite(city("Debrecen", "HU")), false, "", false},
		{"one of two cities is enough", onsite(city("Graz", "AT"), city("Budapest", "HU")), true, "Budapest", false},
		{"Hungary without a city", listing.Listing{Title: "Backend Developer", WorkMode: listing.WorkModeHybrid, Countries: []string{"HU"}}, true, "", true},
		{"Austria without a city", listing.Listing{Title: "Backend Developer", WorkMode: listing.WorkModeOnsite, Countries: []string{"AT"}}, true, "", true},
		{"Germany without a city", listing.Listing{Title: "Backend Developer", WorkMode: listing.WorkModeOnsite, Countries: []string{"DE"}}, false, "", false},
		{"no place at all", listing.Listing{Title: "Backend Developer", WorkMode: listing.WorkModeOnsite}, false, "", false},
		{"a village the gazetteer does not know, in Hungary", onsite(listing.Place{Name: "Kisnemesvár", Country: "HU"}), true, "", true},
		{"unknown work mode is placed like onsite", listing.Listing{Title: "Backend Developer", WorkMode: listing.WorkModeUnknown, Cities: []listing.Place{city("Graz", "AT")}}, false, "", false},
		{"unknown work mode in Budapest", listing.Listing{Title: "Backend Developer", WorkMode: listing.WorkModeUnknown, Cities: []listing.Place{city("Budapest", "HU")}}, true, "Budapest", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := filter.Match(f, profile, tc.l)
			if got.Matched != tc.matched || got.LocationUnclear != tc.unclear {
				t.Fatalf("Match = %+v, want matched %v, unclear %v", got, tc.matched, tc.unclear)
			}
			if tc.matched && tc.area != "" && got.Area != tc.area {
				// A city in several areas is labelled with the nearest one.
				t.Errorf("area %q, want %q", got.Area, tc.area)
			}
			if !tc.matched && got.Rejected != filter.OutsideAreas {
				t.Errorf("rejected %q, want %q", got.Rejected, filter.OutsideAreas)
			}
		})
	}

	// Wiener Neustadt lies in both the Vienna and the Sopron area: either alone is enough.
	for _, keep := range []int{1, 2} {
		one := defaults(t)
		one.Areas = one.Areas[keep : keep+1]
		if got := filter.Match(one, profile, onsite(city("Wiener Neustadt", "AT"))); !got.Matched || got.Area != one.Areas[0].Label {
			t.Errorf("Wiener Neustadt with only %s: %+v", one.Areas[0].Label, got)
		}
	}
}

// D-10, FILTER-3: a remote listing matches unless its scope excludes Hungary; unknown matches.
func TestRemoteScopes(t *testing.T) {
	f := defaults(t)
	for _, tc := range []struct {
		name    string
		scope   geo.Scope
		matched bool
	}{
		{"EMEA", geo.Scope{Kind: geo.ScopeRegions, Regions: []string{"EMEA"}}, true},
		{"EU", geo.Scope{Kind: geo.ScopeRegions, Regions: []string{"EU"}}, true},
		{"CET ±2", geo.Scope{Kind: geo.ScopeTimezones, Timezone: &geo.TimezoneRange{FromMinutes: -60, ToMinutes: 180}}, true},
		{"Worldwide", geo.Scope{Kind: geo.ScopeWorldwide}, true},
		{"unknown", geo.Scope{Kind: geo.ScopeUnknown}, true},
		{"no scope at all", geo.Scope{}, true},
		{"Hungary named", geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"DE", "HU"}}, true},
		{"US only", geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"US"}}, false},
		{"UK only", geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"GB"}}, false},
		{"Americas", geo.Scope{Kind: geo.ScopeRegions, Regions: []string{"AMERICAS"}}, false},
		{"US time zones", geo.Scope{Kind: geo.ScopeTimezones, Timezone: &geo.TimezoneRange{FromMinutes: -480, ToMinutes: -300}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := filter.Match(f, profile, remote(tc.scope))
			if got.Matched != tc.matched {
				t.Fatalf("Match = %+v, want matched %v", got, tc.matched)
			}
			if !tc.matched && got.Rejected != filter.RemoteElsewhere {
				t.Errorf("rejected %q", got.Rejected)
			}
		})
	}

	uk := defaults(t)
	uk.RemoteCountries = []string{"HU", "GB"}
	if !filter.Match(uk, profile, remote(geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"GB"}})).Matched {
		t.Error("UK only did not match a user who can also work from the UK")
	}
}

// D-26: a role or a skill in the title, or at least N profile skills in the tech stack.
func TestKeywords(t *testing.T) {
	f := defaults(t)
	budapest := []listing.Place{city("Budapest", "HU")}
	for _, tc := range []struct {
		name   string
		title  string
		tech   []string
		terms  []listing.Term
		reason filter.Reason
	}{
		{"a role", "Senior Backend Developer (m/f/d)", nil, profile, filter.TitleRole},
		{"a role across punctuation and case", "BACKEND-DEVELOPER / Go", nil, profile, filter.TitleRole},
		{"a skill by its canonical name", "Senior Go Engineer", nil, profile, filter.TitleSkill},
		{"a skill as the profile writes it", "Golang Engineer", nil, profile, filter.TitleSkill},
		{"accents do not matter", "Szoftverfejlesztő Go", nil, profile, filter.TitleSkill},
		{"no keyword and one skill in the stack", "Platform Engineer", []string{"Go", "Docker"}, profile, ""},
		{"a word inside another word is no match", "Gopher Wrangler", nil, profile, ""},
		{"two skills in the stack", "Platform Engineer", []string{"go", "Kubernetes", "Docker"},
			append(profile[:1:1], listing.Term{Term: "k8s", Kind: listing.KindSkill, Skill: "Kubernetes"}), filter.TechOverlap},
		{"repeated skills count once", "Platform Engineer", []string{"Go", "Go"},
			[]listing.Term{{Term: "golang", Kind: listing.KindSkill, Skill: "Go"}, {Term: "go", Kind: listing.KindSkill, Skill: "Go"}}, ""},
		{"C# is not C++", "C++ Developer", nil, []listing.Term{{Term: "C#", Kind: listing.KindSkill, Skill: "C#"}}, ""},
		{"an empty profile matches nothing", "Backend Developer", []string{"Go"}, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := listing.Listing{Title: tc.title, Tech: tc.tech, WorkMode: listing.WorkModeOnsite, Cities: budapest}
			got := filter.Match(f, tc.terms, l)
			if tc.reason == "" {
				if got.Matched || got.Rejected != filter.NoKeyword {
					t.Fatalf("Match = %+v, want rejected for keywords", got)
				}
				return
			}
			if !got.Matched || got.Reason != tc.reason {
				t.Fatalf("Match = %+v, want matched by %s", got, tc.reason)
			}
		})
	}

	one := defaults(t)
	one.MinSkillOverlap = 1
	if got := filter.Match(one, profile, listing.Listing{Title: "Platform Engineer", Tech: []string{"Go"}, WorkMode: listing.WorkModeOnsite, Cities: budapest}); got.Reason != filter.TechOverlap {
		t.Errorf("overlap 1 with Go in the stack: %+v", got)
	}
}

func TestExclusionsSeniorityAndWorkModes(t *testing.T) {
	budapest := []listing.Place{city("Budapest", "HU")}
	base := listing.Listing{Title: "Senior Backend Developer", Seniority: "senior", WorkMode: listing.WorkModeHybrid, Cities: budapest}
	for _, tc := range []struct {
		name     string
		change   func(*filter.Filter)
		l        listing.Listing
		rejected filter.Rejection
	}{
		{"defaults match", func(*filter.Filter) {}, base, ""},
		{"an exclusion in the title", func(f *filter.Filter) { f.Exclusions = []string{"senior"} }, base, filter.Excluded},
		{"an exclusion phrase, any case", func(f *filter.Filter) { f.Exclusions = []string{"SENIOR backend"} }, base, filter.Excluded},
		{"an exclusion only inside a word", func(f *filter.Filter) { f.Exclusions = []string{"end"} }, base, ""},
		{"seniority not chosen", func(f *filter.Filter) { f.Seniorities = []string{"junior", "mid"} }, base, filter.OtherSeniority},
		{"seniority chosen", func(f *filter.Filter) { f.Seniorities = []string{"senior"} }, base, ""},
		{"unknown seniority passes", func(f *filter.Filter) { f.Seniorities = []string{"junior"} },
			listing.Listing{Title: "Backend Developer", Seniority: "unknown", WorkMode: listing.WorkModeHybrid, Cities: budapest}, ""},
		{"work mode not chosen", func(f *filter.Filter) { f.WorkModes = []string{"remote"} }, base, filter.OtherWorkMode},
		{"remote not chosen", func(f *filter.Filter) { f.WorkModes = []string{"hybrid", "onsite"} },
			remote(geo.Scope{Kind: geo.ScopeWorldwide}), filter.OtherWorkMode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := filter.Normalize(filter.Defaults())
			if err != nil {
				t.Fatal(err)
			}
			tc.change(&f)
			got := filter.Match(f, profile, tc.l)
			if got.Matched != (tc.rejected == "") || got.Rejected != tc.rejected {
				t.Fatalf("Match = %+v, want rejected %q", got, tc.rejected)
			}
		})
	}
}

func TestNormalize(t *testing.T) {
	f := filter.Defaults()
	f.Exclusions = []string{"  Intern ", "intern", "", "Working  Student"}
	f.RemoteCountries = []string{"hu", "HU", "at"}
	f.WorkModes = []string{"remote", "remote"}
	got, err := filter.Normalize(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Exclusions) != 2 || got.Exclusions[0] != "Intern" || got.Exclusions[1] != "Working Student" {
		t.Errorf("exclusions %q", got.Exclusions)
	}
	if len(got.RemoteCountries) != 2 || got.RemoteCountries[1] != "AT" || len(got.WorkModes) != 1 {
		t.Errorf("countries %q, work modes %q", got.RemoteCountries, got.WorkModes)
	}
	if got.Areas[2].Point.Lat < 47.6 || got.Areas[2].Point.Lat > 47.7 {
		t.Errorf("Sopron resolved to %+v", got.Areas[2].Point)
	}

	for _, tc := range []struct {
		name   string
		change func(*filter.Filter)
		field  string
		kind   string
	}{
		{"unknown city", func(f *filter.Filter) { f.Areas[1].City = "Atlantis" }, "body.areas.1.city", "unknown_city"},
		{"city in another country", func(f *filter.Filter) { f.Areas[0].Country = "AT" }, "body.areas.0.city", "unknown_city"},
		{"unknown area country", func(f *filter.Filter) { f.Areas[0].Country = "XX" }, "body.areas.0.country", "unknown_country"},
		{"unknown remote country", func(f *filter.Filter) { f.RemoteCountries = []string{"HU", "ZZ"} }, "body.remote_countries.1", "unknown_country"},
		{"unknown language", func(f *filter.Filter) { f.AllowedLanguages = []string{"en", "xx"} }, "body.allowed_languages.1", "unknown_language"},
		{"overlap out of range", func(f *filter.Filter) { f.MinSkillOverlap = 0 }, "body.min_skill_overlap", "out_of_range"},
		{"no work mode", func(f *filter.Filter) { f.WorkModes = nil }, "body.work_modes", "too_few"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := filter.Defaults()
			tc.change(&f)
			_, err := filter.Normalize(f)
			var p *filter.Problem
			if !errors.As(err, &p) || p.Field != tc.field || p.Kind != tc.kind {
				t.Fatalf("Normalize: %v, want %s %s", err, tc.field, tc.kind)
			}
		})
	}
}

func TestSelectedSkillsAndAllowedLanguages(t *testing.T) {
	budapest := []listing.Place{city("Budapest", "HU")}
	t.Run("selected skills gate broad search-profile roles", func(t *testing.T) {
		f := defaults(t)
		f.Skills = []string{"Go", "PostgreSQL", "Docker"}
		f.MinSkillOverlap = 2

		// Matches broad Search Profile role "Software Engineer" in title, but lacks selected skills.
		javaJob := listing.Listing{Title: "Senior Software Engineer", Tech: []string{"Java", "Spring"}, WorkMode: listing.WorkModeHybrid, Cities: budapest}
		if got := filter.Match(f, profile, javaJob); got.Matched || got.Rejected != filter.MissingSkill {
			t.Fatalf("javaJob = %+v, want rejected by skills", got)
		}

		// Only 1 of 3 selected skills when min_skill_overlap is 2.
		oneSkill := listing.Listing{Title: "Backend Developer (Go)", Tech: []string{"Go"}, WorkMode: listing.WorkModeHybrid, Cities: budapest}
		if got := filter.Match(f, profile, oneSkill); got.Matched || got.Rejected != filter.MissingSkill {
			t.Fatalf("oneSkill = %+v, want rejected by skills", got)
		}

		// 2 of 3 selected skills matches even when title does not name a search-profile role.
		twoSkills := listing.Listing{Title: "Platform Engineer", Tech: []string{"go", "Docker", "AWS"}, WorkMode: listing.WorkModeHybrid, Cities: budapest}
		if got := filter.Match(f, profile, twoSkills); !got.Matched || got.Reason != filter.TechOverlap {
			t.Fatalf("twoSkills = %+v, want matched by tech_overlap", got)
		}

		// When only 1 skill is selected and min_skill_overlap is still 2, effective threshold clamps to 1.
		fSingle := defaults(t)
		fSingle.Skills = []string{"Go"}
		fSingle.MinSkillOverlap = 2
		if got := filter.Match(fSingle, profile, oneSkill); !got.Matched || got.Reason != filter.TitleSkill {
			t.Fatalf("single selected skill = %+v, want matched by title_skill", got)
		}
	})

	t.Run("allowed languages exclude jobs requiring unlisted languages", func(t *testing.T) {
		f := defaults(t)
		f.AllowedLanguages = []string{"en", "hu"}

		for _, tc := range []struct {
			name     string
			required []string
			matched  bool
		}{
			{"no stated language passes", nil, true},
			{"English only passes", []string{"en"}, true},
			{"English and Hungarian passes", []string{"en", "hu"}, true},
			{"German only blocked", []string{"de"}, false},
			{"English and German blocked", []string{"de", "en"}, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				l := listing.Listing{
					Title: "Senior Go Engineer", Tech: []string{"Go"}, RequiredLanguages: tc.required,
					WorkMode: listing.WorkModeHybrid, Cities: budapest,
				}
				got := filter.Match(f, profile, l)
				if got.Matched != tc.matched {
					t.Fatalf("Match = %+v, want matched %v", got, tc.matched)
				}
				if !tc.matched && got.Rejected != filter.UnsupportedLanguage {
					t.Errorf("rejected %q, want %q", got.Rejected, filter.UnsupportedLanguage)
				}
			})
		}
	})
}
