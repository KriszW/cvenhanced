package cvdoc

import (
	"slices"
	"strings"
)

// Defaults of a layout's fields.
const (
	DefaultTemplate  = TemplateATSClassic
	DefaultAccent    = AccentTeal
	DefaultPageSize  = PageA4
	DefaultFontScale = FontNormal
	DefaultLanguage  = "en"
)

// Normalise tidies a document in place, without changing what it says: surrounding spaces go,
// missing lists become empty, missing layout values take their defaults, and the section order
// and hidden list lose duplicates and entries for sections that do not exist. Validate after it.
func (d *Document) Normalise() {
	if d.SchemaVersion == 0 {
		d.SchemaVersion = SchemaVersion
	}
	b := &d.Basics
	trim(&b.Name, &b.Headline, &b.Email, &b.Phone, &b.Website, &b.Summary)
	trim(&b.Location.Address, &b.Location.PostalCode, &b.Location.City, &b.Location.Region, &b.Location.CountryCode)
	b.Location.CountryCode = strings.ToUpper(b.Location.CountryCode)
	b.Profiles = nonNil(b.Profiles)
	for i := range b.Profiles {
		p := &b.Profiles[i]
		trim(&p.Network, &p.Username, &p.URL)
	}

	d.Work = nonNil(d.Work)
	for i := range d.Work {
		w := &d.Work[i]
		trim(&w.Company, &w.Position, &w.Location, &w.EmploymentType, &w.StartDate, &w.EndDate, &w.Summary, &w.URL)
		w.Highlights, w.Keywords = trimAll(w.Highlights), trimAll(w.Keywords)
	}
	d.Education = nonNil(d.Education)
	for i := range d.Education {
		e := &d.Education[i]
		trim(&e.Institution, &e.Area, &e.StudyType, &e.StartDate, &e.EndDate, &e.Score)
		e.Courses, e.Highlights = trimAll(e.Courses), trimAll(e.Highlights)
	}
	d.Skills = nonNil(d.Skills)
	for i := range d.Skills {
		s := &d.Skills[i]
		trim(&s.Name, &s.Level, &s.Category)
		s.Keywords = trimAll(s.Keywords)
	}
	d.Projects = nonNil(d.Projects)
	for i := range d.Projects {
		p := &d.Projects[i]
		trim(&p.Name, &p.Description, &p.URL, &p.StartDate, &p.EndDate)
		p.Highlights, p.Keywords = trimAll(p.Highlights), trimAll(p.Keywords)
	}
	d.Certifications = nonNil(d.Certifications)
	for i := range d.Certifications {
		c := &d.Certifications[i]
		trim(&c.Name, &c.Issuer, &c.Date, &c.URL)
	}
	d.Languages = nonNil(d.Languages)
	for i := range d.Languages {
		trim(&d.Languages[i].Language)
	}
	d.Awards = nonNil(d.Awards)
	for i := range d.Awards {
		a := &d.Awards[i]
		trim(&a.Title, &a.Awarder, &a.Date, &a.Summary)
	}
	d.Publications = nonNil(d.Publications)
	for i := range d.Publications {
		p := &d.Publications[i]
		trim(&p.Name, &p.Publisher, &p.ReleaseDate, &p.URL, &p.Summary)
	}
	d.Volunteer = nonNil(d.Volunteer)
	for i := range d.Volunteer {
		v := &d.Volunteer[i]
		trim(&v.Organization, &v.Position, &v.StartDate, &v.EndDate, &v.Summary)
		v.Highlights = trimAll(v.Highlights)
	}
	d.Interests = nonNil(d.Interests)
	for i := range d.Interests {
		in := &d.Interests[i]
		trim(&in.Name)
		in.Keywords = trimAll(in.Keywords)
	}
	d.CustomSections = nonNil(d.CustomSections)
	for i := range d.CustomSections {
		s := &d.CustomSections[i]
		trim(&s.Title)
		s.Items = nonNil(s.Items)
		for j := range s.Items {
			it := &s.Items[j]
			trim(&it.Title, &it.Subtitle, &it.Date, &it.Description)
			it.Highlights = trimAll(it.Highlights)
		}
	}
	d.normaliseLayout()
	d.normaliseLabels()
}

func (d *Document) normaliseLayout() {
	l := &d.Layout
	if l.TemplateID == "" {
		l.TemplateID = DefaultTemplate
	}
	if l.Accent == "" {
		l.Accent = DefaultAccent
	}
	if l.PageSize == "" {
		l.PageSize = DefaultPageSize
	}
	if l.FontScale == "" {
		l.FontScale = DefaultFontScale
	}
	trim(&l.Language)
	if l.Language == "" {
		l.Language = DefaultLanguage
	}
	exists := d.sectionExists
	l.SectionOrder = uniqueExisting(l.SectionOrder, exists)
	l.HiddenSections = uniqueExisting(l.HiddenSections, exists)
}

func (d *Document) normaliseLabels() {
	if d.Labels == nil {
		return
	}
	l := d.Labels
	trim(&l.Summary, &l.Work, &l.Education, &l.Skills, &l.Projects, &l.Certifications, &l.Languages,
		&l.Awards, &l.Publications, &l.Volunteer, &l.Interests, &l.Contact, &l.Present)
	if *l == (Labels{}) {
		d.Labels = nil
	}
}

// sectionExists reports whether key names a standard section or one of the custom sections.
func (d *Document) sectionExists(key SectionKey) bool {
	if key.Standard() {
		return true
	}
	id, ok := key.CustomID()
	if !ok {
		return false
	}
	return slices.ContainsFunc(d.CustomSections, func(s CustomSection) bool { return s.ID == id })
}

// SectionOrder is the order the sections render in: the layout's order, then every section it
// leaves out, standard ones in the default order and custom ones as they are listed.
func (d *Document) SectionOrder() []SectionKey {
	order := make([]SectionKey, 0, len(StandardSections)+len(d.CustomSections))
	for _, k := range d.Layout.SectionOrder {
		k = k.canonical()
		if d.sectionExists(k) && !slices.Contains(order, k) {
			order = append(order, k)
		}
	}
	for _, k := range StandardSections {
		if !slices.Contains(order, k) {
			order = append(order, k)
		}
	}
	for _, s := range d.CustomSections {
		if k := CustomSectionKey(s.ID); !slices.Contains(order, k) {
			order = append(order, k)
		}
	}
	return order
}

// Hidden reports whether the layout hides a section.
func (d *Document) Hidden(key SectionKey) bool {
	return slices.ContainsFunc(d.Layout.HiddenSections, func(h SectionKey) bool { return h.canonical() == key })
}

func trim(fields ...*string) {
	for _, f := range fields {
		*f = strings.TrimSpace(*f)
	}
}

func trimAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.TrimSpace(s)
	}
	return out
}

func nonNil[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

func uniqueExisting(in []SectionKey, exists func(SectionKey) bool) []SectionKey {
	out := make([]SectionKey, 0, len(in))
	for _, k := range in {
		k = k.canonical()
		if exists(k) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// canonical is the key without surrounding spaces, a custom key with its id in lower case.
func (k SectionKey) canonical() SectionKey {
	k = SectionKey(strings.TrimSpace(string(k)))
	if id, ok := k.CustomID(); ok {
		return CustomSectionKey(id)
	}
	return k
}
