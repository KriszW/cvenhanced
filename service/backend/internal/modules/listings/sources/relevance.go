package sources

import (
	"regexp"
	"slices"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract/roles"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// IsITJob reports whether a posting is plausibly an IT job, for sources that list every kind of
// job (A-18: Arbeitnow). It looks at what the source says about the job, never its description
// (a sales or accounting job often names software): a tag (or job type) that says so ("IT",
// "Software Development", "Tech"), a technology of the extraction dictionary in the title or a
// tag, or an IT role in the title (English, German, Hungarian, French): a developer, programmer
// or Entwickler that is not a business or product developer, an engineer, architect or
// administrator of software, data, platforms, networks or systems, DevOps, data science, QA and
// test automation, and the role dictionary of the CV import. A "Sales Engineer", an
// "Elektroniker" or a "Kfz-Mechatroniker" is not one. It errs on keeping a job: dropping an IT
// job loses an alert, keeping another costs a line on the Listings page.
func IsITJob(title string, tags []string) bool {
	for _, tag := range tags {
		if itTag(tag) {
			return true
		}
	}
	for _, t := range extract.TechStack(tags, title, "") {
		if !notATechSignal[t] {
			return true
		}
	}
	return itTitle(title)
}

// Technologies of the dictionary that name a product sales, design or office jobs work with as
// much as IT jobs do ("Salesforce Account Executive", "Oracle Account Manager", "Figma" for a
// designer), or a common word ("Chef de projet", a "Vault"); an IT job names them with a role
// word anyway.
var notATechSignal = map[string]bool{
	"Figma": true, "Jira": true, "Salesforce": true, "Shopify": true, "WordPress": true, "Magento": true,
	"Oracle Database": true, "Chef": true, "Vault": true,
}

// itTagPhrases are folded word sequences that make a tag an IT one. "Engineering" alone is not:
// avionics, propulsion and certification teams carry it too.
var itTagPhrases = phrases("it", "software", "tech", "technology", "technologies", "information technology",
	"informatik", "informatique", "informatica", "edv", "ikt", "ict", "devops", "data science", "data engineering",
	"machine learning", "ai engineering", "cybersecurity", "it security")

func itTag(tag string) bool {
	return containsPhrase(strings.Fields(geo.Fold(tag)), itTagPhrases)
}

// itToken finds IT and EDV as words, as written ("IT-Systemadministrator", "Lead IT Auditor"):
// folded, "it" would be the English pronoun.
var itToken = regexp.MustCompile(`(^|[^\p{L}\p{N}])(IT|EDV|ICT|IKT)([^\p{L}\p{N}]|$)`)

// itTitlePhrases make a title an IT one wherever they appear.
var itTitlePhrases = phrases(
	"programmer", "programmers", "coder", "devops", "devsecops", "mlops", "sre", "sdet",
	"site reliability", "frontend", "front end", "backend", "back end", "fullstack", "full stack", "sysadmin", "dba",
	"data scientist", "data scientists", "data science", "data engineer", "data engineering", "data analyst",
	"data analytics", "data architect", "data platform", "data warehouse", "big data", "analytics engineer",
	"machine learning", "deep learning", "computer vision", "test automation", "automation tester", "qa engineer",
	"qa tester", "qa automation", "qa analyst", "qa lead", "tester", "testerin", "engineering manager",
	"cybersecurity", "cyber security", "penetration tester", "pentester", "scrum master", "ingenieur logiciel",
	"ingenieure logiciel", "ingenieur devops", "ingenieur data", "ingenieur cloud", "ingenieur informatique",
	"rendszergazda", "programozo", "tesztelo", "webfejleszto")

// Word parts that make any word containing them an IT one (German and Hungarian compounds:
// "Softwareentwicklerin", "Wirtschaftsinformatiker", "Datenbankadministrator").
var itWordParts = []string{"software", "informatik", "informatiq", "informatica", "informatics", "devops",
	"programmier", "datenbank", "szoftver", "testautomati", "fullstack", "frontend", "backend", "webentwick", //nolint:misspell // German
	"sysadmin", "cyber"}

// Developer words, unless the word before (or the compound's head) makes them another trade:
// a business, product or real-estate developer.
var developerWords = []string{"developer", "entwickler", "developpeu", "fejleszto", "desarrollador", "sviluppatore"}

var notSoftwareDevelopment = []string{"business", "geschafts", "personal", "personnel", "people", "organisations",
	"organization", "organisation", "organizational", "produkt", "product", "immobilien", "property", "real", //nolint:misspell // German
	"projekt", "vertriebs", "sales", "markt", "market", "talent", "hardware", "elektronik", "mechanik", "konstruktions",
	"rezeptur", "verpackungs", "textil", "kompetenz", "uzlet", "termek", "szervezet", "hr", "commercial", "partner"}

// Engineers, architects and administrators are IT ones only with the right word before them
// ("Platform Engineer", "AI Architect", "Network Administrator"), or as a German compound with
// it ("Cloudarchitekt", "Systemadministrator").
var (
	engineerWords      = []string{"engineer", "engineers", "ingenieur"}
	architectWords     = []string{"architect", "architekt"} // "architect" also finds the French form
	administratorWords = []string{"administrator", "administrateur", "administrador", "admin"}
)

var engineerQualifiers = words("software", "platform", "devops", "sre", "reliability", "data", "ml", "ai", "ki",
	"llm", "learning", "qa", "test", "security", "cloud", "infrastructure", "network", "netzwerk", "web", "mobile",
	"ios", "android", "app", "application", "applications", "embedded", "firmware", "product", "deployed",
	"analytics", "linux", "hpc", "database", "api", "release", "build", "devsecops", "mlops", "dataops",
	"observability", "integration", "stack", "end", "it", "edv", "daten", "system", "systems", "computer")

var architectQualifiers = words("software", "solution", "solutions", "cloud", "it", "data", "ai", "ki", "technical",
	"security", "enterprise", "application", "applications", "system", "systems", "integration", "platform",
	"infrastructure", "network", "netzwerk", "daten", "api", "edv")

var administratorQualifiers = words("system", "systems", "systeme", "systemes", "it", "edv", "network", "netzwerk",
	"database", "datenbank", "linux", "windows", "cloud", "server", "reseau", "reseaux", "unix", "sap", "salesforce")

// Engineer words that are not IT even with a qualifier before them: a "Systems Engineer" of
// avionics is the word before "system".
var hardwareSystems = words("avionics", "fluid", "propulsion", "flight", "vehicle", "power", "energy", "electrical",
	"mechanical", "hvac", "building", "railway", "satellite", "space", "automotive", "medical", "financial", "control",
	"controls")

func itTitle(title string) bool {
	if itToken.MatchString(title) {
		return true
	}
	w := strings.Fields(geo.Fold(extract.CleanTitle(title)))
	if len(w) == 0 {
		return false
	}
	if containsPhrase(w, itTitlePhrases) {
		return true
	}
	for i, word := range w {
		prev, next := "", ""
		if i > 0 {
			prev = w[i-1]
		}
		if i+1 < len(w) {
			next = w[i+1]
		}
		for _, part := range itWordParts {
			if strings.Contains(word, part) {
				return true
			}
		}
		if head, ok := compound(word, developerWords); ok && !slices.Contains(notSoftwareDevelopment, prev) &&
			(head == "" || !hasPrefixIn(head, notSoftwareDevelopment)) {
			return true
		}
		if head, ok := compound(word, engineerWords); ok {
			if head != "" && qualifies(head, engineerQualifiers) {
				return true
			}
			if head == "" && engineerQualifiers[prev] && (!isSystem(prev) || !hardwareSystems[before(w, i-1)]) {
				return true
			}
			if word == "ingenieur" && (next == "logiciel" || next == "devops" || next == "informatique") {
				return true
			}
		}
		if head, ok := compound(word, architectWords); ok && (qualifies(head, architectQualifiers) || architectQualifiers[prev]) {
			return true
		}
		if head, ok := compound(word, administratorWords); ok &&
			(qualifies(head, administratorQualifiers) || administratorQualifiers[prev] || administratorQualifiers[next]) {
			return true
		}
	}
	return slices.ContainsFunc(roles.Find(title), func(m roles.Mention) bool { return !genericRoles[m.Role] })
}

// Roles of the dictionary that other trades have too ("Team Lead Customer Support"; "engineering
// manager" also stands for a "Corporate Development Manager": its own phrase above covers it).
var genericRoles = map[string]bool{"team lead": true, "engineering manager": true}

// compound reports whether word is one of stems, possibly with a head before it ("software" in
// "softwareentwickler") and an inflection after it ("entwicklerin", "fejlesztok"). head is what
// comes before the stem.
func compound(word string, stems []string) (string, bool) {
	for _, s := range stems {
		if i := strings.Index(word, s); i >= 0 {
			return word[:i], true
		}
	}
	return "", false
}

func qualifies(head string, qualifiers map[string]bool) bool {
	return head != "" && (qualifiers[head] || qualifiers[strings.TrimSuffix(head, "s")])
}

func hasPrefixIn(head string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(head, p) })
}

func isSystem(w string) bool { return w == "system" || w == "systems" }

func before(w []string, i int) string {
	if i > 0 {
		return w[i-1]
	}
	return ""
}

func words(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

func phrases(ps ...string) [][]string {
	out := make([][]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, strings.Fields(p))
	}
	return out
}

// containsPhrase reports whether words holds one of the phrases as consecutive whole words.
func containsPhrase(w []string, ps [][]string) bool {
	for _, p := range ps {
		for i := 0; i+len(p) <= len(w); i++ {
			if slices.Equal(w[i:i+len(p)], p) {
				return true
			}
		}
	}
	return false
}
