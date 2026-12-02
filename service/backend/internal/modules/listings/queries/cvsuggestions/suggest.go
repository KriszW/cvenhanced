package cvsuggestions

import (
	"slices"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract/roles"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// BuildSuggestions extracts role and skill suggestions from CV text and converts them into the
// API response shape for the given document type.
func BuildSuggestions(text string, profile []store.Term, docType api.SearchCvDocumentType) api.SearchCvSuggestions {
	roleSuggestions, skillSuggestions := Suggest(text, profile)
	return api.SearchCvSuggestions{
		DocumentType: docType,
		Roles:        toAPI(roleSuggestions),
		Skills:       toAPI(skillSuggestions),
	}
}

func toAPI(s []Suggestion) []api.SearchCvSuggestion {
	out := make([]api.SearchCvSuggestion, 0, len(s))
	for _, x := range s {
		out = append(out, api.SearchCvSuggestion{Term: x.Term, Count: int32(min(x.Count, 1<<30)), InProfile: x.InProfile}) //nolint:gosec // capped
	}
	return out
}

// MaxSuggestions is the most roles, and the most skills, one answer suggests.
const MaxSuggestions = 50

// Suggestion is a term found in a CV.
type Suggestion struct {
	Term      string
	Count     int
	InProfile bool
}

// Suggest finds the roles (the role dictionary) and the skills (the tech dictionary) a CV's text
// names, most frequent first (ties in order of first appearance), at most MaxSuggestions each,
// and marks those the profile already has: a profile term means a role when roles.Canonical
// names it, a skill when extract.SkillName does, and either when it is spelled the same.
func Suggest(text string, profile []store.Term) (roleSuggestions, skillSuggestions []Suggestion) {
	have := map[string]bool{}
	for _, t := range profile {
		have[geo.Fold(t.Term)] = true
		if r, ok := roles.Canonical(t.Term); ok {
			have[geo.Fold(r)] = true
		}
		if s, ok := extract.SkillName(t.Term); ok {
			have["skill:"+s] = true
		}
	}
	for _, m := range roles.Find(text) {
		roleSuggestions = append(roleSuggestions, Suggestion{Term: m.Role, Count: m.Count, InProfile: have[geo.Fold(m.Role)]})
	}
	for _, m := range extract.TechMentions(text) {
		in := have["skill:"+m.Name] || have[geo.Fold(m.Name)]
		skillSuggestions = append(skillSuggestions, Suggestion{Term: m.Name, Count: m.Count, InProfile: in})
	}
	return top(roleSuggestions), top(skillSuggestions)
}

func top(s []Suggestion) []Suggestion {
	// Stable: equal counts keep their order of first appearance.
	slices.SortStableFunc(s, func(a, b Suggestion) int { return b.Count - a.Count })
	if len(s) > MaxSuggestions {
		s = s[:MaxSuggestions]
	}
	return s
}
