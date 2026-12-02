package registry_test

import (
	"regexp"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/registry"
)

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9]{1,30}$`)

// Every adapter declares what the scheduler and the API need, and keys are unique.
func TestAdaptersDeclareThemselves(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range registry.Adapters() {
		info := a.Info()
		if !keyPattern.MatchString(info.Key) {
			t.Errorf("key %q: lower-case letters and digits", info.Key)
		}
		if seen[info.Key] {
			t.Errorf("key %q twice", info.Key)
		}
		seen[info.Key] = true
		if info.Name == "" || info.HomeURL == "" || info.Attribution == "" {
			t.Errorf("%s: name, home URL and attribution are required", info.Key)
		}
		if info.MinInterval <= 0 || info.DefaultInterval < info.MinInterval {
			t.Errorf("%s: default interval %v below the minimum %v", info.Key, info.DefaultInterval, info.MinInterval)
		}
	}
}

// The sources that search by the profile say how many of its terms one run searches: with nine
// roles and two skills, the capped ones search the first few.
func TestSearchPlans(t *testing.T) {
	profile := sources.Profile{Skills: []string{"Go", "Kotlin"}, Roles: []string{"backend developer", "go developer",
		"software engineer", "full stack developer", "platform engineer", "site reliability engineer", "devops engineer",
		"cloud engineer", "data engineer"}}
	want := map[string]sources.SearchPlan{
		"nofluffjobs": {Kind: sources.SearchTerms, Cap: 8, Searched: 8, Total: 11},
		"profession":  {Kind: sources.SearchTerms, Cap: 6, Searched: 6, Total: 11},
		"devjobsat":   {Kind: sources.SearchTerms, Cap: 8, Searched: 8, Total: 11},
		"linkedin":    {Kind: sources.SearchRoles, Cap: 6, Searched: 6, Total: 9},
		"himalayas":   {Kind: sources.SearchRoles, Cap: 8, Searched: 8, Total: 9},
		"karriereat":  {Kind: sources.SearchRoles, Cap: 5, Searched: 5, Total: 9},
		"cvonline":    {Kind: sources.SearchRoles, Cap: 5, Searched: 5, Total: 9},
	}
	for _, a := range registry.Adapters() {
		key := a.Info().Key
		s, ok := a.(sources.Searcher)
		if w, capped := want[key]; capped != ok {
			t.Errorf("%s: searches by the profile %v, want %v", key, ok, capped)
		} else if ok {
			if got := s.SearchPlan(profile); got != w {
				t.Errorf("%s: plan %+v, want %+v", key, got, w)
			}
		}
	}
	// Without roles, LinkedIn searches the skills; a short profile is searched whole.
	if got := registryAdapter(t, "linkedin").SearchPlan(sources.Profile{Skills: []string{"Go"}}); got != (sources.SearchPlan{Kind: sources.SearchSkills, Cap: 6, Searched: 1, Total: 1}) {
		t.Errorf("linkedin without roles: %+v", got)
	}
}

func registryAdapter(t *testing.T, key string) sources.Searcher {
	t.Helper()
	for _, a := range registry.Adapters() {
		if s, ok := a.(sources.Searcher); ok && a.Info().Key == key {
			return s
		}
	}
	t.Fatalf("no searcher %s", key)
	return nil
}
