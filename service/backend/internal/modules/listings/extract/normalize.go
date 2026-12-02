package extract

import (
	"regexp"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// Legal-form words dropped from company names for dedupe (folded; multi-word forms first).
var legalForms = []string{
	"gmbh co kg", "sp z o o", "spolka z o o", "s r o", "s a s", "s p a", "s a", "a s", "b v", "n v", "k f t", "z r t",
	"kft", "zrt", "nyrt", "bt", "kkt", "gmbh", "ag", "kg", "ug", "se", "ltd", "limited", "inc", "incorporated", "llc",
	"llp", "plc", "corp", "corporation", "co", "company", "sro", "sa", "sas", "sarl", "srl", "spa", "bv", "nv", "oy",
	"ab", "as", "aps", "pty", "pvt", "gbr", "ev", "e v", "group", "holding", "holdings",
}

// CompanyKey is a company name's dedupe form (D-20): folded (case, accents, punctuation), "the"
// in front and legal forms at the end dropped ("Acme Kft.", "ACME GmbH & Co. KG", "Acme, Inc."
// and "acme" are one company).
func CompanyKey(name string) string {
	s := " " + geo.Fold(strings.ReplaceAll(name, "&", " ")) + " "
	s = strings.TrimPrefix(s, " the ")
	s = " " + strings.TrimSpace(s) + " "
	for changed := true; changed; {
		changed = false
		for _, form := range legalForms {
			suffix := " " + form + " "
			if strings.HasSuffix(s, suffix) && len(s) > len(suffix) {
				s = s[:len(s)-len(suffix)+1]
				changed = true
			}
		}
	}
	return strings.TrimSpace(s)
}

var (
	// "(m/w/d)", "(f/m/x)", "(w/m/div)", "m/f/d" and friends.
	genderMarker = regexp.MustCompile(`(?i)\(?\b[mwfdx](?:\s*/\s*(?:[mwfdx]|div|divers|inter|nb)){1,3}\b\)?\*?`)
	// "(all genders)", "(gn)", "(d/f/m)", "(mwd)".
	genderWords = regexp.MustCompile(`(?i)\(\s*(?:all genders?|alle geschlechter|gn|mwd|wmd|fmd|mfd|m w d|w m d|any gender|minden nem)\s*\)`)
	// "- Remote", "(Remote)", "(Remote, EU)", "100% remote": the same job on a remote board and elsewhere.
	modeWords = regexp.MustCompile(`(?i)\([^()]*\b(?:remote|hybrid|on-?site)\b[^()]*\)|[-–|]\s*(?:remote|hybrid|on-?site)\s*$|\b(?:100%|fully)\s+remote\b`)
)

// CleanTitle removes gender markers ("(m/w/d)", "(f/m/x)", "(all genders)") from a title for
// display, keeping everything else.
func CleanTitle(title string) string {
	t := genderWords.ReplaceAllString(title, " ")
	t = genderMarker.ReplaceAllString(t, " ")
	t = strings.Join(strings.Fields(t), " ")
	return strings.TrimRight(strings.TrimSpace(t), " -–|,")
}

// TitleKey is a title's dedupe form (D-20): gender markers and work-mode words removed, then
// folded ("Senior Go Engineer (m/w/d) - Remote" and "senior go engineer" are one title).
func TitleKey(title string) string {
	t := modeWords.ReplaceAllString(CleanTitle(title), " ")
	return geo.Fold(t)
}
