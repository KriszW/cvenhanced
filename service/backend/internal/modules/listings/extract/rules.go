package extract

import (
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// folded is a text in its comparison form, padded with spaces so that a phrase matches only as
// whole words: has(" remote ") never matches "remoteness".
type folded string

func fold(parts ...string) folded {
	return folded(" " + geo.Fold(strings.Join(parts, " ")) + " ")
}

// has reports whether any phrase occurs as whole words; phrases are folded the same way.
func (f folded) has(phrases ...string) bool {
	for _, p := range phrases {
		if strings.Contains(string(f), " "+geo.Fold(p)+" ") {
			return true
		}
	}
	return false
}

// first returns the phrase that occurs earliest, and where; -1 when none does.
func (f folded) first(phrases ...string) (string, int) {
	best, at := "", -1
	for _, p := range phrases {
		if i := strings.Index(string(f), " "+geo.Fold(p)+" "); i >= 0 && (at < 0 || i < at) {
			best, at = p, i
		}
	}
	return best, at
}

// without removes every occurrence of the phrases.
func (f folded) without(phrases ...string) folded {
	s := string(f)
	for _, p := range phrases {
		s = strings.ReplaceAll(s, " "+geo.Fold(p)+" ", " ")
	}
	return folded(s)
}

// WorkMode is where the work is done.
type WorkMode string

// Work modes.
const (
	Remote          WorkMode = "remote"
	Hybrid          WorkMode = "hybrid"
	Onsite          WorkMode = "onsite"
	WorkModeUnknown WorkMode = "unknown"
)

// ParseWorkMode reads a work mode as the API and the database store it.
func ParseWorkMode(s string) WorkMode {
	switch WorkMode(s) {
	case Remote, Hybrid, Onsite:
		return WorkMode(s)
	}
	return WorkModeUnknown
}

var (
	hybridPhrases = []string{
		"hybrid", "hybrid work", "hybrid working", "partly remote", "partially remote", "part remote",
		"remote hybrid", "days in the office", "days in office", "days per week in the office", "office days",
		"anchor days", "option to work from home", "possibility to work from home", "option of working from home",
		"possibility of working from home", "option to work remotely", "possibility to work remotely",
		"remote working possibility", "remote work possibility", "possibility of remote work",
		"hybride", "hybride werken",
		"hibrid", "reszben tavmunka", "részben távmunka", "részleges home office", "nap home office",
		"napos home office", "home office lehetoseg", "home office lehetőség", "heti home office",
		"hybrides arbeiten", "teilweise remote", "teilweise homeoffice", "tage homeoffice", "tage remote", //nolint:misspell // German
		"homeoffice moglich", "homeoffice möglich", "mobiles arbeiten", "mobile arbeit",
	}
	remotePhrases = []string{
		"remote", "fully remote", "100 remote", "remote first", "remote only", "full remote", "work from home",
		"wfh", "work from anywhere", "remote work", "telecommute", "telecommuting", "distributed team",
		"tavmunka", "távmunka", "teljes home office", "teljesen remote", "home office", "homeoffice",
		"vollstandig remote", "vollständig remote", "100 homeoffice", "fernarbeit",
	}
	onsitePhrases = []string{
		"on site", "onsite", "on premise", "in office", "office based", "in person", "office first",
		"irodai munkavegzes", "irodai munkavégzés", "helyszini", "helyszíni", "irodaban", "irodában",
		"vor ort", "im buro", "im büro", "prasenz", "präsenz",
	}
	// In a description "on-site" also names perks ("on-site yoga", "on-site gym"), so it counts
	// only as part of a statement about the work.
	descriptionOnsitePhrases = []string{
		"on site role", "on site position", "on site job", "role is on site", "position is on site", "work on site",
		"working on site", "fully on site", "100 on site", "onsite role", "onsite position", "role is onsite",
		"work onsite", "working onsite", "fully onsite", "in office", "office based", "in person role", "office first",
		"five days in the office", "5 days in the office",
		"irodai munkavegzes", "irodai munkavégzés", "helyszini munkavegzes", "helyszíni munkavégzés", "irodaban dolgozol",
		"vor ort in", "arbeit vor ort", "im buro", "im büro", "prasenzpflicht", "präsenzpflicht",
	}
	notRemotePhrases = []string{
		"no remote", "not remote", "non remote", "remote not possible", "no home office", "nincs home office",
		"kein homeoffice", "kein remote", "keine remote",
	}
	// In a description "hybrid" and "remote" also name products and techniques ("hybrid cloud",
	// "remote monitoring"); those say nothing about where the work is done.
	notWorkModePhrases = []string{
		"hybrid cloud", "hybrid clouds", "hybrid multi cloud", "hybrid connectivity", "hybrid infrastructure",
		"hybrid environment", "hybrid environments", "hybrid system", "hybrid systems", "hybrid product",
		"hybrid products", "hybrid architecture", "hybrid architectures", "hybrid app", "hybrid apps",
		"hybrid mobile", "hybrid solution", "hybrid solutions", "hybrid network", "hybrid networks",
		"hybrid deployment", "hybrid deployments", "hybrid software", "hybrid search", "hybrid integration",
		"hybrid vehicle", "hybrid vehicles", "hybride cloud",
		"remote sensing", "remote monitoring", "remote support", "remote access", "remote control",
		"remote controlled", "remote management", "remote diagnostics", "remote procedure call",
		"remote patient monitoring",
	}
	// LinkedIn's recruiter tags; a posting carrying several of them states nothing.
	linkedInTags = []string{"li remote", "li hybrid", "li onsite"}
)

// descriptionWorkModeText drops what in a description does not speak about the work's place.
func descriptionWorkModeText(description string) folded {
	f := fold(description).without(notWorkModePhrases...)
	tags := 0
	for _, t := range linkedInTags {
		if f.has(t) {
			tags++
		}
	}
	if tags > 1 {
		f = f.without(linkedInTags...)
	}
	return f
}

// DetectWorkMode decides the work mode: the source's own field wins; otherwise rules over the
// title and location first, then the description (EN, HU, DE). Hybrid phrases beat remote ones
// (a hybrid job mentions remote days), remote beats onsite, and "no remote" means onsite.
func DetectWorkMode(source WorkMode, title, location, description string) WorkMode {
	if source != "" && source != WorkModeUnknown {
		return source
	}
	if mode := workModeIn(fold(title, " | ", location), onsitePhrases); mode != WorkModeUnknown {
		return mode
	}
	return workModeIn(descriptionWorkModeText(description), descriptionOnsitePhrases)
}

func workModeIn(f folded, onsite []string) WorkMode {
	negated := f.has(notRemotePhrases...)
	f = f.without(notRemotePhrases...)
	switch {
	case f.has(hybridPhrases...):
		return Hybrid
	case f.has(remotePhrases...):
		return Remote
	case f.has(onsite...) || negated:
		return Onsite
	}
	return WorkModeUnknown
}

// Seniority is the level a listing asks for.
type Seniority string

// Seniorities; lead covers lead, staff and principal.
const (
	Intern           Seniority = "intern"
	Junior           Seniority = "junior"
	Mid              Seniority = "mid"
	Senior           Seniority = "senior"
	Lead             Seniority = "lead"
	SeniorityUnknown Seniority = "unknown"
)

var seniorityPhrases = []struct {
	level   Seniority
	phrases []string
}{
	{Intern, []string{"intern", "internship", "trainee", "gyakornok", "praktikant", "praktikantin", "praktikum", "werkstudent", "werkstudentin", "working student"}},
	{Lead, []string{"lead", "tech lead", "team lead", "staff", "principal", "head of", "director", "vp of", "chief", "architect", "vezeto", "vezető", "csoportvezeto", "csoportvezető", "leiter", "leiterin", "teamleiter"}},
	{Senior, []string{"senior", "sr", "szenior", "experienced", "expert", "erfahrener", "erfahrene"}},
	{Junior, []string{"junior", "jr", "entry level", "graduate", "palyakezdo", "pályakezdő", "kezdo", "kezdő", "berufseinsteiger", "einsteiger"}},
	{Mid, []string{"mid", "mid level", "medior", "intermediate", "regular", "middle"}},
}

// ParseSeniority reads a seniority as stored.
func ParseSeniority(s string) Seniority {
	switch Seniority(s) {
	case Intern, Junior, Mid, Senior, Lead:
		return Seniority(s)
	}
	return SeniorityUnknown
}

// DetectSeniority takes the source's value when it states one, otherwise the title's words: the
// earliest level word in the title wins, and a senior title that also says staff or principal is
// lead. "Lead generation" and "staffing" are not levels.
func DetectSeniority(source Seniority, title string) Seniority {
	if source != "" && source != SeniorityUnknown {
		return source
	}
	f := fold(title).without("lead generation", "leads", "staffing", "staff augmentation", "chief of staff")
	best, at := SeniorityUnknown, -1
	for _, l := range seniorityPhrases {
		if _, i := f.first(l.phrases...); i >= 0 && (at < 0 || i < at) {
			best, at = l.level, i
		}
	}
	// "Senior Staff", "Senior Principal" are lead-level roles.
	if best == Senior && f.has("staff", "principal") {
		return Lead
	}
	// "Associate" is an entry level only when the title names no other level ("Associate
	// Software Engineer", but "Associate Director" is lead).
	if best == SeniorityUnknown && f.has("associate") {
		return Junior
	}
	return best
}

// EmploymentType is the kind of contract.
type EmploymentType string

// Employment types.
const (
	FullTime          EmploymentType = "full_time"
	PartTime          EmploymentType = "part_time"
	Contract          EmploymentType = "contract"
	B2B               EmploymentType = "b2b"
	Internship        EmploymentType = "internship"
	EmploymentUnknown EmploymentType = "unknown"
)

// ParseEmploymentType reads a source's or a stored value: "full_time", "Full-time", "FULL_TIME",
// "contractor", "freelance", "part time", "internship", "B2B".
func ParseEmploymentType(s string) EmploymentType {
	switch strings.Join(strings.Fields(geo.Fold(s)), " ") {
	case "full time", "fulltime", "full", "permanent", "vollzeit", "teljes munkaido":
		return FullTime
	case "part time", "parttime", "teilzeit", "reszmunkaido":
		return PartTime
	case "contract", "contractor", "freelance", "freelancer", "temporary", "temp", "per diem":
		return Contract
	case "b2b":
		return B2B
	case "internship", "intern", "praktikum":
		return Internship
	}
	return EmploymentUnknown
}

var employmentPhrases = []struct {
	kind    EmploymentType
	phrases []string
}{
	{B2B, []string{"b2b", "b2b contract", "b2b szerzodes", "b2b szerződés"}},
	{Internship, []string{"internship", "praktikum", "pflichtpraktikum", "gyakornoki"}},
	{PartTime, []string{"part time", "parttime", "teilzeit", "reszmunkaido", "részmunkaidő", "reszmunkaidos", "részmunkaidős"}},
	{Contract, []string{"contract", "contractor", "freelance", "freelancer", "freiberuflich", "befristet", "vallalkozoi", "vállalkozói", "megbizasi", "megbízási"}},
	{FullTime, []string{"full time", "fulltime", "vollzeit", "teljes munkaido", "teljes munkaidő", "teljes munkaidos", "teljes munkaidős", "permanent"}},
}

// The description says more in passing ("a permanent contract", "full-time team"), so it uses
// stricter phrases and checks full-time before contract.
var descriptionEmploymentPhrases = []struct {
	kind    EmploymentType
	phrases []string
}{
	// "B2B" alone in a description is usually the market ("B2B SaaS"), not the contract.
	{B2B, []string{"b2b contract", "b2b agreement", "b2b szerzodes", "b2b szerződés", "umowa b2b", "kontrakt b2b", "on b2b", "via b2b"}},
	{Internship, []string{"internship", "pflichtpraktikum", "gyakornoki program"}},
	{PartTime, []string{"part time position", "part time role", "part time job", "teilzeit", "reszmunkaido", "részmunkaidő", "reszmunkaidos", "részmunkaidős"}},
	{FullTime, []string{"full time", "fulltime", "vollzeit", "teljes munkaido", "teljes munkaidő", "teljes munkaidos", "teljes munkaidős"}},
	// "contractor" alone is often someone else ("vendor/contractor relationships").
	{Contract, []string{"contract role", "contract position", "contract basis", "on a contract", "as a contractor",
		"independent contractor", "contractor role", "contractor position", "contractor basis", "freelance", "freelancer",
		"freiberuflich", "vallalkozoi", "vállalkozói", "megbizasi", "megbízási"}},
}

// DetectEmploymentType takes the source's value when it states one, otherwise the first rule
// that the title meets (B2B, internship, part-time, contract, full-time), then the description's.
// The title may carry the salary text too ("25 000–30 000 PLN net (B2B)").
func DetectEmploymentType(source EmploymentType, title, description string) EmploymentType {
	if source != "" && source != EmploymentUnknown {
		return source
	}
	for _, e := range employmentPhrases {
		if fold(title).has(e.phrases...) {
			return e.kind
		}
	}
	d := fold(description)
	for _, e := range descriptionEmploymentPhrases {
		if d.has(e.phrases...) {
			return e.kind
		}
	}
	return EmploymentUnknown
}
