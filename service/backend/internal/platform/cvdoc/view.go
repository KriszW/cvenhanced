package cvdoc

import (
	"encoding/base64"
	"html/template"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// RenderOptions change how one rendering looks without changing the document.
type RenderOptions struct {
	// Template and Accent override the layout's; empty keeps the layout's.
	Template TemplateID
	Accent   Accent
	// Photo is shown when the layout's photo_visible is on and the document names a photo.
	Photo *Photo
}

// view is what every renderer writes, in order: the HTML templates and the DOCX writer read the
// same view, so both carry the same content in the same order.
type view struct {
	Lang      string
	Title     string
	Template  TemplateID
	Palette   Palette
	PageSize  PageSize
	FontScale FontScale

	Name     string
	Headline string
	Contact  []contactItem
	// PhotoURI is a data: URI the renderer builds from the stored image (never document text).
	PhotoURI template.URL
	PhotoAlt string
	Photo    *Photo

	// Sections are the visible sections in order. In the two-column template, Sidebar holds the
	// contact heading's sections (skills, languages, interests) and Main the rest.
	Sections []section
	Sidebar  []section
	Main     []section

	ContactHeading string
}

type contactKind string

const (
	contactEmail    contactKind = "email"
	contactPhone    contactKind = "phone"
	contactLocation contactKind = "location"
	contactLink     contactKind = "link"
)

type contactItem struct {
	Kind  contactKind
	Label string // the network name for a profile
	Text  string
	Href  string // http(s) or mailto; empty for plain text
}

// sectionKind says how a section's entries are laid out.
type sectionKind string

const (
	kindText      sectionKind = "text"      // one paragraph (summary)
	kindEntries   sectionKind = "entries"   // titled entries with dates, text and bullets
	kindSkills    sectionKind = "skills"    // name, level, keywords
	kindLanguages sectionKind = "languages" // language and level
	kindTags      sectionKind = "tags"      // short items (interests)
)

type section struct {
	Key     SectionKey
	ID      string // the HTML id: the key with ":" replaced
	Heading string
	Kind    sectionKind
	Text    string
	Entries []entry
}

type entry struct {
	Title    string
	Subtitle string
	Meta     []string // location, employment type, score: joined with " · "
	Dates    string
	Text     string
	Bullets  []string
	Keywords []string
	Courses  string // "Courses: a, b" (education)
	Link     string // http(s)
	LinkText string
}

// MetaLine joins the entry's meta parts.
func (e entry) MetaLine() string { return strings.Join(e.Meta, " · ") }

// photoTypes are the image types a photo may be shown as.
var photoTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

// sidebarSections are the sections the two-column template puts in its sidebar.
var sidebarSections = []SectionKey{SectionSkills, SectionLanguages, SectionInterests}

func buildView(d Document, o RenderOptions) view {
	d.Normalise()
	tpl := d.Layout.TemplateID
	if o.Template.Valid() {
		tpl = o.Template
	}
	accent := d.Layout.Accent
	if o.Accent.Valid() {
		accent = o.Accent
	}
	words := WordsFor(d.Layout.Language, d.Labels)
	dates := DatesFor(d.Layout.Language)
	present := words.Present()
	b := d.Basics

	v := view{
		Lang:           langAttr(d.Layout.Language),
		Title:          words.Get("document_title", "name", b.Name),
		Template:       tpl,
		Palette:        PaletteFor(accent),
		PageSize:       d.Layout.PageSize,
		FontScale:      d.Layout.FontScale,
		Name:           b.Name,
		Headline:       b.Headline,
		Contact:        contactItems(b, d.Layout.Language),
		ContactHeading: words.Heading("contact"),
	}
	if d.Layout.PhotoVisible && b.PhotoID != nil && o.Photo != nil && len(o.Photo.Data) > 0 && photoTypes[o.Photo.ContentType] {
		v.Photo = o.Photo
		v.PhotoURI = template.URL("data:" + o.Photo.ContentType + ";base64," + base64.StdEncoding.EncodeToString(o.Photo.Data)) //nolint:gosec // a data: URI of the stored image with a fixed content type
		v.PhotoAlt = words.Get("photo", "name", b.Name)
	}

	for _, key := range d.SectionOrder() {
		if d.Hidden(key) {
			continue
		}
		s, ok := buildSection(&d, key, words, dates, present)
		if !ok {
			continue
		}
		v.Sections = append(v.Sections, s)
		if containsKey(sidebarSections, key) {
			v.Sidebar = append(v.Sidebar, s)
		} else {
			v.Main = append(v.Main, s)
		}
	}
	return v
}

func containsKey(keys []SectionKey, k SectionKey) bool {
	for _, x := range keys {
		if x == k {
			return true
		}
	}
	return false
}

// buildSection returns a section's view; false when it has nothing to show.
func buildSection(d *Document, key SectionKey, words Words, dates DateFormatter, present string) (section, bool) {
	s := section{Key: key, ID: "cv-" + strings.ReplaceAll(string(key), ":", "-"), Kind: kindEntries}
	if key.Standard() {
		s.Heading = words.Heading(string(key))
	}
	switch key {
	case SectionSummary:
		s.Kind, s.Text = kindText, d.Basics.Summary
		return s, s.Text != ""
	case SectionWork:
		for _, w := range d.Work {
			e := entry{Title: w.Position, Subtitle: w.Company, Dates: dates.Range(w.StartDate, w.EndDate, present),
				Text: w.Summary, Bullets: w.Highlights, Keywords: w.Keywords, Link: w.URL}
			e.Meta = nonEmpty(w.Location, words.Get("employment_type."+w.EmploymentType))
			if w.EmploymentType == "" {
				e.Meta = nonEmpty(w.Location)
			}
			s.Entries = append(s.Entries, e)
		}
	case SectionEducation:
		for _, ed := range d.Education {
			title := strings.Join(nonEmpty(ed.StudyType, ed.Area), ", ")
			e := entry{Title: title, Subtitle: ed.Institution, Meta: nonEmpty(ed.Score),
				Dates: dates.Range(ed.StartDate, ed.EndDate, present), Bullets: ed.Highlights}
			if title == "" {
				e.Title, e.Subtitle = ed.Institution, ""
			}
			if len(ed.Courses) > 0 {
				e.Courses = words.Get("courses") + ": " + strings.Join(ed.Courses, ", ")
			}
			s.Entries = append(s.Entries, e)
		}
	case SectionSkills:
		s.Kind = kindSkills
		for _, sk := range d.Skills {
			s.Entries = append(s.Entries, entry{Title: sk.Name, Meta: nonEmpty(sk.Level), Keywords: sk.Keywords})
		}
	case SectionProjects:
		for _, p := range d.Projects {
			s.Entries = append(s.Entries, entry{Title: p.Name, Dates: dates.Range(p.StartDate, p.EndDate, present),
				Text: p.Description, Bullets: p.Highlights, Keywords: p.Keywords, Link: p.URL})
		}
	case SectionCertifications:
		for _, c := range d.Certifications {
			s.Entries = append(s.Entries, entry{Title: c.Name, Subtitle: c.Issuer, Dates: dates.Format(c.Date), Link: c.URL})
		}
	case SectionLanguages:
		s.Kind = kindLanguages
		for _, l := range d.Languages {
			s.Entries = append(s.Entries, entry{Title: l.Language, Meta: nonEmpty(words.Get("fluency." + string(l.Fluency)))})
		}
	case SectionAwards:
		for _, a := range d.Awards {
			s.Entries = append(s.Entries, entry{Title: a.Title, Subtitle: a.Awarder, Dates: dates.Format(a.Date), Text: a.Summary})
		}
	case SectionPublications:
		for _, p := range d.Publications {
			s.Entries = append(s.Entries, entry{Title: p.Name, Subtitle: p.Publisher, Dates: dates.Format(p.ReleaseDate),
				Text: p.Summary, Link: p.URL})
		}
	case SectionVolunteer:
		for _, vo := range d.Volunteer {
			e := entry{Title: vo.Position, Subtitle: vo.Organization, Dates: dates.Range(vo.StartDate, vo.EndDate, present),
				Text: vo.Summary, Bullets: vo.Highlights}
			if e.Title == "" {
				e.Title, e.Subtitle = vo.Organization, ""
			}
			s.Entries = append(s.Entries, e)
		}
	case SectionInterests:
		s.Kind = kindTags
		for _, in := range d.Interests {
			s.Entries = append(s.Entries, entry{Title: in.Name, Keywords: in.Keywords})
		}
	default:
		id, ok := key.CustomID()
		if !ok {
			return s, false
		}
		for _, cs := range d.CustomSections {
			if cs.ID != id {
				continue
			}
			s.Heading = cs.Title
			for _, it := range cs.Items {
				s.Entries = append(s.Entries, entry{Title: it.Title, Subtitle: it.Subtitle, Dates: it.Date,
					Text: it.Description, Bullets: it.Highlights})
			}
		}
	}
	for i := range s.Entries {
		if l := s.Entries[i].Link; l != "" {
			s.Entries[i].LinkText = displayURL(l)
		}
	}
	return s, len(s.Entries) > 0
}

func contactItems(b Basics, lang string) []contactItem {
	var out []contactItem
	if b.Email != "" {
		out = append(out, contactItem{Kind: contactEmail, Text: b.Email, Href: "mailto:" + b.Email})
	}
	if b.Phone != "" {
		out = append(out, contactItem{Kind: contactPhone, Text: b.Phone})
	}
	if loc := locationText(b.Location, lang); loc != "" {
		out = append(out, contactItem{Kind: contactLocation, Text: loc})
	}
	if b.Website != "" {
		out = append(out, contactItem{Kind: contactLink, Text: displayURL(b.Website), Href: b.Website})
	}
	for _, p := range b.Profiles {
		text := displayURL(p.URL)
		out = append(out, contactItem{Kind: contactLink, Label: p.Network, Text: text, Href: p.URL})
	}
	return out
}

// locationText joins the address parts; the country is named in the CV's language.
func locationText(l Location, lang string) string {
	city := strings.TrimSpace(strings.Join(nonEmpty(l.PostalCode, l.City), " "))
	return strings.Join(nonEmpty(l.Address, city, l.Region, countryName(l.CountryCode, lang)), ", ")
}

// countryName is the country's name in the CV's language (CLDR, golang.org/x/text), or the code.
func countryName(code, lang string) string {
	if code == "" {
		return ""
	}
	region, err := language.ParseRegion(code)
	if err != nil {
		return code
	}
	tag, err := language.Parse(lang)
	if err != nil {
		tag = language.English
	}
	if name := display.Regions(tag).Name(region); name != "" {
		return name
	}
	return code
}

// displayURL is an address without its scheme and trailing slash, as printed on a CV.
func displayURL(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	return strings.TrimSuffix(u, "/")
}

func nonEmpty(parts ...string) []string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// langAttr is the document's language tag as HTML's lang attribute wants it (canonical form).
func langAttr(tag string) string {
	t, err := language.Parse(tag)
	if err != nil {
		return FallbackLanguage
	}
	return t.String()
}
