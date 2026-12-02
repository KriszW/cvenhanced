package domain

import (
	"slices"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// The honesty check (D-09). The AI may only select, reorder, hide, rephrase and translate the
// main CV's items, naming them by their ids. Before a tailored CV is stored, VerifyAI compares the
// AI's version with the main CV, field by field, and reverts every change it can prove adds a
// fact, deterministically:
//
//	(a) every item id must be one of the main CV's, in the same section, once: other items are
//	    dropped (no new jobs, degrees, certificates, …);
//	(b) companies, institutions, dates, names, certificates, URLs, e-mail, phone and the other
//	    fixed fields stay byte-identical; position titles, fields of study and the headline may
//	    change only as a translation, when the tailored CV's language is not the main CV's (the
//	    change log flags them "translated");
//	(c) every number of a rephrased text must be one of its item's numbers;
//	(d) every keyword must appear in the main CV, and a rephrased text may not name a skill the
//	    listing asks for and the CV lacks (a gap);
//	(e) the summary may use only facts of the whole CV: (c) and (d) against the whole CV.
//
// A violating change is reverted to the main CV's text (a bullet point to the main CV's closest
// one), never the whole tailoring failed, and listed as a Finding. AuditUserEdit runs the same
// checks on the owner's own edits and only reports what the main CV does not have: the owner may
// add facts, only AI output is policed.

// CheckInput is what the honesty check compares.
type CheckInput struct {
	// Main is the main CV the tailoring starts from; Draft the proposed tailored CV. Both are
	// normalised.
	Main  cvdoc.Document
	Draft cvdoc.Document
	// Language is the tailored CV's language (BCP 47); the main CV's is Main.Layout.Language.
	Language string
	// GapTerms are skills the listing asks for and the main CV does not mention.
	GapTerms []string
}

// CheckResult is the outcome of VerifyAI.
type CheckResult struct {
	// Document is the truthful tailored CV: the draft with every violating change reverted.
	Document cvdoc.Document
	// Rejected are the reverted changes; Changes the accepted ones (the change log).
	Rejected []Finding
	Changes  []Change
}

type checkMode int

const (
	modeRevert checkMode = iota
	modeReport
)

// VerifyAI checks an AI's tailored CV against the main CV and reverts what adds a fact.
func VerifyAI(in CheckInput) CheckResult {
	c := newChecker(in, modeRevert)
	doc := c.document(in.Main, in.Draft)
	return CheckResult{Document: doc, Rejected: nonNilFindings(c.findings), Changes: nonNilChanges(c.changes)}
}

// AuditUserEdit lists what of the owner's edited tailored CV the main CV does not have. Nothing
// is changed.
func AuditUserEdit(in CheckInput) []Finding {
	c := newChecker(in, modeReport)
	c.document(in.Main, in.Draft)
	return nonNilFindings(c.findings)
}

type checker struct {
	mode        checkMode
	mainLang    string
	lang        string
	translating bool
	cvCorpus    *Corpus
	cvNumbers   NumberSet
	gapTerms    []string
	sectionOf   map[uuid.UUID]string
	findings    []Finding
	changes     []Change
}

func newChecker(in CheckInput, mode checkMode) *checker {
	lang := in.Language
	if lang == "" {
		lang = in.Main.Layout.Language
	}
	c := &checker{
		mode: mode, mainLang: in.Main.Layout.Language, lang: lang,
		translating: !SameLanguage(lang, in.Main.Layout.Language),
		cvCorpus:    NewCorpus(DocumentTexts(in.Main)...),
		cvNumbers:   DocumentNumbers(in.Main),
		sectionOf:   map[uuid.UUID]string{},
	}
	for _, t := range in.GapTerms {
		// A gap the CV does mention is no gap (the sanity check removes those, this is a backstop).
		if !c.cvCorpus.HasPhrase(t) {
			c.gapTerms = append(c.gapTerms, t)
		}
	}
	for key, ids := range itemIDs(in.Main) {
		for _, id := range ids {
			c.sectionOf[id] = key
		}
	}
	return c
}

func (c *checker) find(f Finding) {
	if f.Values == nil {
		f.Values = []string{}
	}
	c.findings = append(c.findings, f)
}

func (c *checker) change(ch Change) {
	if c.mode == modeRevert {
		c.changes = append(c.changes, ch)
	}
}

// fieldClass says what may happen to a field.
type fieldClass int

const (
	// classFixed must stay as in the main CV.
	classFixed fieldClass = iota
	// classTitle may change only as a translation (another language than the main CV's).
	classTitle
	// classText may be rephrased or translated: rules (c) and (d) against its item.
	classText
	// classBullets are bullet points: no more than the item has, each like classText.
	classBullets
	// classKeywords are keywords: each must appear in the main CV.
	classKeywords
	// classSubset entries must be entries of the main CV's item (courses).
	classSubset
)

type fieldSpec[T any] struct {
	name     string
	class    fieldClass
	limit    int // characters of a text or of each entry
	maxItems int // entries of a list
	get      func(*T) string
	set      func(*T, string)
	list     func(*T) *[]string
}

type sectionSpec[T any] struct {
	key    string
	id     func(*T) uuid.UUID
	label  func(*T) string
	fields []fieldSpec[T]
}

func str[T any](name string, class fieldClass, limit int, p func(*T) *string) fieldSpec[T] {
	return fieldSpec[T]{name: name, class: class, limit: limit,
		get: func(t *T) string { return *p(t) }, set: func(t *T, v string) { *p(t) = v }}
}

func lst[T any](name string, class fieldClass, limit, maxItems int, p func(*T) *[]string) fieldSpec[T] {
	return fieldSpec[T]{name: name, class: class, limit: limit, maxItems: maxItems, list: p}
}

func (f fieldSpec[T]) texts(t *T) []string {
	if f.list != nil {
		return *f.list(t)
	}
	return []string{f.get(t)}
}

func (s sectionSpec[T]) texts(t *T) []string {
	var out []string
	for _, f := range s.fields {
		out = append(out, f.texts(t)...)
	}
	return out
}

// numberTexts are the texts whose numbers an item states: its texts, but of a date only its
// year (the month of "2021-03" is not a number the CV says), and no URL.
func (s sectionSpec[T]) numberTexts(t *T) []string {
	var out []string
	for _, f := range s.fields {
		switch {
		case f.name == "url":
		case strings.HasSuffix(f.name, "date"):
			out = append(out, years(f.get(t))...)
		default:
			out = append(out, f.texts(t)...)
		}
	}
	return out
}

// years returns the four-digit years of a date or a free-text date ("2020-2022").
func years(s string) []string {
	var out []string
	rs := []rune(s)
	for i := 0; i+4 <= len(rs); i++ {
		if (i == 0 || !isDigitRune(rs[i-1])) && isDigitRune(rs[i]) && isDigitRune(rs[i+1]) && isDigitRune(rs[i+2]) && isDigitRune(rs[i+3]) &&
			(i+4 == len(rs) || !isDigitRune(rs[i+4])) {
			out = append(out, string(rs[i:i+4]))
		}
	}
	return out
}

func isDigitRune(r rune) bool { return r >= '0' && r <= '9' }

// DocumentNumbers is the set of numbers a document states: in its texts (summary, items' fields;
// of dates only the years), never in contact data or addresses.
func DocumentNumbers(d cvdoc.Document) NumberSet {
	lang := d.Layout.Language
	s := NumbersOf(lang, d.Basics.Headline, d.Basics.Summary)
	add := func(texts []string) {
		for _, t := range texts {
			s.Add(t, lang)
		}
	}
	add(numberTexts(workSpec, d.Work))
	add(numberTexts(educationSpec, d.Education))
	add(numberTexts(skillSpec, d.Skills))
	add(numberTexts(projectSpec, d.Projects))
	add(numberTexts(certificationSpec, d.Certifications))
	add(numberTexts(languageSpec, d.Languages))
	add(numberTexts(awardSpec, d.Awards))
	add(numberTexts(publicationSpec, d.Publications))
	add(numberTexts(volunteerSpec, d.Volunteer))
	add(numberTexts(interestSpec, d.Interests))
	for _, cs := range d.CustomSections {
		add([]string{cs.Title})
		add(numberTexts(customItemSpec(""), cs.Items))
	}
	return s
}

func numberTexts[T any](spec sectionSpec[T], items []T) []string {
	var out []string
	for i := range items {
		out = append(out, spec.numberTexts(&items[i])...)
	}
	return out
}

func joinLabel(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

var workSpec = sectionSpec[cvdoc.WorkItem]{
	key: string(cvdoc.SectionWork), id: func(w *cvdoc.WorkItem) uuid.UUID { return w.ID },
	label: func(w *cvdoc.WorkItem) string { return joinLabel(w.Position, w.Company) },
	fields: []fieldSpec[cvdoc.WorkItem]{
		str("company", classFixed, cvdoc.MaxShortText, func(w *cvdoc.WorkItem) *string { return &w.Company }),
		str("position", classTitle, cvdoc.MaxShortText, func(w *cvdoc.WorkItem) *string { return &w.Position }),
		str("location", classFixed, cvdoc.MaxShortText, func(w *cvdoc.WorkItem) *string { return &w.Location }),
		str("employment_type", classFixed, 30, func(w *cvdoc.WorkItem) *string { return &w.EmploymentType }),
		str("start_date", classFixed, 10, func(w *cvdoc.WorkItem) *string { return &w.StartDate }),
		str("end_date", classFixed, 10, func(w *cvdoc.WorkItem) *string { return &w.EndDate }),
		str("url", classFixed, cvdoc.MaxURL, func(w *cvdoc.WorkItem) *string { return &w.URL }),
		str("summary", classText, cvdoc.MaxSummary, func(w *cvdoc.WorkItem) *string { return &w.Summary }),
		lst("highlights", classBullets, cvdoc.MaxHighlight, cvdoc.MaxHighlights, func(w *cvdoc.WorkItem) *[]string { return &w.Highlights }),
		lst("keywords", classKeywords, cvdoc.MaxKeyword, cvdoc.MaxKeywords, func(w *cvdoc.WorkItem) *[]string { return &w.Keywords }),
	},
}

var educationSpec = sectionSpec[cvdoc.EducationItem]{
	key: string(cvdoc.SectionEducation), id: func(e *cvdoc.EducationItem) uuid.UUID { return e.ID },
	label: func(e *cvdoc.EducationItem) string { return joinLabel(e.StudyType, e.Area, e.Institution) },
	fields: []fieldSpec[cvdoc.EducationItem]{
		str("institution", classFixed, cvdoc.MaxShortText, func(e *cvdoc.EducationItem) *string { return &e.Institution }),
		str("area", classTitle, cvdoc.MaxShortText, func(e *cvdoc.EducationItem) *string { return &e.Area }),
		str("study_type", classFixed, 100, func(e *cvdoc.EducationItem) *string { return &e.StudyType }),
		str("start_date", classFixed, 10, func(e *cvdoc.EducationItem) *string { return &e.StartDate }),
		str("end_date", classFixed, 10, func(e *cvdoc.EducationItem) *string { return &e.EndDate }),
		str("score", classFixed, 60, func(e *cvdoc.EducationItem) *string { return &e.Score }),
		lst("courses", classSubset, cvdoc.MaxShortText, 50, func(e *cvdoc.EducationItem) *[]string { return &e.Courses }),
		lst("highlights", classBullets, cvdoc.MaxHighlight, cvdoc.MaxHighlights, func(e *cvdoc.EducationItem) *[]string { return &e.Highlights }),
	},
}

var skillSpec = sectionSpec[cvdoc.SkillItem]{
	key: string(cvdoc.SectionSkills), id: func(s *cvdoc.SkillItem) uuid.UUID { return s.ID },
	label: func(s *cvdoc.SkillItem) string { return s.Name },
	fields: []fieldSpec[cvdoc.SkillItem]{
		str("name", classFixed, 100, func(s *cvdoc.SkillItem) *string { return &s.Name }),
		str("level", classFixed, 60, func(s *cvdoc.SkillItem) *string { return &s.Level }),
		str("category", classFixed, 60, func(s *cvdoc.SkillItem) *string { return &s.Category }),
		lst("keywords", classKeywords, cvdoc.MaxKeyword, cvdoc.MaxKeywords, func(s *cvdoc.SkillItem) *[]string { return &s.Keywords }),
	},
}

var projectSpec = sectionSpec[cvdoc.ProjectItem]{
	key: string(cvdoc.SectionProjects), id: func(p *cvdoc.ProjectItem) uuid.UUID { return p.ID },
	label: func(p *cvdoc.ProjectItem) string { return p.Name },
	fields: []fieldSpec[cvdoc.ProjectItem]{
		str("name", classFixed, cvdoc.MaxShortText, func(p *cvdoc.ProjectItem) *string { return &p.Name }),
		str("url", classFixed, cvdoc.MaxURL, func(p *cvdoc.ProjectItem) *string { return &p.URL }),
		str("start_date", classFixed, 10, func(p *cvdoc.ProjectItem) *string { return &p.StartDate }),
		str("end_date", classFixed, 10, func(p *cvdoc.ProjectItem) *string { return &p.EndDate }),
		str("description", classText, cvdoc.MaxSummary, func(p *cvdoc.ProjectItem) *string { return &p.Description }),
		lst("highlights", classBullets, cvdoc.MaxHighlight, cvdoc.MaxHighlights, func(p *cvdoc.ProjectItem) *[]string { return &p.Highlights }),
		lst("keywords", classKeywords, cvdoc.MaxKeyword, cvdoc.MaxKeywords, func(p *cvdoc.ProjectItem) *[]string { return &p.Keywords }),
	},
}

var certificationSpec = sectionSpec[cvdoc.CertificationItem]{
	key: string(cvdoc.SectionCertifications), id: func(c *cvdoc.CertificationItem) uuid.UUID { return c.ID },
	label: func(c *cvdoc.CertificationItem) string { return joinLabel(c.Name, c.Issuer) },
	fields: []fieldSpec[cvdoc.CertificationItem]{
		str("name", classFixed, cvdoc.MaxShortText, func(c *cvdoc.CertificationItem) *string { return &c.Name }),
		str("issuer", classFixed, cvdoc.MaxShortText, func(c *cvdoc.CertificationItem) *string { return &c.Issuer }),
		str("date", classFixed, 10, func(c *cvdoc.CertificationItem) *string { return &c.Date }),
		str("url", classFixed, cvdoc.MaxURL, func(c *cvdoc.CertificationItem) *string { return &c.URL }),
	},
}

var languageSpec = sectionSpec[cvdoc.LanguageItem]{
	key: string(cvdoc.SectionLanguages), id: func(l *cvdoc.LanguageItem) uuid.UUID { return l.ID },
	label: func(l *cvdoc.LanguageItem) string { return joinLabel(l.Language, string(l.Fluency)) },
	fields: []fieldSpec[cvdoc.LanguageItem]{
		str("language", classFixed, 60, func(l *cvdoc.LanguageItem) *string { return &l.Language }),
		{name: "fluency", class: classFixed, limit: 10,
			get: func(l *cvdoc.LanguageItem) string { return string(l.Fluency) },
			set: func(l *cvdoc.LanguageItem, v string) { l.Fluency = cvdoc.Fluency(v) }},
	},
}

var awardSpec = sectionSpec[cvdoc.AwardItem]{
	key: string(cvdoc.SectionAwards), id: func(a *cvdoc.AwardItem) uuid.UUID { return a.ID },
	label: func(a *cvdoc.AwardItem) string { return joinLabel(a.Title, a.Awarder) },
	fields: []fieldSpec[cvdoc.AwardItem]{
		str("title", classFixed, cvdoc.MaxShortText, func(a *cvdoc.AwardItem) *string { return &a.Title }),
		str("awarder", classFixed, cvdoc.MaxShortText, func(a *cvdoc.AwardItem) *string { return &a.Awarder }),
		str("date", classFixed, 10, func(a *cvdoc.AwardItem) *string { return &a.Date }),
		str("summary", classText, 1000, func(a *cvdoc.AwardItem) *string { return &a.Summary }),
	},
}

var publicationSpec = sectionSpec[cvdoc.PublicationItem]{
	key: string(cvdoc.SectionPublications), id: func(p *cvdoc.PublicationItem) uuid.UUID { return p.ID },
	label: func(p *cvdoc.PublicationItem) string { return joinLabel(p.Name, p.Publisher) },
	fields: []fieldSpec[cvdoc.PublicationItem]{
		str("name", classFixed, 200, func(p *cvdoc.PublicationItem) *string { return &p.Name }),
		str("publisher", classFixed, cvdoc.MaxShortText, func(p *cvdoc.PublicationItem) *string { return &p.Publisher }),
		str("release_date", classFixed, 10, func(p *cvdoc.PublicationItem) *string { return &p.ReleaseDate }),
		str("url", classFixed, cvdoc.MaxURL, func(p *cvdoc.PublicationItem) *string { return &p.URL }),
		str("summary", classText, 1000, func(p *cvdoc.PublicationItem) *string { return &p.Summary }),
	},
}

var volunteerSpec = sectionSpec[cvdoc.VolunteerItem]{
	key: string(cvdoc.SectionVolunteer), id: func(v *cvdoc.VolunteerItem) uuid.UUID { return v.ID },
	label: func(v *cvdoc.VolunteerItem) string { return joinLabel(v.Position, v.Organization) },
	fields: []fieldSpec[cvdoc.VolunteerItem]{
		str("organization", classFixed, cvdoc.MaxShortText, func(v *cvdoc.VolunteerItem) *string { return &v.Organization }),
		str("position", classTitle, cvdoc.MaxShortText, func(v *cvdoc.VolunteerItem) *string { return &v.Position }),
		str("start_date", classFixed, 10, func(v *cvdoc.VolunteerItem) *string { return &v.StartDate }),
		str("end_date", classFixed, 10, func(v *cvdoc.VolunteerItem) *string { return &v.EndDate }),
		str("summary", classText, cvdoc.MaxSummary, func(v *cvdoc.VolunteerItem) *string { return &v.Summary }),
		lst("highlights", classBullets, cvdoc.MaxHighlight, cvdoc.MaxHighlights, func(v *cvdoc.VolunteerItem) *[]string { return &v.Highlights }),
	},
}

var interestSpec = sectionSpec[cvdoc.InterestItem]{
	key: string(cvdoc.SectionInterests), id: func(i *cvdoc.InterestItem) uuid.UUID { return i.ID },
	label: func(i *cvdoc.InterestItem) string { return i.Name },
	fields: []fieldSpec[cvdoc.InterestItem]{
		str("name", classFixed, 100, func(i *cvdoc.InterestItem) *string { return &i.Name }),
		lst("keywords", classKeywords, cvdoc.MaxKeyword, 20, func(i *cvdoc.InterestItem) *[]string { return &i.Keywords }),
	},
}

func customItemSpec(key string) sectionSpec[cvdoc.CustomItem] {
	return sectionSpec[cvdoc.CustomItem]{
		key: key, id: func(i *cvdoc.CustomItem) uuid.UUID { return i.ID },
		label: func(i *cvdoc.CustomItem) string { return joinLabel(i.Title, i.Subtitle) },
		fields: []fieldSpec[cvdoc.CustomItem]{
			str("title", classFixed, cvdoc.MaxShortText, func(i *cvdoc.CustomItem) *string { return &i.Title }),
			str("subtitle", classFixed, cvdoc.MaxShortText, func(i *cvdoc.CustomItem) *string { return &i.Subtitle }),
			str("date", classFixed, 60, func(i *cvdoc.CustomItem) *string { return &i.Date }),
			str("description", classText, cvdoc.MaxSummary, func(i *cvdoc.CustomItem) *string { return &i.Description }),
			lst("highlights", classBullets, cvdoc.MaxHighlight, cvdoc.MaxHighlights, func(i *cvdoc.CustomItem) *[]string { return &i.Highlights }),
		},
	}
}

// customSectionsKey is the section of findings about whole custom sections.
const customSectionsKey = "custom_sections"

// itemIDs lists the main CV's item ids by section key (custom items under "custom:<id>", the
// custom sections themselves under "custom_sections").
func itemIDs(d cvdoc.Document) map[string][]uuid.UUID {
	out := map[string][]uuid.UUID{}
	add := func(key string, id uuid.UUID) { out[key] = append(out[key], id) }
	for _, w := range d.Work {
		add(workSpec.key, w.ID)
	}
	for _, e := range d.Education {
		add(educationSpec.key, e.ID)
	}
	for _, s := range d.Skills {
		add(skillSpec.key, s.ID)
	}
	for _, p := range d.Projects {
		add(projectSpec.key, p.ID)
	}
	for _, c := range d.Certifications {
		add(certificationSpec.key, c.ID)
	}
	for _, l := range d.Languages {
		add(languageSpec.key, l.ID)
	}
	for _, a := range d.Awards {
		add(awardSpec.key, a.ID)
	}
	for _, p := range d.Publications {
		add(publicationSpec.key, p.ID)
	}
	for _, v := range d.Volunteer {
		add(volunteerSpec.key, v.ID)
	}
	for _, i := range d.Interests {
		add(interestSpec.key, i.ID)
	}
	for _, s := range d.CustomSections {
		add(customSectionsKey, s.ID)
		for _, it := range s.Items {
			add(string(cvdoc.CustomSectionKey(s.ID)), it.ID)
		}
	}
	return out
}

// HasItem reports whether the document has an item (or a custom section) with this id.
func HasItem(d cvdoc.Document, id uuid.UUID) bool {
	for _, ids := range itemIDs(d) {
		if slices.Contains(ids, id) {
			return true
		}
	}
	return false
}

// DocumentTexts are every text of a document (its corpus): basics, every field of every item.
func DocumentTexts(d cvdoc.Document) []string {
	b := d.Basics
	out := []string{b.Name, b.Headline, b.Email, b.Phone, b.Website, b.Summary,
		b.Location.Address, b.Location.PostalCode, b.Location.City, b.Location.Region, b.Location.CountryCode}
	for _, p := range b.Profiles {
		out = append(out, p.Network, p.Username, p.URL)
	}
	out = appendTexts(out, workSpec, d.Work)
	out = appendTexts(out, educationSpec, d.Education)
	out = appendTexts(out, skillSpec, d.Skills)
	out = appendTexts(out, projectSpec, d.Projects)
	out = appendTexts(out, certificationSpec, d.Certifications)
	out = appendTexts(out, languageSpec, d.Languages)
	out = appendTexts(out, awardSpec, d.Awards)
	out = appendTexts(out, publicationSpec, d.Publications)
	out = appendTexts(out, volunteerSpec, d.Volunteer)
	out = appendTexts(out, interestSpec, d.Interests)
	for _, s := range d.CustomSections {
		out = append(out, s.Title)
		out = appendTexts(out, customItemSpec(""), s.Items)
	}
	return out
}

func appendTexts[T any](out []string, spec sectionSpec[T], items []T) []string {
	for i := range items {
		out = append(out, spec.texts(&items[i])...)
	}
	return out
}

func idPtr(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func joinList(items []string) string { return strings.Join(items, "\n") }

// problem is why a text cannot be accepted (zero Rule: none).
type problem struct {
	rule   Rule
	values []string
}

// textProblem checks a rephrased text: length, numbers (c) and gaps (d) against its source.
func (c *checker) textProblem(text string, numbers NumberSet, source *Corpus, limit int) problem {
	if limit > 0 && runeLen(text) > limit {
		return problem{rule: RuleTooLong, values: []string{}}
	}
	if missing := numbers.Missing(text, c.lang); len(missing) > 0 {
		return problem{rule: RuleNewNumber, values: missing}
	}
	var gaps []string
	for _, term := range MentionedTerms(text, c.gapTerms) {
		if !source.HasPhrase(term) {
			gaps = append(gaps, term)
		}
	}
	if len(gaps) > 0 {
		return problem{rule: RuleGapSkillMentioned, values: gaps}
	}
	return problem{}
}

// document checks the whole draft; in revert mode it returns the truthful document.
func (c *checker) document(main, draft cvdoc.Document) cvdoc.Document {
	out := draft
	out.Basics = c.basics(main.Basics, draft.Basics)
	out.Work = verifySection(c, workSpec, main.Work, draft.Work)
	out.Education = verifySection(c, educationSpec, main.Education, draft.Education)
	out.Skills = verifySection(c, skillSpec, main.Skills, draft.Skills)
	out.Projects = verifySection(c, projectSpec, main.Projects, draft.Projects)
	out.Certifications = verifySection(c, certificationSpec, main.Certifications, draft.Certifications)
	out.Languages = verifySection(c, languageSpec, main.Languages, draft.Languages)
	out.Awards = verifySection(c, awardSpec, main.Awards, draft.Awards)
	out.Publications = verifySection(c, publicationSpec, main.Publications, draft.Publications)
	out.Volunteer = verifySection(c, volunteerSpec, main.Volunteer, draft.Volunteer)
	out.Interests = verifySection(c, interestSpec, main.Interests, draft.Interests)
	out.CustomSections = c.customSections(main.CustomSections, draft.CustomSections)
	if c.mode == modeRevert {
		out.Labels = main.Labels
		out.Normalise()
		c.sectionChanges(main, out)
	}
	return out
}

func (c *checker) basics(main, draft cvdoc.Basics) cvdoc.Basics {
	out := main
	if c.mode == modeReport {
		out = draft
	}
	fixed := []struct {
		name       string
		main, next string
	}{
		{"name", main.Name, draft.Name}, {"email", main.Email, draft.Email}, {"phone", main.Phone, draft.Phone},
		{"website", main.Website, draft.Website}, {"location", locationText(main.Location), locationText(draft.Location)},
		{"profiles", profilesText(main.Profiles), profilesText(draft.Profiles)}, {"photo_id", photoText(main.PhotoID), photoText(draft.PhotoID)},
	}
	for _, f := range fixed {
		if f.main != f.next {
			c.find(Finding{Rule: RuleFixedField, Section: "basics", Field: f.name, Before: f.main, After: f.next})
		}
	}
	// The headline is the person's title: like a position title, it may only be translated.
	if draft.Headline != main.Headline {
		switch {
		case !c.translating:
			c.find(Finding{Rule: RuleTranslationNotAllowed, Section: "basics", Field: "headline", Before: main.Headline, After: draft.Headline, Values: []string{}})
		default:
			if p := c.textProblem(draft.Headline, c.cvNumbers, c.cvCorpus, cvdoc.MaxHeadline); p.rule != "" {
				c.find(Finding{Rule: p.rule, Section: "basics", Field: "headline", Before: main.Headline, After: draft.Headline, Values: p.values})
			} else {
				out.Headline = draft.Headline
				c.change(Change{Kind: ChangeTranslated, Section: "basics", Field: "headline", Before: main.Headline, After: draft.Headline})
			}
		}
	}
	// The summary may use the facts of the whole CV (rule e).
	if draft.Summary != main.Summary {
		if p := c.textProblem(draft.Summary, c.cvNumbers, c.cvCorpus, cvdoc.MaxSummary); p.rule != "" {
			c.find(Finding{Rule: p.rule, Section: "basics", Field: "summary", Before: main.Summary, After: draft.Summary, Values: p.values})
		} else {
			out.Summary = draft.Summary
			c.change(Change{Kind: ChangeSummary, Section: "basics", Field: "summary", Before: main.Summary, After: draft.Summary})
		}
	}
	return out
}

func locationText(l cvdoc.Location) string {
	return strings.Join([]string{l.Address, l.PostalCode, l.City, l.Region, l.CountryCode}, "|")
}

func profilesText(ps []cvdoc.Profile) string {
	parts := make([]string, 0, len(ps))
	for _, p := range ps {
		parts = append(parts, p.Network+"|"+p.Username+"|"+p.URL)
	}
	return strings.Join(parts, "\n")
}

func photoText(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func verifySection[T any](c *checker, spec sectionSpec[T], main, draft []T) []T {
	byID := make(map[uuid.UUID]*T, len(main))
	for i := range main {
		byID[spec.id(&main[i])] = &main[i]
	}
	out := make([]T, 0, len(draft))
	seen := map[uuid.UUID]bool{}
	var kept []uuid.UUID
	for i := range draft {
		d := &draft[i]
		id := spec.id(d)
		orig, ok := byID[id]
		switch {
		case !ok:
			rule := RuleUnknownItem
			if other, known := c.sectionOf[id]; known && other != spec.key {
				rule = RuleWrongSection
			}
			c.find(Finding{Rule: rule, Section: spec.key, ItemID: idPtr(id), After: spec.label(d)})
			if c.mode == modeReport {
				out = append(out, *d)
			}
			continue
		case seen[id]:
			c.find(Finding{Rule: RuleDuplicateItem, Section: spec.key, ItemID: idPtr(id), After: spec.label(d)})
			continue
		}
		seen[id] = true
		kept = append(kept, id)
		out = append(out, verifyItem(c, spec, orig, d))
	}
	if c.mode == modeRevert {
		var mainOrder []uuid.UUID
		for i := range main {
			id := spec.id(&main[i])
			mainOrder = append(mainOrder, id)
			if !seen[id] {
				c.change(Change{Kind: ChangeHidden, Section: spec.key, ItemID: idPtr(id), Before: spec.label(&main[i])})
			}
		}
		for _, id := range movedItems(mainOrder, kept) {
			c.change(Change{Kind: ChangeReordered, Section: spec.key, ItemID: idPtr(id)})
		}
	}
	return out
}

func verifyItem[T any](c *checker, spec sectionSpec[T], orig, draft *T) T {
	out := *orig
	if c.mode == modeReport {
		out = *draft
	}
	id := idPtr(spec.id(orig))
	source := spec.texts(orig)
	numbers := NumbersOf(c.mainLang, spec.numberTexts(orig)...)
	corpus := NewCorpus(source...)
	for _, f := range spec.fields {
		finding := func(rule Rule, before, after string, values []string) {
			c.find(Finding{Rule: rule, Section: spec.key, ItemID: id, Field: f.name, Before: before, After: after, Values: values})
		}
		switch f.class {
		case classFixed:
			if o, n := f.get(orig), f.get(draft); o != n {
				finding(RuleFixedField, o, n, nil)
			}
		case classTitle:
			o, n := f.get(orig), f.get(draft)
			if o == n {
				continue
			}
			if !c.translating {
				finding(RuleTranslationNotAllowed, o, n, nil)
				continue
			}
			if n == "" {
				finding(RuleFixedField, o, n, nil)
				continue
			}
			if p := c.textProblem(n, numbers, corpus, f.limit); p.rule != "" {
				finding(p.rule, o, n, p.values)
				continue
			}
			if c.mode == modeRevert {
				f.set(&out, n)
			}
			c.change(Change{Kind: ChangeTranslated, Section: spec.key, ItemID: id, Field: f.name, Before: o, After: n})
		case classText:
			o, n := f.get(orig), f.get(draft)
			if o == n {
				continue
			}
			if n != "" {
				if p := c.textProblem(n, numbers, corpus, f.limit); p.rule != "" {
					finding(p.rule, o, n, p.values)
					continue
				}
			}
			if c.mode == modeRevert {
				f.set(&out, n)
			}
			kind := ChangeRephrased
			if n == "" {
				kind = ChangeHidden
			}
			c.change(Change{Kind: kind, Section: spec.key, ItemID: id, Field: f.name, Before: o, After: n})
		case classBullets:
			o, n := *f.list(orig), *f.list(draft)
			if slices.Equal(o, n) {
				continue
			}
			if len(n) > len(o) {
				finding(RuleHighlightsAdded, joinList(o), joinList(n), []string{})
				continue
			}
			result := c.bulletsOf(o, n, f.limit, numbers, corpus, finding)
			if c.mode == modeRevert {
				*f.list(&out) = result
			}
			if !slices.Equal(o, result) {
				c.change(Change{Kind: listChangeKind(o, result), Section: spec.key, ItemID: id, Field: f.name, Before: joinList(o), After: joinList(result)})
			}
		case classKeywords:
			o, n := *f.list(orig), *f.list(draft)
			if slices.Equal(o, n) {
				continue
			}
			result := c.keywordsOf(n, f.limit, f.maxItems, finding)
			if c.mode == modeRevert {
				*f.list(&out) = result
			}
			if !slices.Equal(o, result) {
				c.change(Change{Kind: listChangeKind(o, result), Section: spec.key, ItemID: id, Field: f.name, Before: joinList(o), After: joinList(result)})
			}
		case classSubset:
			o, n := *f.list(orig), *f.list(draft)
			if slices.Equal(o, n) {
				continue
			}
			result := []string{}
			for _, entry := range n {
				if !slices.Contains(o, entry) || slices.Contains(result, entry) {
					finding(RuleFixedField, "", entry, []string{entry})
					continue
				}
				result = append(result, entry)
			}
			if c.mode == modeRevert {
				*f.list(&out) = result
			}
			if !slices.Equal(o, result) {
				c.change(Change{Kind: listChangeKind(o, result), Section: spec.key, ItemID: id, Field: f.name, Before: joinList(o), After: joinList(result)})
			}
		}
	}
	return out
}

// bulletsOf checks rephrased bullet points one by one; a violating one is reverted to the item's
// closest original bullet point (by shared words) that is not used yet, or left out when there
// is none.
func (c *checker) bulletsOf(orig, next []string, limit int, numbers NumberSet, corpus *Corpus, finding func(Rule, string, string, []string)) []string {
	used := make([]bool, len(orig))
	result := make([]string, 0, len(next))
	for i, b := range next {
		if strings.TrimSpace(b) == "" {
			continue
		}
		closest := closestUnused(orig, used, b)
		if closest < 0 && i < len(orig) && !used[i] {
			closest = i // nothing shares a word: the bullet point in the same place
		}
		p := c.textProblem(b, numbers, corpus, limit)
		if p.rule == "" {
			if closest >= 0 {
				used[closest] = true
			}
			result = append(result, b)
			continue
		}
		before := ""
		if closest >= 0 {
			before = orig[closest]
		}
		finding(p.rule, before, b, p.values)
		if c.mode == modeReport {
			result = append(result, b)
			continue
		}
		if closest >= 0 && !slices.Contains(result, orig[closest]) {
			used[closest] = true
			result = append(result, orig[closest])
		}
	}
	return result
}

// closestUnused is the index of the original bullet point sharing the most words with text,
// among those not used yet; -1 when none shares a word.
func closestUnused(orig []string, used []bool, text string) int {
	words := map[string]bool{}
	for _, t := range Tokens(text) {
		words[t] = true
	}
	best, bestScore := -1, 0.0
	for i, o := range orig {
		if used[i] {
			continue
		}
		toks := Tokens(o)
		shared, union := 0, len(words)
		seen := map[string]bool{}
		for _, t := range toks {
			if seen[t] {
				continue
			}
			seen[t] = true
			if words[t] {
				shared++
			} else {
				union++
			}
		}
		if union == 0 || shared == 0 {
			continue
		}
		if score := float64(shared) / float64(union); score > bestScore {
			best, bestScore = i, score
		}
	}
	return best
}

// keywordsOf keeps the keywords the main CV has (rule d), once each, within the limits.
func (c *checker) keywordsOf(next []string, limit, maxItems int, finding func(Rule, string, string, []string)) []string {
	result := []string{}
	seen := map[string]bool{}
	for _, k := range next {
		key := strings.Join(Tokens(k), " ")
		if seen[key] {
			continue
		}
		if k == "" || runeLen(k) > limit {
			finding(RuleTooLong, "", k, []string{k})
			if c.mode == modeReport {
				result = append(result, k)
			}
			continue
		}
		if !c.cvCorpus.HasPhrase(k) {
			finding(RuleSkillNotInCV, "", k, []string{k})
			if c.mode == modeReport {
				result = append(result, k)
			}
			continue
		}
		seen[key] = true
		result = append(result, k)
	}
	if maxItems > 0 && len(result) > maxItems && c.mode == modeRevert {
		result = result[:maxItems]
	}
	return result
}

func listChangeKind(before, after []string) ChangeKind {
	switch {
	case !allIn(after, before):
		return ChangeRephrased
	case len(after) < len(before):
		return ChangeHidden // something was left out (and maybe reordered)
	}
	return ChangeReordered
}

func allIn(items, set []string) bool {
	for _, i := range items {
		if !slices.Contains(set, i) {
			return false
		}
	}
	return true
}

// movedItems returns the kept ids that moved against the main order: those outside the longest
// run that kept its relative order.
func movedItems(mainOrder, kept []uuid.UUID) []uuid.UUID {
	pos := make(map[uuid.UUID]int, len(mainOrder))
	for i, id := range mainOrder {
		pos[id] = i
	}
	seq := make([]int, len(kept))
	for i, id := range kept {
		seq[i] = pos[id]
	}
	inLIS := longestIncreasing(seq)
	var out []uuid.UUID
	for i, id := range kept {
		if !inLIS[i] {
			out = append(out, id)
		}
	}
	return out
}

// longestIncreasing marks the elements of one longest strictly increasing subsequence.
func longestIncreasing(seq []int) []bool {
	n := len(seq)
	length := make([]int, n)
	prev := make([]int, n)
	best := -1
	for i := range seq {
		length[i], prev[i] = 1, -1
		for j := 0; j < i; j++ {
			if seq[j] < seq[i] && length[j]+1 > length[i] {
				length[i], prev[i] = length[j]+1, j
			}
		}
		if best < 0 || length[i] > length[best] {
			best = i
		}
	}
	marks := make([]bool, n)
	for i := best; i >= 0; i = prev[i] {
		marks[i] = true
	}
	return marks
}

func nonNilFindings(f []Finding) []Finding {
	if f == nil {
		return []Finding{}
	}
	return f
}

func nonNilChanges(c []Change) []Change {
	if c == nil {
		return []Change{}
	}
	return c
}
