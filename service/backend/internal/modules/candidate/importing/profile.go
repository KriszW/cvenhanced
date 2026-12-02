package importing

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/textsearch"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// ErrProfileEmpty is a profile that holds nothing a CV could take.
var ErrProfileEmpty = errors.New("the profile has nothing to import")

// profileNetwork names the profile in the CV's online profiles (the owner's own profile link,
// which application forms ask for by this name; D-28's reading).
const profileNetwork = "LinkedIn"

// Profile is the owner's LinkedIn profile as the browser extension read it (the contract's
// ProfileCapture), in plain types.
type Profile struct {
	URL            string
	Name           string
	Headline       string
	Location       string
	About          string
	Experience     []ProfilePosition
	Education      []ProfileEducation
	Skills         []string
	Certifications []ProfileCertification
	Languages      []ProfileLanguage
	Projects       []ProfileProject
	// Sections are the sections the extension read.
	Sections []string
}

// ProfilePosition is one position; grouped positions arrive one by one, each with its company.
type ProfilePosition struct {
	Company, Title, Location, EmploymentType string
	// Start and End are YYYY-MM or YYYY, else the page's words; an empty End is the current one.
	Start, End string
	Lines      []string
}

// ProfileEducation is one school.
type ProfileEducation struct {
	School, Degree, Field, Grade string
	Start, End                   string
	Lines                        []string
}

// ProfileCertification is one licence or certification.
type ProfileCertification struct {
	Name, Issuer, Issued, URL string
}

// ProfileLanguage is one language and its level in the page's words.
type ProfileLanguage struct {
	Language, Proficiency string
}

// ProfileProject is one project.
type ProfileProject struct {
	Name, Start, End, URL string
	Lines                 []string
}

// FromProfile maps a profile onto a CV draft without AI: positions become work entries with
// their description lines as bullet points (bullet signs removed), dates are read in English,
// Hungarian and German ("Mar 2021", "2021. márc.", "März 2021", "Present", "jelenleg", "heute"),
// the skills become one skill group, the profile's address an online profile, and a language
// level is mapped to CEFR where the profile's wording is clear. Every value it cannot read is
// flagged (dropped, or kept to check). A profile with nothing for a CV is ErrProfileEmpty.
func FromProfile(p Profile, newID func() uuid.UUID) (cvdoc.Document, []domain.Flag, error) {
	b := &builder{newID: newID, levels: cefrFromProficiency, employment: employmentFromWords}
	raw := rawDraft{Basics: rawBasics{
		Name:     p.Name,
		Headline: p.Headline,
		Summary:  p.About,
		Location: profileLocation(p.Location),
	}}
	if handle := profileHandle(p.URL); handle != "" {
		raw.Basics.Profiles = []rawProfile{{Network: profileNetwork, Username: handle, URL: p.URL}}
	}
	for _, w := range p.Experience {
		raw.Work = append(raw.Work, rawWork{Company: w.Company, Position: w.Title, Location: w.Location,
			EmploymentType: w.EmploymentType, StartDate: profileDate(w.Start), EndDate: profileEnd(w.End), Highlights: w.Lines})
	}
	for _, e := range p.Education {
		raw.Education = append(raw.Education, rawEducation{Institution: e.School, StudyType: e.Degree, Area: e.Field,
			Score: e.Grade, StartDate: profileDate(e.Start), EndDate: profileEnd(e.End), Highlights: e.Lines})
	}
	if len(p.Skills) > 0 {
		// One group, named as the CV's heading of the section in the draft's language.
		raw.Skills = []rawSkill{{Name: cvdoc.WordsFor(cvdoc.DefaultLanguage, nil).Heading("skills"), Keywords: p.Skills}}
	}
	for _, c := range p.Certifications {
		raw.Certifications = append(raw.Certifications, rawCertification{Name: c.Name, Issuer: c.Issuer, Date: profileDate(c.Issued), URL: c.URL})
	}
	for _, l := range p.Languages {
		raw.Languages = append(raw.Languages, rawLanguage{Language: l.Language, Fluency: l.Proficiency})
	}
	for _, pr := range p.Projects {
		raw.Projects = append(raw.Projects, rawProject{Name: pr.Name, Highlights: pr.Lines, URL: pr.URL,
			StartDate: profileDate(pr.Start), EndDate: profileEnd(pr.End)})
	}
	doc := b.build(raw)
	b.settle(&doc)
	if doc.Basics.Name == "" && doc.Basics.Headline == "" && doc.Basics.Summary == "" && countItems(doc) == 0 {
		return cvdoc.Document{}, nil, ErrProfileEmpty
	}
	return doc, nonNilFlags(b.flags), nil
}

// ProfileFileName is how a profile import is listed: its address without the scheme or a trailing
// slash ("www.linkedin.com/in/alex-example"), at most 200 characters.
func ProfileFileName(profileURL string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(profileURL, "https://"), "http://"), "/")
	return truncateRunes(name, 200)
}

// profileHandle is the profile's public name, the part after /in/.
func profileHandle(profileURL string) string {
	u, err := url.Parse(profileURL)
	if err != nil {
		return ""
	}
	handle, ok := strings.CutPrefix(strings.Trim(u.Path, "/"), "in/")
	if !ok || strings.Contains(handle, "/") {
		return ""
	}
	return handle
}

var (
	isoMonth = regexp.MustCompile(`^(\d{4})-(\d{2})(?:-(\d{2}))?$`)
	isoYear  = regexp.MustCompile(`^\d{4}$`)
)

// profileDate reads a profile date: YYYY-MM, YYYY-MM-DD and YYYY as they are, or a month (a name
// in English, Hungarian or German, or a number) and a year in any order ("Mar 2021", "2021. márc.",
// "März 2021", "03/2021"), as YYYY-MM. Anything else is returned as written, so the builder
// flags it (and a work entry without a start is left out).
func profileDate(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || isoYear.MatchString(v) || isoMonth.MatchString(v) {
		return v
	}
	tokens := strings.FieldsFunc(textsearch.Fold(v), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	year, month := "", 0
	for _, tok := range tokens {
		switch {
		case yearPattern.MatchString(tok):
			if year != "" {
				return v
			}
			year = tok
		case monthOf(tok) > 0:
			if month != 0 {
				return v
			}
			month = monthOf(tok)
		default:
			return v
		}
	}
	switch {
	case year == "":
		return v
	case month == 0:
		return year
	default:
		return year + "-" + pad2(strconv.Itoa(month))
	}
}

// monthOf is the month a token names (a number 1–12, or a month name or its abbreviation in
// English, Hungarian or German), else 0.
func monthOf(tok string) int {
	if len(tok) > 10 {
		return 0
	}
	for m := 1; m <= 12; m++ {
		if isMonth(tok, m) {
			return m
		}
	}
	return 0
}

// presentWords are how a profile says "until now" (folded): the end of a current position.
var presentWords = map[string]bool{
	"present": true, "now": true, "current": true, "currently": true, "today": true,
	"jelenleg": true, "jelen": true, "napjainkig": true,
	"heute": true, "bis heute": true, "aktuell": true, "derzeit": true,
}

// profileEnd is profileDate for an end: a present word is no end.
func profileEnd(v string) string {
	if presentWords[normalise(v)] {
		return ""
	}
	return profileDate(v)
}

// proficiencyLevels map the five levels profiles use, in English, Hungarian and German (folded),
// onto CEFR; checked in this order.
var proficiencyLevels = []struct {
	words []string
	level cvdoc.Fluency
}{
	{[]string{"native", "bilingual", "anyanyelv", "ketnyelvu", "muttersprach", "zweisprachig"}, cvdoc.FluencyNative},
	{[]string{"full professional", "teljes koru szakmai", "teljes szakmai", "verhandlungssicher"}, cvdoc.FluencyC1},
	// "Fließend" folds to "fliesend" (textsearch.Fold maps ß to s).
	{[]string{"professional working", "szakmai munkavegzes", "fliesend", "fliessend"}, cvdoc.FluencyB2},
	{[]string{"limited working", "korlatozott", "gute kenntnisse"}, cvdoc.FluencyB1},
	{[]string{"elementary", "alapfoku", "alapszint", "grundkenntnisse"}, cvdoc.FluencyA2},
}

// cefrFromProficiency maps a profile's language level onto CEFR: the profile's own five levels in
// English, Hungarian or German, else the words of cefrFromWords; other words are not guessed.
func cefrFromProficiency(v string) (cvdoc.Fluency, bool) {
	w := normalise(v)
	if w == "" {
		return "", false
	}
	for _, row := range proficiencyLevels {
		for _, word := range row.words {
			if strings.Contains(w, word) {
				return row.level, true
			}
		}
	}
	return cefrFromWords(v)
}

// employmentWords map employment types in English, Hungarian and German (folded) onto the CV's
// values. Types the CV has no value for ("Self-employed", "Seasonal") are not mapped.
var employmentWords = map[string]string{
	"full time": "full_time", "fulltime": "full_time", "teljes munkaido": "full_time", "teljes munkaidos": "full_time", "vollzeit": "full_time",
	"part time": "part_time", "parttime": "part_time", "reszmunkaido": "part_time", "reszmunkaidos": "part_time", "teilzeit": "part_time",
	"contract": "contract", "szerzodeses": "contract", "vertrag": "contract",
	"freelance": "freelance", "szabaduszo": "freelance", "freiberuflich": "freelance",
	"internship": "internship", "gyakornok": "internship", "gyakornoki": "internship", "praktikum": "internship",
	"apprenticeship": "apprenticeship", "tanuloszerzodes": "apprenticeship", "tanuloszerzodeses": "apprenticeship", "ausbildung": "apprenticeship",
	"temporary": "temporary", "ideiglenes": "temporary", "befristet": "temporary",
}

func employmentFromWords(v string) (string, bool) {
	out, ok := employmentWords[normalise(v)]
	return out, ok
}

// profileLocation splits a profile's place ("Budapest, Hungary", "Szeged, Csongrád, Magyarország",
// "München, Bayern, Deutschland") into city, region and country: the last part is the country when
// it names one in English, Hungarian or German, the first the city, the rest the region.
func profileLocation(text string) rawLocation {
	var parts []string
	for _, p := range strings.Split(text, ",") {
		if p = cleanLine(p); p != "" {
			parts = append(parts, p)
		}
	}
	var loc rawLocation
	if n := len(parts); n > 0 {
		if code, ok := countryCode(parts[n-1]); ok {
			loc.CountryCode = code
			parts = parts[:n-1]
		}
	}
	if len(parts) > 0 {
		loc.City = parts[0]
	}
	if len(parts) > 1 {
		region := strings.Join(parts[1:], ", ")
		if normalise(region) != normalise(loc.City) {
			loc.Region = region
		}
	}
	return loc
}

var (
	countriesOnce sync.Once
	countries     map[string]string
)

// countryCode is the ISO 3166 code of a country named in English, Hungarian or German.
func countryCode(name string) (string, bool) {
	countriesOnce.Do(func() {
		countries = map[string]string{}
		namers := []display.Namer{display.Regions(language.English), display.Regions(language.Hungarian), display.Regions(language.German)}
		for a := 'A'; a <= 'Z'; a++ {
			for b := 'A'; b <= 'Z'; b++ {
				region, err := language.ParseRegion(string([]rune{a, b}))
				if err != nil || !region.IsCountry() {
					continue
				}
				for _, n := range namers {
					if text := n.Name(region); text != "" {
						countries[normalise(text)] = region.String()
					}
				}
			}
		}
	})
	code, ok := countries[normalise(name)]
	return code, ok
}
