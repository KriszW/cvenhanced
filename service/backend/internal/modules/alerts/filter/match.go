package filter

import (
	"slices"
	"strings"
	"unicode"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"golang.org/x/text/unicode/norm"
)

// Reason says what made a listing pass the keyword rule (D-26).
type Reason string

// The keyword rule's reasons.
const (
	TitleRole   Reason = "title_role"
	TitleSkill  Reason = "title_skill"
	TechOverlap Reason = "tech_overlap"
)

// Rejection says why a listing did not match (for logs and tests; metrics count "filtered").
type Rejection string

// The rejections, in the order the rule checks them.
const (
	NoKeyword           Rejection = "keywords"
	MissingSkill        Rejection = "skills"
	Excluded            Rejection = "excluded"
	UnsupportedLanguage Rejection = "language"
	OtherSeniority      Rejection = "seniority"
	OtherWorkMode       Rejection = "work_mode"
	OutsideAreas        Rejection = "location"
	RemoteElsewhere     Rejection = "remote_scope"
)

// Result is the rule's answer for one listing.
type Result struct {
	Matched  bool
	Reason   Reason
	Rejected Rejection
	// LocationUnclear: a hybrid or onsite listing with a country of an area but no city the
	// gazetteer places (A-13); it matches and is labelled so.
	LocationUnclear bool
	// Area is the label of the area a city of the listing lies in.
	Area string
}

// Match applies the filter and the search profile's terms to a listing (D-10, D-26, A-13).
func Match(f Filter, terms []listing.Term, l listing.Listing) Result {
	title := " " + Fold(l.Title) + " "
	var reason Reason
	if len(f.Skills) > 0 {
		var ok bool
		reason, ok = matchSelectedSkills(f, title, l.Tech)
		if !ok {
			return Result{Rejected: MissingSkill}
		}
	} else {
		var ok bool
		reason, ok = keywords(f, terms, title, l.Tech)
		if !ok {
			return Result{Rejected: NoKeyword}
		}
	}
	for _, e := range f.Exclusions {
		if containsWords(title, e) {
			return Result{Rejected: Excluded}
		}
	}
	if !languagesAllowed(f.AllowedLanguages, l.RequiredLanguages) {
		return Result{Rejected: UnsupportedLanguage}
	}
	if len(f.Seniorities) > 0 && l.Seniority != "" && l.Seniority != "unknown" && !slices.Contains(f.Seniorities, l.Seniority) {
		return Result{Rejected: OtherSeniority}
	}

	switch l.WorkMode {
	case listing.WorkModeRemote:
		if !slices.Contains(f.WorkModes, listing.WorkModeRemote) {
			return Result{Rejected: OtherWorkMode}
		}
		if !remoteAllowed(f.RemoteCountries, l.RemoteScope) {
			return Result{Rejected: RemoteElsewhere}
		}
		return Result{Matched: true, Reason: reason}
	case listing.WorkModeHybrid, listing.WorkModeOnsite:
		if !slices.Contains(f.WorkModes, l.WorkMode) {
			return Result{Rejected: OtherWorkMode}
		}
	default: // unknown: it may be either, so it is placed like them
		if !slices.Contains(f.WorkModes, listing.WorkModeHybrid) && !slices.Contains(f.WorkModes, listing.WorkModeOnsite) {
			return Result{Rejected: OtherWorkMode}
		}
	}
	area, unclear, ok := place(f.Areas, l)
	if !ok {
		return Result{Rejected: OutsideAreas}
	}
	return Result{Matched: true, Reason: reason, LocationUnclear: unclear, Area: area}
}

// matchSelectedSkills gates alerts on the filter's own selected tech stack / skills: the listing
// must contain at least min(max(MinSkillOverlap, 1), len(Skills)) distinct selected skills (in its
// extracted tech stack or as whole words in its title).
func matchSelectedSkills(f Filter, title string, tech []string) (Reason, bool) {
	have := map[string]bool{}
	for _, name := range tech {
		have[strings.ToLower(name)] = true
	}
	counted := map[string]bool{}
	titleHit := false
	for _, skill := range f.Skills {
		key := strings.ToLower(strings.TrimSpace(skill))
		if key == "" {
			continue
		}
		inTitle := containsWords(title, skill)
		if have[key] || inTitle {
			counted[key] = true
			if inTitle {
				titleHit = true
			}
		}
	}
	need := min(max(f.MinSkillOverlap, 1), len(f.Skills))
	if len(counted) < need {
		return "", false
	}
	if need == 1 && titleHit {
		return TitleSkill, true
	}
	return TechOverlap, true
}

// languagesAllowed reports whether every spoken language required by the listing is among the
// user's allowed languages. Empty allowed allows any language; listings with no stated required
// language pass.
func languagesAllowed(allowed, required []string) bool {
	if len(allowed) == 0 || len(required) == 0 {
		return true
	}
	ok := make(map[string]bool, len(allowed))
	for _, code := range allowed {
		ok[strings.ToLower(strings.TrimSpace(code))] = true
	}
	for _, req := range required {
		if !ok[strings.ToLower(strings.TrimSpace(req))] {
			return false
		}
	}
	return true
}

// keywords: a role or a skill in the title, else at least MinSkillOverlap profile skills in the
// tech stack.
func keywords(f Filter, terms []listing.Term, title string, tech []string) (Reason, bool) {
	for _, t := range terms {
		if t.Kind == listing.KindRole && containsWords(title, t.Term) {
			return TitleRole, true
		}
	}
	for _, t := range terms {
		if t.Kind == listing.KindSkill && (containsWords(title, t.Term) || containsWords(title, t.Skill)) {
			return TitleSkill, true
		}
	}
	have := map[string]bool{}
	for _, name := range tech {
		have[strings.ToLower(name)] = true
	}
	counted := map[string]bool{}
	for _, t := range terms {
		if t.Kind != listing.KindSkill {
			continue
		}
		name := strings.ToLower(t.Skill)
		if name == "" {
			name = strings.ToLower(t.Term)
		}
		if have[name] {
			counted[name] = true
		}
	}
	if len(counted) > 0 && len(counted) >= max(f.MinSkillOverlap, 1) {
		return TechOverlap, true
	}
	return "", false
}

// remoteAllowed: an unknown or worldwide scope allows everyone (D-10); otherwise one of the
// countries the user can work from must be allowed.
func remoteAllowed(countries []string, scope geo.Scope) bool {
	switch scope.Kind {
	case geo.ScopeWorldwide, geo.ScopeUnknown, "":
		return true
	}
	for _, c := range countries {
		if geo.ScopeAllows(scope, c) {
			return true
		}
	}
	return false
}

// place finds the nearest area a city of the listing lies in. Without a city the gazetteer
// places, a country of one of the areas counts, and the location is unclear (A-13).
func place(areas []Area, l listing.Listing) (area string, unclear, ok bool) {
	placed := false
	nearest := 0.0
	countries := slices.Clone(l.Countries)
	for _, c := range l.Cities {
		if c.Country != "" {
			countries = append(countries, c.Country)
		}
		point := c.Point
		if point == nil {
			if city, found := geo.LookupCity(c.Name, c.Country); found {
				point = &city.Point
			}
		}
		if point == nil {
			continue
		}
		placed = true
		for _, a := range areas {
			if d := geo.DistanceKm(*point, a.Point); d <= float64(a.RadiusKm) && (!ok || d < nearest) {
				area, nearest, ok = a.Label, d, true
			}
		}
	}
	if ok || placed {
		return area, false, ok
	}
	for _, a := range areas {
		if slices.Contains(countries, a.Country) {
			return "", true, true
		}
	}
	return "", false, false
}

// containsWords reports whether the folded phrase occurs in the folded, space-padded text as
// whole words.
func containsWords(paddedText, phrase string) bool {
	p := Fold(phrase)
	return p != "" && strings.Contains(paddedText, " "+p+" ")
}

// Fold is the comparison form of a title or a term: lower case, no accents, every character but
// letters, digits, '+' and '#' as a space ("C#", "C++" and "Node.js" stay apart), spaces
// collapsed.
func Fold(s string) string {
	var b strings.Builder
	space := true
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '#':
			b.WriteRune(unicode.ToLower(r))
			space = false
		default:
			if !space {
				b.WriteByte(' ')
				space = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}
