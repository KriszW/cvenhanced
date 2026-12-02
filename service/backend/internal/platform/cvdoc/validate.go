package cvdoc

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
	"golang.org/x/text/language"
)

// Limits of a document; the contract (schema CvDocument) states the same numbers.
const (
	MaxName        = 100
	MaxHeadline    = 150
	MaxEmail       = 254
	MaxPhone       = 40
	MaxURL         = 300
	MaxSummary     = 2000
	MaxShortText   = 150
	MaxHighlight   = 500
	MaxKeyword     = 60
	MaxHighlights  = 30
	MaxKeywords    = 50
	MaxLabel       = 60
	MaxFieldErrors = 20
)

var (
	datePattern    = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])(-(0[1-9]|[12][0-9]|3[01]))?$`)
	countryPattern = regexp.MustCompile(`^[A-Z]{2}$`)
	tagPattern     = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)
)

// Validate checks the rules of a document (after Normalise) and returns what is wrong, as the
// field errors of VALIDATION_FAILED: location "body", field a JSON pointer below prefix (e.g.
// "/document"). At most MaxFieldErrors are returned. It never repeats a value.
func Validate(d *Document, prefix string) []apierrors.FieldError {
	v := &validator{prefix: prefix, ids: map[uuid.UUID]string{}}
	if d.SchemaVersion != SchemaVersion {
		v.add("/schema_version", fmt.Sprintf("must be %d", SchemaVersion))
	}
	v.basics(&d.Basics)
	v.maxItems("/work", len(d.Work), 50)
	for i, w := range d.Work {
		p := fmt.Sprintf("/work/%d", i)
		v.id(p, w.ID)
		v.required(p+"/company", w.Company, MaxShortText)
		v.required(p+"/position", w.Position, MaxShortText)
		v.text(p+"/location", w.Location, MaxShortText)
		if w.EmploymentType != "" && !slices.Contains(EmploymentTypes, w.EmploymentType) {
			v.add(p+"/employment_type", "is not a known employment type")
		}
		v.period(p, w.StartDate, w.EndDate, true)
		v.text(p+"/summary", w.Summary, MaxSummary)
		v.list(p+"/highlights", w.Highlights, MaxHighlights, MaxHighlight)
		v.list(p+"/keywords", w.Keywords, MaxKeywords, MaxKeyword)
		v.url(p+"/url", w.URL)
	}
	v.maxItems("/education", len(d.Education), 30)
	for i, e := range d.Education {
		p := fmt.Sprintf("/education/%d", i)
		v.id(p, e.ID)
		v.required(p+"/institution", e.Institution, MaxShortText)
		v.text(p+"/area", e.Area, MaxShortText)
		v.text(p+"/study_type", e.StudyType, 100)
		v.period(p, e.StartDate, e.EndDate, false)
		v.text(p+"/score", e.Score, 60)
		v.list(p+"/courses", e.Courses, 50, MaxShortText)
		v.list(p+"/highlights", e.Highlights, MaxHighlights, MaxHighlight)
	}
	v.maxItems("/skills", len(d.Skills), 100)
	for i, s := range d.Skills {
		p := fmt.Sprintf("/skills/%d", i)
		v.id(p, s.ID)
		v.required(p+"/name", s.Name, 100)
		v.text(p+"/level", s.Level, 60)
		v.text(p+"/category", s.Category, 60)
		v.list(p+"/keywords", s.Keywords, MaxKeywords, MaxKeyword)
	}
	v.maxItems("/projects", len(d.Projects), 50)
	for i, pr := range d.Projects {
		p := fmt.Sprintf("/projects/%d", i)
		v.id(p, pr.ID)
		v.required(p+"/name", pr.Name, MaxShortText)
		v.text(p+"/description", pr.Description, MaxSummary)
		v.list(p+"/highlights", pr.Highlights, MaxHighlights, MaxHighlight)
		v.list(p+"/keywords", pr.Keywords, MaxKeywords, MaxKeyword)
		v.url(p+"/url", pr.URL)
		v.period(p, pr.StartDate, pr.EndDate, false)
	}
	v.maxItems("/certifications", len(d.Certifications), 50)
	for i, c := range d.Certifications {
		p := fmt.Sprintf("/certifications/%d", i)
		v.id(p, c.ID)
		v.required(p+"/name", c.Name, MaxShortText)
		v.text(p+"/issuer", c.Issuer, MaxShortText)
		v.date(p+"/date", c.Date)
		v.url(p+"/url", c.URL)
	}
	v.maxItems("/languages", len(d.Languages), 30)
	for i, l := range d.Languages {
		p := fmt.Sprintf("/languages/%d", i)
		v.id(p, l.ID)
		v.required(p+"/language", l.Language, 60)
		if !l.Fluency.Valid() {
			v.add(p+"/fluency", "is not a CEFR level (A1-C2) or native")
		}
	}
	v.maxItems("/awards", len(d.Awards), 50)
	for i, a := range d.Awards {
		p := fmt.Sprintf("/awards/%d", i)
		v.id(p, a.ID)
		v.required(p+"/title", a.Title, MaxShortText)
		v.text(p+"/awarder", a.Awarder, MaxShortText)
		v.date(p+"/date", a.Date)
		v.text(p+"/summary", a.Summary, 1000)
	}
	v.maxItems("/publications", len(d.Publications), 50)
	for i, pub := range d.Publications {
		p := fmt.Sprintf("/publications/%d", i)
		v.id(p, pub.ID)
		v.required(p+"/name", pub.Name, 200)
		v.text(p+"/publisher", pub.Publisher, MaxShortText)
		v.date(p+"/release_date", pub.ReleaseDate)
		v.url(p+"/url", pub.URL)
		v.text(p+"/summary", pub.Summary, 1000)
	}
	v.maxItems("/volunteer", len(d.Volunteer), 30)
	for i, vo := range d.Volunteer {
		p := fmt.Sprintf("/volunteer/%d", i)
		v.id(p, vo.ID)
		v.required(p+"/organization", vo.Organization, MaxShortText)
		v.text(p+"/position", vo.Position, MaxShortText)
		v.period(p, vo.StartDate, vo.EndDate, false)
		v.text(p+"/summary", vo.Summary, MaxSummary)
		v.list(p+"/highlights", vo.Highlights, MaxHighlights, MaxHighlight)
	}
	v.maxItems("/interests", len(d.Interests), 30)
	for i, in := range d.Interests {
		p := fmt.Sprintf("/interests/%d", i)
		v.id(p, in.ID)
		v.required(p+"/name", in.Name, 100)
		v.list(p+"/keywords", in.Keywords, 20, MaxKeyword)
	}
	v.maxItems("/custom_sections", len(d.CustomSections), 10)
	for i, s := range d.CustomSections {
		p := fmt.Sprintf("/custom_sections/%d", i)
		v.id(p, s.ID)
		v.required(p+"/title", s.Title, 80)
		v.maxItems(p+"/items", len(s.Items), 30)
		for j, it := range s.Items {
			ip := fmt.Sprintf("%s/items/%d", p, j)
			v.id(ip, it.ID)
			v.required(ip+"/title", it.Title, MaxShortText)
			v.text(ip+"/subtitle", it.Subtitle, MaxShortText)
			v.text(ip+"/date", it.Date, 60)
			v.text(ip+"/description", it.Description, MaxSummary)
			v.list(ip+"/highlights", it.Highlights, MaxHighlights, MaxHighlight)
		}
	}
	v.layout(&d.Layout)
	v.labels(d.Labels)
	return v.errs
}

type validator struct {
	prefix string
	errs   []apierrors.FieldError
	ids    map[uuid.UUID]string
}

func (v *validator) add(field, reason string) {
	if len(v.errs) < MaxFieldErrors {
		v.errs = append(v.errs, apierrors.FieldError{Location: "body", Field: v.prefix + field, Reason: reason})
	}
}

func (v *validator) basics(b *Basics) {
	v.required("/basics/name", b.Name, MaxName)
	v.text("/basics/headline", b.Headline, MaxHeadline)
	v.text("/basics/email", b.Email, MaxEmail)
	if b.Email != "" && !plausibleEmail(b.Email) {
		v.add("/basics/email", "is not an e-mail address")
	}
	v.text("/basics/phone", b.Phone, MaxPhone)
	l := b.Location
	v.text("/basics/location/address", l.Address, 200)
	v.text("/basics/location/postal_code", l.PostalCode, 20)
	v.text("/basics/location/city", l.City, 100)
	v.text("/basics/location/region", l.Region, 100)
	if l.CountryCode != "" && !countryPattern.MatchString(l.CountryCode) {
		v.add("/basics/location/country_code", "is not an ISO 3166-1 alpha-2 code")
	}
	v.url("/basics/website", b.Website)
	v.maxItems("/basics/profiles", len(b.Profiles), 10)
	for i, p := range b.Profiles {
		f := fmt.Sprintf("/basics/profiles/%d", i)
		v.required(f+"/network", p.Network, 40)
		v.text(f+"/username", p.Username, 100)
		if p.URL == "" {
			v.add(f+"/url", "must not be blank")
		}
		v.url(f+"/url", p.URL)
	}
	v.text("/basics/summary", b.Summary, MaxSummary)
	if b.PhotoID != nil && *b.PhotoID == uuid.Nil {
		v.add("/basics/photo_id", "must not be the nil id")
	}
}

func (v *validator) layout(l *Layout) {
	if !l.TemplateID.Valid() {
		v.add("/layout/template_id", "is not a known template")
	}
	if !l.Accent.Valid() {
		v.add("/layout/accent", "is not a known accent")
	}
	if !l.PageSize.Valid() {
		v.add("/layout/page_size", "must be A4 or Letter")
	}
	if !l.FontScale.Valid() {
		v.add("/layout/font_scale", "must be small, normal or large")
	}
	if !ValidLanguage(l.Language) {
		v.add("/layout/language", "is not a BCP 47 language tag")
	}
	v.maxItems("/layout/section_order", len(l.SectionOrder), 30)
	v.maxItems("/layout/hidden_sections", len(l.HiddenSections), 30)
}

func (v *validator) labels(l *Labels) {
	if l == nil {
		return
	}
	for _, f := range []struct{ name, value string }{
		{"summary", l.Summary}, {"work", l.Work}, {"education", l.Education}, {"skills", l.Skills},
		{"projects", l.Projects}, {"certifications", l.Certifications}, {"languages", l.Languages},
		{"awards", l.Awards}, {"publications", l.Publications}, {"volunteer", l.Volunteer},
		{"interests", l.Interests}, {"contact", l.Contact}, {"present", l.Present},
	} {
		v.text("/labels/"+f.name, f.value, MaxLabel)
	}
}

// id checks an item's id: set, and used by no other item of the document.
func (v *validator) id(path string, id uuid.UUID) {
	if id == uuid.Nil {
		v.add(path+"/id", "must not be the nil id")
		return
	}
	if first, dup := v.ids[id]; dup {
		v.add(path+"/id", "is the id of "+v.prefix+first+" too")
		return
	}
	v.ids[id] = path
}

func (v *validator) required(path, s string, maxLen int) {
	if s == "" {
		v.add(path, "must not be blank")
		return
	}
	v.text(path, s, maxLen)
}

func (v *validator) text(path, s string, maxLen int) {
	if utf8.RuneCountInString(s) > maxLen {
		v.add(path, fmt.Sprintf("is longer than %d characters", maxLen))
	}
}

func (v *validator) list(path string, items []string, maxItems, maxLen int) {
	v.maxItems(path, len(items), maxItems)
	for i, s := range items {
		v.required(fmt.Sprintf("%s/%d", path, i), s, maxLen)
	}
}

func (v *validator) maxItems(path string, n, maxItems int) {
	if n > maxItems {
		v.add(path, fmt.Sprintf("has more than %d items", maxItems))
	}
}

func (v *validator) url(path, s string) {
	if s == "" {
		return
	}
	v.text(path, s, MaxURL)
	if !ValidURL(s) {
		v.add(path, "is not an http(s) address")
	}
}

func (v *validator) date(path, s string) {
	if s != "" && !ValidDate(s) {
		v.add(path, "is not a date (YYYY-MM or YYYY-MM-DD)")
	}
}

// period checks a start and an end date: valid, and the end not before the start.
func (v *validator) period(path, start, end string, startRequired bool) {
	if startRequired && start == "" {
		v.add(path+"/start_date", "must not be blank")
	}
	v.date(path+"/start_date", start)
	v.date(path+"/end_date", end)
	if ValidDate(start) && ValidDate(end) && endsBefore(end, start) {
		v.add(path+"/end_date", "is before the start date")
	}
}

// ValidDate reports whether s is a real month (YYYY-MM) or day (YYYY-MM-DD).
func ValidDate(s string) bool {
	if !datePattern.MatchString(s) {
		return false
	}
	if len(s) == len("2006-01") {
		return true
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

// endsBefore compares two valid dates at the precision both have: a month ends no earlier than
// any day in it.
func endsBefore(end, start string) bool {
	if len(end) != len(start) {
		return end[:7] < start[:7]
	}
	return end < start
}

// ValidURL reports whether s is an absolute http(s) address without spaces.
func ValidURL(s string) bool {
	if strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// ValidLanguage reports whether s is a well-formed BCP 47 language tag.
func ValidLanguage(s string) bool {
	if len(s) > 35 || !tagPattern.MatchString(s) {
		return false
	}
	_, err := language.Parse(s)
	return err == nil
}

func plausibleEmail(s string) bool {
	at := strings.LastIndexByte(s, '@')
	return at > 0 && at < len(s)-1 && !strings.ContainsAny(s, " \t\r\n") && strings.Count(s, "@") == 1
}
