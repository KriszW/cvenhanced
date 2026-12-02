package importing

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// rawDraft is a CV as a source gives it, before the rules of a CvDocument: the AI's answer
// (the JSON of Schema; null reads as "") or a JSON Resume mapped onto the same fields.
type rawDraft struct {
	Language       string             `json:"language"`
	Basics         rawBasics          `json:"basics"`
	Work           []rawWork          `json:"work"`
	Education      []rawEducation     `json:"education"`
	Skills         []rawSkill         `json:"skills"`
	Projects       []rawProject       `json:"projects"`
	Certifications []rawCertification `json:"certifications"`
	Languages      []rawLanguage      `json:"languages"`
	Awards         []rawAward         `json:"awards"`
	Publications   []rawPublication   `json:"publications"`
	Volunteer      []rawVolunteer     `json:"volunteer"`
	Interests      []rawInterest      `json:"interests"`
}

type rawBasics struct {
	Name     string       `json:"name"`
	Headline string       `json:"headline"`
	Email    string       `json:"email"`
	Phone    string       `json:"phone"`
	Website  string       `json:"website"`
	Summary  string       `json:"summary"`
	Location rawLocation  `json:"location"`
	Profiles []rawProfile `json:"profiles"`
}

type rawLocation struct {
	Address     string `json:"address"`
	PostalCode  string `json:"postal_code"`
	City        string `json:"city"`
	Region      string `json:"region"`
	CountryCode string `json:"country_code"`
}

type rawProfile struct {
	Network  string `json:"network"`
	Username string `json:"username"`
	URL      string `json:"url"`
}

type rawWork struct {
	Company        string   `json:"company"`
	Position       string   `json:"position"`
	Location       string   `json:"location"`
	EmploymentType string   `json:"employment_type"`
	StartDate      string   `json:"start_date"`
	EndDate        string   `json:"end_date"`
	Summary        string   `json:"summary"`
	Highlights     []string `json:"highlights"`
	URL            string   `json:"url"`
}

type rawEducation struct {
	Institution string   `json:"institution"`
	Area        string   `json:"area"`
	StudyType   string   `json:"study_type"`
	StartDate   string   `json:"start_date"`
	EndDate     string   `json:"end_date"`
	Score       string   `json:"score"`
	Courses     []string `json:"courses"`
	Highlights  []string `json:"highlights"`
}

type rawSkill struct {
	Name     string   `json:"name"`
	Level    string   `json:"level"`
	Category string   `json:"category"`
	Keywords []string `json:"keywords"`
}

type rawProject struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Highlights  []string `json:"highlights"`
	Keywords    []string `json:"keywords"`
	URL         string   `json:"url"`
	StartDate   string   `json:"start_date"`
	EndDate     string   `json:"end_date"`
}

type rawCertification struct {
	Name   string `json:"name"`
	Issuer string `json:"issuer"`
	Date   string `json:"date"`
	URL    string `json:"url"`
}

type rawLanguage struct {
	Language string `json:"language"`
	Fluency  string `json:"fluency"`
}

type rawAward struct {
	Title   string `json:"title"`
	Awarder string `json:"awarder"`
	Date    string `json:"date"`
	Summary string `json:"summary"`
}

type rawPublication struct {
	Name        string `json:"name"`
	Publisher   string `json:"publisher"`
	ReleaseDate string `json:"release_date"`
	URL         string `json:"url"`
	Summary     string `json:"summary"`
}

type rawVolunteer struct {
	Organization string   `json:"organization"`
	Position     string   `json:"position"`
	StartDate    string   `json:"start_date"`
	EndDate      string   `json:"end_date"`
	Summary      string   `json:"summary"`
	Highlights   []string `json:"highlights"`
}

type rawInterest struct {
	Name     string   `json:"name"`
	Keywords []string `json:"keywords"`
}

// builder turns a rawDraft into a CvDocument within its limits. With a checker (the AI's draft)
// it also drops what the text does not contain; every change is a flag.
type builder struct {
	check *checker
	newID func() uuid.UUID
	flags []domain.Flag
	// levels maps a free-text language level to a CEFR level (JSON Resume); nil: the source gives
	// levels already (the AI's enum).
	levels func(string) (cvdoc.Fluency, bool)
	// employment maps an employment type in words ("Full-time", "Vollzeit") to the CV's value; a
	// word it does not know is flagged. nil: an unknown value is left out (the AI's enum).
	employment func(string) (string, bool)
}

func (b *builder) drop(code domain.FlagCode, path, value string) {
	b.flags = append(b.flags, domain.Flag{Code: code, Action: domain.ActionDropped, Path: path, Value: truncateRunes(value, domain.MaxFlagValue)})
}

// scope collects one item's flags (paths relative to the item) until the item is kept or
// dropped. The basics are a scope that is never dropped.
type scope struct {
	b       *builder
	flags   []domain.Flag
	dropped *domain.Flag
}

func (b *builder) scope() *scope { return &scope{b: b} }

func (s *scope) flag(code domain.FlagCode, action, field, value string) {
	s.flags = append(s.flags, domain.Flag{Code: code, Action: action, Path: field, Value: truncateRunes(value, domain.MaxFlagValue)})
}

// drop leaves the whole item out (the first reason counts).
func (s *scope) drop(code domain.FlagCode, value string) {
	if s.dropped == nil {
		s.dropped = &domain.Flag{Code: code, Action: domain.ActionDropped, Value: truncateRunes(value, domain.MaxFlagValue)}
	}
}

// keep adds the item's flags under its path; it reports false (and flags the item) when the item
// was dropped.
func (s *scope) keep(section string, index int) bool {
	if s.dropped != nil {
		f := *s.dropped
		f.Path = "/" + section
		s.b.flags = append(s.b.flags, f)
		return false
	}
	for _, f := range s.flags {
		f.Path = fmt.Sprintf("/%s/%d%s", section, index, f.Path)
		s.b.flags = append(s.b.flags, f)
	}
	return true
}

// keepBasics adds the basics' flags.
func (s *scope) keepBasics() {
	for _, f := range s.flags {
		f.Path = "/basics" + f.Path
		s.b.flags = append(s.b.flags, f)
	}
}

// line is a one-line value: cleaned, shortened to max (flagged), and checked for invented
// numbers. An empty result means "not given" (or dropped, flagged).
func (s *scope) line(field, v string, maxLen int) string {
	return s.text(field, cleanLine(v), maxLen)
}

// para is a multi-line value (a summary): lines cleaned, at most one empty line in a row.
func (s *scope) para(field, v string, maxLen int) string {
	return s.text(field, cleanLines(strings.Split(strings.ReplaceAll(v, "\r\n", "\n"), "\n")), maxLen)
}

func (s *scope) text(field, v string, maxLen int) string {
	if v == "" {
		return ""
	}
	if s.b.check != nil {
		if n := s.b.check.newNumbers(v); len(n) > 0 {
			s.flag(domain.FlagNumberNotFound, domain.ActionDropped, field, v)
			return ""
		}
	}
	if utf8.RuneCountInString(v) > maxLen {
		s.flag(domain.FlagTextShortened, domain.ActionKept, field, v)
		v = strings.TrimSpace(truncateRunes(v, maxLen))
	}
	return v
}

// required is line for a field the item cannot be without: a missing or dropped value drops the
// item.
func (s *scope) required(field, v string, maxLen int, label string) string {
	before := len(s.flags)
	out := s.line(field, v, maxLen)
	if out == "" {
		reason := domain.FlagInvalidValue
		if len(s.flags) > before && s.flags[len(s.flags)-1].Code == domain.FlagNumberNotFound {
			reason = domain.FlagNumberNotFound
			s.flags = s.flags[:before]
		}
		s.drop(reason, label)
	}
	return out
}

// organisation is a company, school or other organisation: with a checker it must be in the text.
// A required one that is not drops the item; an optional one is cleared.
func (s *scope) organisation(field, v string, required bool, label string) string {
	out := s.line(field, v, cvdoc.MaxShortText)
	if out != "" && s.b.check != nil && !s.b.check.hasOrganisation(out) {
		if required {
			s.drop(domain.FlagOrganisationNotFound, out)
			return ""
		}
		s.flag(domain.FlagOrganisationNotFound, domain.ActionDropped, field, out)
		return ""
	}
	if out == "" && required {
		s.drop(domain.FlagInvalidValue, label)
	}
	return out
}

// name is the name of a skill, certificate, project and the like: with a checker it must be in the
// text, else the item is dropped.
func (s *scope) name(field, v string, maxLen int, label string) string {
	out := s.required(field, v, maxLen, label)
	if out != "" && s.b.check != nil && !s.b.check.has(out) {
		s.drop(domain.FlagNotInText, out)
		return ""
	}
	return out
}

// words is a list of short names (keywords, courses): cleaned, repeats and empty ones left out,
// with a checker only those in the text.
func (s *scope) words(field string, items []string, maxItems, maxLen int) []string {
	out := []string{}
	for _, item := range items {
		v := cleanLine(item)
		if v == "" || slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, v) }) {
			continue
		}
		if s.b.check != nil && !s.b.check.has(v) {
			s.flag(domain.FlagNotInText, domain.ActionDropped, field, v)
			continue
		}
		if utf8.RuneCountInString(v) > maxLen {
			s.flag(domain.FlagTextShortened, domain.ActionKept, field, v)
			v = strings.TrimSpace(truncateRunes(v, maxLen))
		}
		if len(out) >= maxItems {
			s.flag(domain.FlagLimitExceeded, domain.ActionDropped, field, v)
			continue
		}
		out = append(out, v)
	}
	return out
}

// bullets is a list of bullet points (highlights): cleaned (a leading bullet sign removed), empty
// ones left out, each checked for invented numbers.
func (s *scope) bullets(items []string) []string {
	const field, maxItems, maxLen = "/highlights", cvdoc.MaxHighlights, cvdoc.MaxHighlight
	out := []string{}
	for _, item := range items {
		v := strings.TrimLeft(cleanLine(item), "•·‣▪◦●*-– ")
		if v == "" {
			continue
		}
		if s.b.check != nil && len(s.b.check.newNumbers(v)) > 0 {
			s.flag(domain.FlagNumberNotFound, domain.ActionDropped, field, v)
			continue
		}
		if utf8.RuneCountInString(v) > maxLen {
			s.flag(domain.FlagTextShortened, domain.ActionKept, fmt.Sprintf("%s/%d", field, len(out)), v)
			v = strings.TrimSpace(truncateRunes(v, maxLen))
		}
		if len(out) >= maxItems {
			s.flag(domain.FlagLimitExceeded, domain.ActionDropped, field, v)
			continue
		}
		out = append(out, v)
	}
	return out
}

var rawDatePattern = regexp.MustCompile(`^(\d{4})(?:-(\d{1,2}))?(?:-(\d{1,2}))?`)

func pad2(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

// date reads a date as YYYY-MM or YYYY-MM-DD. A year alone becomes January of it (flagged: check
// the month). With a checker its year must be in the text (else it is dropped) and its month next
// to it (else flagged). A missing or dropped required date drops the item.
func (s *scope) date(field, v string, required bool, label string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		if required {
			s.drop(domain.FlagInvalidValue, label)
		}
		return ""
	}
	out, yearOnly := "", false
	if m := rawDatePattern.FindStringSubmatch(v); m != nil {
		switch {
		case m[2] == "":
			out, yearOnly = m[1]+"-01", true
		case m[3] == "":
			out = m[1] + "-" + pad2(m[2])
		default:
			out = m[1] + "-" + pad2(m[2]) + "-" + pad2(m[3])
		}
	}
	if !cvdoc.ValidDate(out) {
		if required {
			s.drop(domain.FlagInvalidValue, label+" ("+v+")")
		} else {
			s.flag(domain.FlagInvalidValue, domain.ActionDropped, field, v)
		}
		return ""
	}
	if s.b.check != nil {
		year, month := s.b.check.date(out)
		if !year {
			if required {
				s.drop(domain.FlagDateNotFound, label+" ("+v+")")
			} else {
				s.flag(domain.FlagDateNotFound, domain.ActionDropped, field, v)
			}
			return ""
		}
		if !month {
			yearOnly = true
		}
	}
	if yearOnly {
		s.flag(domain.FlagDateMonthUnverified, domain.ActionKept, field, out)
	}
	return out
}

// period reads a start and an end date; an end before the start is dropped.
func (s *scope) period(startRaw, endRaw string, startRequired bool, label string) (string, string) {
	start := s.date("/start_date", startRaw, startRequired, label)
	end := s.date("/end_date", endRaw, false, label)
	if start != "" && end != "" && end[:7] < start[:7] {
		s.flag(domain.FlagInvalidValue, domain.ActionDropped, "/end_date", end)
		end = ""
	}
	return start, end
}

// url is a web address: http(s), "https://" added to a bare host; with a checker it must be in the
// text or a link of the file.
func (s *scope) url(field, v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if !strings.Contains(v, "://") && strings.Contains(v, ".") && !strings.ContainsAny(v, " @") {
		v = "https://" + v
	}
	if utf8.RuneCountInString(v) > cvdoc.MaxURL || !cvdoc.ValidURL(v) {
		s.flag(domain.FlagInvalidValue, domain.ActionDropped, field, v)
		return ""
	}
	if s.b.check != nil && !s.b.check.hasURL(v) {
		s.flag(domain.FlagContactNotFound, domain.ActionDropped, field, v)
		return ""
	}
	return v
}

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

func (s *scope) email(field, v string) string {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "mailto:"))
	if v == "" {
		return ""
	}
	if len(v) > cvdoc.MaxEmail || !emailPattern.MatchString(v) {
		s.flag(domain.FlagInvalidValue, domain.ActionDropped, field, v)
		return ""
	}
	if s.b.check != nil && !s.b.check.hasEmail(v) {
		s.flag(domain.FlagContactNotFound, domain.ActionDropped, field, v)
		return ""
	}
	return v
}

func (s *scope) phone(field, v string) string {
	v = cleanLine(v)
	if v == "" {
		return ""
	}
	if utf8.RuneCountInString(v) > cvdoc.MaxPhone {
		s.flag(domain.FlagInvalidValue, domain.ActionDropped, field, v)
		return ""
	}
	if s.b.check != nil && !s.b.check.hasPhone(v) {
		s.flag(domain.FlagContactNotFound, domain.ActionDropped, field, v)
		return ""
	}
	return v
}

var countryPattern = regexp.MustCompile(`^[A-Z]{2}$`)

func (s *scope) country(field, v string) string {
	v = strings.ToUpper(strings.TrimSpace(v))
	if v == "" {
		return ""
	}
	if !countryPattern.MatchString(v) {
		s.flag(domain.FlagInvalidValue, domain.ActionDropped, field, v)
		return ""
	}
	return v
}

// build makes the document; items get new ids.
func (b *builder) build(raw rawDraft) cvdoc.Document {
	doc := cvdoc.Document{SchemaVersion: cvdoc.SchemaVersion}
	b.basics(&doc, raw.Basics)
	for _, w := range raw.Work {
		s := b.scope()
		label := itemLabel(cleanLine(w.Position), cleanLine(w.Company))
		item := cvdoc.WorkItem{
			Company:  s.organisation("/company", w.Company, true, label),
			Position: s.required("/position", w.Position, cvdoc.MaxShortText, label),
			Location: s.line("/location", w.Location, cvdoc.MaxShortText),
			Summary:  s.para("/summary", w.Summary, cvdoc.MaxSummary),
			URL:      s.url("/url", w.URL),
		}
		item.StartDate, item.EndDate = s.period(w.StartDate, w.EndDate, true, label)
		if et := strings.ToLower(strings.TrimSpace(w.EmploymentType)); slices.Contains(cvdoc.EmploymentTypes, et) {
			item.EmploymentType = et
		} else if words := cleanLine(w.EmploymentType); words != "" && b.employment != nil {
			if mapped, ok := b.employment(words); ok {
				item.EmploymentType = mapped
			} else {
				s.flag(domain.FlagNotImported, domain.ActionDropped, "/employment_type", words)
			}
		}
		item.Highlights = s.bullets(w.Highlights)
		item.Keywords = []string{}
		if b.add(s, "work", len(doc.Work), 50, label) {
			item.ID = b.newID()
			doc.Work = append(doc.Work, item)
		}
	}
	for _, e := range raw.Education {
		s := b.scope()
		label := itemLabel(cleanLine(e.Area), cleanLine(e.Institution))
		item := cvdoc.EducationItem{
			Institution: s.organisation("/institution", e.Institution, true, label),
			Area:        s.line("/area", e.Area, cvdoc.MaxShortText),
			StudyType:   s.line("/study_type", e.StudyType, 100),
			Score:       s.line("/score", e.Score, 60),
		}
		item.StartDate, item.EndDate = s.period(e.StartDate, e.EndDate, false, label)
		item.Courses = s.words("/courses", e.Courses, 50, cvdoc.MaxShortText)
		item.Highlights = s.bullets(e.Highlights)
		if b.add(s, "education", len(doc.Education), 30, label) {
			item.ID = b.newID()
			doc.Education = append(doc.Education, item)
		}
	}
	for _, sk := range raw.Skills {
		s := b.scope()
		item := cvdoc.SkillItem{
			Name:     s.name("/name", sk.Name, 100, cleanLine(sk.Name)),
			Level:    s.line("/level", sk.Level, 60),
			Category: s.line("/category", sk.Category, 60),
			Keywords: s.words("/keywords", sk.Keywords, cvdoc.MaxKeywords, cvdoc.MaxKeyword),
		}
		if b.add(s, "skills", len(doc.Skills), 100, item.Name) {
			item.ID = b.newID()
			doc.Skills = append(doc.Skills, item)
		}
	}
	for _, p := range raw.Projects {
		s := b.scope()
		item := cvdoc.ProjectItem{
			Name:        s.name("/name", p.Name, cvdoc.MaxShortText, cleanLine(p.Name)),
			Description: s.para("/description", p.Description, cvdoc.MaxSummary),
			URL:         s.url("/url", p.URL),
		}
		item.StartDate, item.EndDate = s.period(p.StartDate, p.EndDate, false, item.Name)
		item.Highlights = s.bullets(p.Highlights)
		item.Keywords = s.words("/keywords", p.Keywords, cvdoc.MaxKeywords, cvdoc.MaxKeyword)
		if b.add(s, "projects", len(doc.Projects), 50, item.Name) {
			item.ID = b.newID()
			doc.Projects = append(doc.Projects, item)
		}
	}
	for _, c := range raw.Certifications {
		s := b.scope()
		item := cvdoc.CertificationItem{
			Name:   s.name("/name", c.Name, cvdoc.MaxShortText, cleanLine(c.Name)),
			Issuer: s.organisation("/issuer", c.Issuer, false, ""),
			Date:   s.date("/date", c.Date, false, ""),
			URL:    s.url("/url", c.URL),
		}
		if b.add(s, "certifications", len(doc.Certifications), 50, item.Name) {
			item.ID = b.newID()
			doc.Certifications = append(doc.Certifications, item)
		}
	}
	for _, l := range raw.Languages {
		s := b.scope()
		item := cvdoc.LanguageItem{Language: s.required("/language", l.Language, 60, cleanLine(l.Language))}
		item.Fluency = s.fluency(l.Fluency, item.Language)
		if b.add(s, "languages", len(doc.Languages), 30, item.Language) {
			item.ID = b.newID()
			doc.Languages = append(doc.Languages, item)
		}
	}
	for _, a := range raw.Awards {
		s := b.scope()
		item := cvdoc.AwardItem{
			Title:   s.name("/title", a.Title, cvdoc.MaxShortText, cleanLine(a.Title)),
			Awarder: s.organisation("/awarder", a.Awarder, false, ""),
			Date:    s.date("/date", a.Date, false, ""),
			Summary: s.para("/summary", a.Summary, 1000),
		}
		if b.add(s, "awards", len(doc.Awards), 50, item.Title) {
			item.ID = b.newID()
			doc.Awards = append(doc.Awards, item)
		}
	}
	for _, p := range raw.Publications {
		s := b.scope()
		item := cvdoc.PublicationItem{
			Name:        s.name("/name", p.Name, 200, cleanLine(p.Name)),
			Publisher:   s.organisation("/publisher", p.Publisher, false, ""),
			ReleaseDate: s.date("/release_date", p.ReleaseDate, false, ""),
			URL:         s.url("/url", p.URL),
			Summary:     s.para("/summary", p.Summary, 1000),
		}
		if b.add(s, "publications", len(doc.Publications), 50, item.Name) {
			item.ID = b.newID()
			doc.Publications = append(doc.Publications, item)
		}
	}
	for _, v := range raw.Volunteer {
		s := b.scope()
		label := itemLabel(cleanLine(v.Position), cleanLine(v.Organization))
		item := cvdoc.VolunteerItem{
			Organization: s.organisation("/organization", v.Organization, true, label),
			Position:     s.line("/position", v.Position, cvdoc.MaxShortText),
			Summary:      s.para("/summary", v.Summary, cvdoc.MaxSummary),
		}
		item.StartDate, item.EndDate = s.period(v.StartDate, v.EndDate, false, label)
		item.Highlights = s.bullets(v.Highlights)
		if b.add(s, "volunteer", len(doc.Volunteer), 30, label) {
			item.ID = b.newID()
			doc.Volunteer = append(doc.Volunteer, item)
		}
	}
	for _, in := range raw.Interests {
		s := b.scope()
		item := cvdoc.InterestItem{
			Name:     s.name("/name", in.Name, 100, cleanLine(in.Name)),
			Keywords: s.words("/keywords", in.Keywords, 20, cvdoc.MaxKeyword),
		}
		if b.add(s, "interests", len(doc.Interests), 30, item.Name) {
			item.ID = b.newID()
			doc.Interests = append(doc.Interests, item)
		}
	}
	doc.Layout.Language = cvdoc.DefaultLanguage
	if tag := strings.TrimSpace(raw.Language); tag != "" && cvdoc.ValidLanguage(tag) {
		doc.Layout.Language = tag
	}
	doc.Normalise()
	return doc
}

// add keeps an item when it was not dropped and its section has room.
func (b *builder) add(s *scope, section string, count, maxItems int, label string) bool {
	if s.dropped == nil && count >= maxItems {
		b.drop(domain.FlagLimitExceeded, "/"+section, label)
		return false
	}
	return s.keep(section, count)
}

func (b *builder) basics(doc *cvdoc.Document, raw rawBasics) {
	s := b.scope()
	bs := &doc.Basics
	bs.Name = s.line("/name", raw.Name, cvdoc.MaxName)
	if bs.Name == "" {
		s.flag(domain.FlagNameNotFound, domain.ActionKept, "/name", cleanLine(raw.Name))
	} else if b.check != nil && !b.check.has(bs.Name) {
		s.flag(domain.FlagNameNotFound, domain.ActionKept, "/name", bs.Name)
	}
	bs.Headline = s.line("/headline", raw.Headline, cvdoc.MaxHeadline)
	bs.Email = s.email("/email", raw.Email)
	bs.Phone = s.phone("/phone", raw.Phone)
	bs.Website = s.url("/website", raw.Website)
	bs.Summary = s.para("/summary", raw.Summary, cvdoc.MaxSummary)
	bs.Location = cvdoc.Location{
		Address:     s.line("/location/address", raw.Location.Address, 200),
		PostalCode:  s.line("/location/postal_code", raw.Location.PostalCode, 20),
		City:        s.line("/location/city", raw.Location.City, 100),
		Region:      s.line("/location/region", raw.Location.Region, 100),
		CountryCode: s.country("/location/country_code", raw.Location.CountryCode),
	}
	bs.Profiles = []cvdoc.Profile{}
	for _, p := range raw.Profiles {
		field := fmt.Sprintf("/profiles/%d", len(bs.Profiles))
		url := s.url(field+"/url", p.URL)
		if url == "" {
			if strings.TrimSpace(p.URL) == "" {
				s.flag(domain.FlagInvalidValue, domain.ActionDropped, "/profiles", cleanLine(p.Network+" "+p.Username))
			}
			continue
		}
		network := s.line(field+"/network", p.Network, 40)
		if network == "" {
			s.flag(domain.FlagInvalidValue, domain.ActionDropped, "/profiles", url)
			continue
		}
		if len(bs.Profiles) >= 10 {
			s.flag(domain.FlagLimitExceeded, domain.ActionDropped, "/profiles", url)
			continue
		}
		bs.Profiles = append(bs.Profiles, cvdoc.Profile{Network: network, Username: s.line(field+"/username", p.Username, 100), URL: url})
	}
	s.keepBasics()
}

// fluency reads a language level. The AI gives a CEFR level or "native"; a JSON Resume free text,
// mapped where it is clear (flagged), else the language is left out.
func (s *scope) fluency(v, language string) cvdoc.Fluency {
	v = strings.TrimSpace(v)
	if f := cvdoc.Fluency(v); f.Valid() {
		return f
	}
	if f := cvdoc.Fluency(strings.ToUpper(v)); f.Valid() {
		return f
	}
	if strings.EqualFold(v, "native") {
		return cvdoc.FluencyNative
	}
	if s.b.levels != nil {
		if f, ok := s.b.levels(v); ok {
			s.flag(domain.FlagLevelMapped, domain.ActionKept, "/fluency", v+" → "+string(f))
			return f
		}
	}
	s.drop(domain.FlagInvalidValue, strings.TrimSpace(language+" ("+v+")"))
	return ""
}
