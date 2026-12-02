package aitask

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// The AI tasks' names (metrics, spans, logs and the fake's fixture files use them).
const (
	TaskTailor      = "tailoring.tailor"
	TaskCoverLetter = "tailoring.cover_letter"
)

// maxListingText bounds the listing's description sent along (its sections go whole).
const maxListingText = 12000

// tailorMaxOutputTokens gives long multi-page CVs enough output headroom (including thinking tokens).
const tailorMaxOutputTokens = 24576

// TailorInstructions is the system prompt of "tailoring.tailor". The rules are also checked by
// the backend (domain.VerifyAI): what breaks them is undone.
const TailorInstructions = `You tailor a candidate's CV to one job listing, honestly. You work only with what the CV says.

Rules (software checks every answer and undoes any change that breaks them):
1. Use only the CV's items, named by their "id". Never invent an item and never move an item to another section. To leave an item out, omit it. You may reorder the items of a section, reorder the sections (section_order) and hide whole sections (hidden_sections).
2. Copy these fields exactly, character for character: company, institution, start_date, end_date, date, release_date, url, the names of skills, projects, certifications, languages and interests, issuer, awarder, publisher, organization, the titles and subtitles of awards and custom entries, location, employment_type, level, category, study_type, score, language, fluency, courses (you may leave courses out).
3. "position", "area" and the headline may change only to translate them into the target language when it differs from the CV's language; otherwise copy them (null keeps the headline).
4. You may rephrase and translate summaries, descriptions and highlights to bring out what matters for this listing. Never add a number, percentage, amount, duration or year the same item does not state. Never claim a skill, tool, employer, title, degree or experience the CV does not show. Never give an item more highlights than it has.
5. Keywords must be words the CV uses; you may reorder them, drop them or take them from elsewhere in the CV. Do not translate keywords or skill names.
6. The summary may only use facts stated elsewhere in the CV (null keeps it).
7. Write every text you change in the target language.

Then judge the match honestly: "score" (0 to 100), "matched_keywords" (the listing's important technologies, tools and methods the CV shows), "missing_keywords" (those it does not show: the gaps, never hidden), "requirement_coverage" (every requirement and nice-to-have of the listing as it says it, whether the CV covers it, and the ids of the CV items that show it) and up to five short "notes" for the candidate in the target language.`

// TailorInput is what the tailoring is made from.
type TailorInput struct {
	Main        cvdoc.Document
	Listing     contracts.JobListing
	Language    string
	TargetPages int
}

// lengthGuidance describes how aggressively the AI should trim the CV to fit targetPages.
func lengthGuidance(targetPages int) string {
	switch targetPages {
	case 1:
		return "\n\nLength target (1 printed page): Aim strictly for a single A4/Letter page (~450-550 words total). " +
			"Keep only the 2-4 most relevant roles and projects, 2-3 crisp bullets per kept item, a 2-sentence summary, " +
			"and omit older or less relevant items and low-value sections (hidden_sections). Never break rules 1-7."
	case 2:
		return "\n\nLength target (2 printed pages): Aim strictly to fit within 2 printed A4/Letter pages (~850-1050 words total). " +
			"Prioritise the most relevant and recent roles and projects; omit older or off-target roles, projects, awards, " +
			"publications and low-impact sections (hidden_sections) rather than crowding the page. Keep 2-4 high-impact " +
			"bullets per kept role and a concise 2-3 sentence summary. Never break rules 1-7."
	default:
		return fmt.Sprintf("\n\nLength target (%d printed pages): Aim to fit strictly within %d printed A4/Letter pages "+
			"(~%d-%d words total). Omit older or off-target roles, projects and sections that do not strengthen the match, "+
			"and tighten verbose bullets while preserving concrete results. Never break rules 1-7.",
			targetPages, targetPages, targetPages*420, targetPages*520)
	}
}

func listingPayload(listing contracts.JobListing) map[string]any {
	description := listing.DescriptionText
	if r := []rune(description); len(r) > maxListingText {
		description = string(r[:maxListingText])
	}
	return map[string]any{
		"title": listing.Title, "company": listing.Company, "location": listing.Location,
		"requirements": listing.Requirements, "nice_to_have": listing.NiceToHave,
		"responsibilities": listing.Responsibilities, "description": description,
	}
}

func stripForAI(doc cvdoc.Document) cvdoc.Document {
	cv := doc
	cv.Basics.PhotoID = nil
	cv.Layout = cvdoc.Layout{SectionOrder: cv.SectionOrder(), HiddenSections: cv.Layout.HiddenSections, Language: doc.Layout.Language}
	return cv
}

// TailorRequest builds the "tailoring.tailor" request.
func TailorRequest(in TailorInput) ai.Request {
	payload := map[string]any{
		"target_language": in.Language,
		"cv_language":     in.Main.Layout.Language,
		"cv":              stripForAI(in.Main),
		"listing":         listingPayload(in.Listing),
	}
	system := TailorInstructions
	if in.TargetPages > 0 {
		payload["target_pages"] = in.TargetPages
		system += lengthGuidance(in.TargetPages)
	}
	data, _ := json.Marshal(payload) // maps, strings and the CV document always encode
	return ai.Request{Task: TaskTailor, System: system, Input: string(data), Schema: TailorSchema, MaxOutputTokens: tailorMaxOutputTokens}
}

// CondenseRequest asks the AI to shorten an over-length tailored draft so it fits within
// in.TargetPages printed pages. The full main CV ("cv") is included alongside "current_draft" so
// every item id, fixed field and metric stays verifiable against the main CV.
func CondenseRequest(in TailorInput, current cvdoc.Document, currentPages int) ai.Request {
	payload := map[string]any{
		"target_language": in.Language,
		"cv_language":     in.Main.Layout.Language,
		"target_pages":    in.TargetPages,
		"current_pages":   currentPages,
		"cv":              stripForAI(in.Main),
		"current_draft":   stripForAI(current),
		"listing":         listingPayload(in.Listing),
	}
	system := TailorInstructions + fmt.Sprintf(
		"\n\nCondensation required: The previous tailored draft (\"current_draft\") rendered to %d printed pages, "+
			"which exceeds the %d-page limit. Produce a decisively shorter tailored CV using ONLY items and facts from "+
			"\"cv\" so the PDF fits within %d printed page(s):\n"+
			"- Drop older or lower-relevance roles, projects, awards, publications, volunteer entries, interests, or whole sections (hidden_sections).\n"+
			"- Keep only the 2-3 strongest bullets per kept role and tighten verbose phrasing without dropping key numbers or inventing any fact.\n"+
			"- Keep the summary to 2-3 crisp sentences.\n"+
			"- All honesty rules (1-7) apply against \"cv\".",
		currentPages, in.TargetPages, in.TargetPages,
	)
	data, _ := json.Marshal(payload)
	return ai.Request{Task: TaskTailor, System: system, Input: string(data), Schema: TailorSchema, MaxOutputTokens: tailorMaxOutputTokens}
}

// TailorOutput is the "tailoring.tailor" answer.
type TailorOutput struct {
	Headline       *string            `json:"headline"`
	Summary        *string            `json:"summary"`
	SectionOrder   []string           `json:"section_order"`
	HiddenSections []string           `json:"hidden_sections"`
	Work           []workOut          `json:"work"`
	Education      []educationOut     `json:"education"`
	Skills         []skillOut         `json:"skills"`
	Projects       []projectOut       `json:"projects"`
	Certifications []certificationOut `json:"certifications"`
	Languages      []languageOut      `json:"languages"`
	Awards         []awardOut         `json:"awards"`
	Publications   []publicationOut   `json:"publications"`
	Volunteer      []volunteerOut     `json:"volunteer"`
	Interests      []interestOut      `json:"interests"`
	CustomSections []customSectionOut `json:"custom_sections"`
	Match          MatchOut           `json:"match"`
}

type workOut struct {
	ID             string   `json:"id"`
	Company        string   `json:"company"`
	Position       string   `json:"position"`
	Location       string   `json:"location"`
	EmploymentType string   `json:"employment_type"`
	StartDate      string   `json:"start_date"`
	EndDate        string   `json:"end_date"`
	URL            string   `json:"url"`
	Summary        string   `json:"summary"`
	Highlights     []string `json:"highlights"`
	Keywords       []string `json:"keywords"`
}

type educationOut struct {
	ID          string   `json:"id"`
	Institution string   `json:"institution"`
	Area        string   `json:"area"`
	StudyType   string   `json:"study_type"`
	StartDate   string   `json:"start_date"`
	EndDate     string   `json:"end_date"`
	Score       string   `json:"score"`
	Courses     []string `json:"courses"`
	Highlights  []string `json:"highlights"`
}

type skillOut struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Level    string   `json:"level"`
	Category string   `json:"category"`
	Keywords []string `json:"keywords"`
}

type projectOut struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Highlights  []string `json:"highlights"`
	Keywords    []string `json:"keywords"`
	URL         string   `json:"url"`
	StartDate   string   `json:"start_date"`
	EndDate     string   `json:"end_date"`
}

type certificationOut struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Issuer string `json:"issuer"`
	Date   string `json:"date"`
	URL    string `json:"url"`
}

type languageOut struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Fluency  string `json:"fluency"`
}

type awardOut struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Awarder string `json:"awarder"`
	Date    string `json:"date"`
	Summary string `json:"summary"`
}

type publicationOut struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Publisher   string `json:"publisher"`
	ReleaseDate string `json:"release_date"`
	URL         string `json:"url"`
	Summary     string `json:"summary"`
}

type volunteerOut struct {
	ID           string   `json:"id"`
	Organization string   `json:"organization"`
	Position     string   `json:"position"`
	StartDate    string   `json:"start_date"`
	EndDate      string   `json:"end_date"`
	Summary      string   `json:"summary"`
	Highlights   []string `json:"highlights"`
}

type interestOut struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Keywords []string `json:"keywords"`
}

type customSectionOut struct {
	ID    string          `json:"id"`
	Title string          `json:"title"`
	Items []customItemOut `json:"items"`
}

type customItemOut struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Subtitle    string   `json:"subtitle"`
	Date        string   `json:"date"`
	Description string   `json:"description"`
	Highlights  []string `json:"highlights"`
}

// MatchOut is the match analysis as the AI gave it.
type MatchOut struct {
	Score               int           `json:"score"`
	MatchedKeywords     []string      `json:"matched_keywords"`
	MissingKeywords     []string      `json:"missing_keywords"`
	RequirementCoverage []CoverageOut `json:"requirement_coverage"`
	Notes               []string      `json:"notes"`
}

// CoverageOut is one requirement's coverage as the AI gave it.
type CoverageOut struct {
	Requirement     string   `json:"requirement"`
	Covered         bool     `json:"covered"`
	EvidenceItemIDs []string `json:"evidence_item_ids"`
}

// MatchAnalysis is the answer's match analysis as a domain value (ids that do not parse are left out;
// domain.SanitiseMatch checks the rest).
func (o TailorOutput) MatchAnalysis() domain.Match {
	m := domain.Match{Score: o.Match.Score, MatchedKeywords: o.Match.MatchedKeywords, MissingKeywords: o.Match.MissingKeywords,
		Notes: o.Match.Notes, RequirementCoverage: make([]domain.Coverage, 0, len(o.Match.RequirementCoverage))}
	for _, c := range o.Match.RequirementCoverage {
		cov := domain.Coverage{Requirement: c.Requirement, Covered: c.Covered, EvidenceItemIDs: []uuid.UUID{}}
		for _, s := range c.EvidenceItemIDs {
			if id, err := uuid.Parse(strings.TrimSpace(s)); err == nil {
				cov.EvidenceItemIDs = append(cov.EvidenceItemIDs, id)
			} else {
				cov.EvidenceItemIDs = append(cov.EvidenceItemIDs, uuid.Nil)
			}
		}
		m.RequirementCoverage = append(m.RequirementCoverage, cov)
	}
	return m
}

func parseID(s string) uuid.UUID {
	id, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		return uuid.Nil
	}
	return id
}

func list(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

// Draft is the tailored CV the answer proposes, before the honesty check: the main CV's basics
// (with the answer's headline and summary), the answer's items in its order, and layout (the
// answer's section order and hidden sections over it). An id that does not parse becomes the nil
// id, which the check refuses as an unknown item.
func (o TailorOutput) Draft(main cvdoc.Document, layout cvdoc.Layout) cvdoc.Document {
	d := cvdoc.Document{SchemaVersion: cvdoc.SchemaVersion, Basics: main.Basics, Labels: main.Labels}
	if o.Headline != nil {
		d.Basics.Headline = *o.Headline
	}
	if o.Summary != nil {
		d.Basics.Summary = *o.Summary
	}
	for _, w := range o.Work {
		d.Work = append(d.Work, cvdoc.WorkItem{ID: parseID(w.ID), Company: w.Company, Position: w.Position, Location: w.Location,
			EmploymentType: w.EmploymentType, StartDate: w.StartDate, EndDate: w.EndDate, URL: w.URL,
			Summary: w.Summary, Highlights: list(w.Highlights), Keywords: list(w.Keywords)})
	}
	for _, e := range o.Education {
		d.Education = append(d.Education, cvdoc.EducationItem{ID: parseID(e.ID), Institution: e.Institution, Area: e.Area,
			StudyType: e.StudyType, StartDate: e.StartDate, EndDate: e.EndDate, Score: e.Score,
			Courses: list(e.Courses), Highlights: list(e.Highlights)})
	}
	for _, s := range o.Skills {
		d.Skills = append(d.Skills, cvdoc.SkillItem{ID: parseID(s.ID), Name: s.Name, Level: s.Level, Category: s.Category,
			Keywords: list(s.Keywords)})
	}
	for _, p := range o.Projects {
		d.Projects = append(d.Projects, cvdoc.ProjectItem{ID: parseID(p.ID), Name: p.Name, Description: p.Description,
			Highlights: list(p.Highlights), Keywords: list(p.Keywords), URL: p.URL, StartDate: p.StartDate, EndDate: p.EndDate})
	}
	for _, c := range o.Certifications {
		d.Certifications = append(d.Certifications, cvdoc.CertificationItem{ID: parseID(c.ID), Name: c.Name, Issuer: c.Issuer,
			Date: c.Date, URL: c.URL})
	}
	for _, l := range o.Languages {
		d.Languages = append(d.Languages, cvdoc.LanguageItem{ID: parseID(l.ID), Language: l.Language, Fluency: cvdoc.Fluency(l.Fluency)})
	}
	for _, a := range o.Awards {
		d.Awards = append(d.Awards, cvdoc.AwardItem{ID: parseID(a.ID), Title: a.Title, Awarder: a.Awarder, Date: a.Date,
			Summary: a.Summary})
	}
	for _, p := range o.Publications {
		d.Publications = append(d.Publications, cvdoc.PublicationItem{ID: parseID(p.ID), Name: p.Name, Publisher: p.Publisher,
			ReleaseDate: p.ReleaseDate, URL: p.URL, Summary: p.Summary})
	}
	for _, v := range o.Volunteer {
		d.Volunteer = append(d.Volunteer, cvdoc.VolunteerItem{ID: parseID(v.ID), Organization: v.Organization, Position: v.Position,
			StartDate: v.StartDate, EndDate: v.EndDate, Summary: v.Summary, Highlights: list(v.Highlights)})
	}
	for _, i := range o.Interests {
		d.Interests = append(d.Interests, cvdoc.InterestItem{ID: parseID(i.ID), Name: i.Name, Keywords: list(i.Keywords)})
	}
	for _, s := range o.CustomSections {
		section := cvdoc.CustomSection{ID: parseID(s.ID), Title: s.Title, Items: []cvdoc.CustomItem{}}
		for _, it := range s.Items {
			section.Items = append(section.Items, cvdoc.CustomItem{ID: parseID(it.ID), Title: it.Title, Subtitle: it.Subtitle,
				Date: it.Date, Description: it.Description, Highlights: list(it.Highlights)})
		}
		d.CustomSections = append(d.CustomSections, section)
	}
	d.Layout = layout
	if len(o.SectionOrder) > 0 {
		d.Layout.SectionOrder = sectionKeys(o.SectionOrder)
	}
	d.Layout.HiddenSections = sectionKeys(o.HiddenSections)
	d.Normalise()
	return d
}

func sectionKeys(in []string) []cvdoc.SectionKey {
	out := make([]cvdoc.SectionKey, 0, len(in))
	for _, k := range in {
		out = append(out, cvdoc.SectionKey(strings.TrimSpace(k)))
	}
	return out
}

// LayoutFor is the tailored CV's layout before the answer's section order: the main CV's
// (accent, page, type size, photo), with the tailoring's template and language.
func LayoutFor(main cvdoc.Document, template cvdoc.TemplateID, language string) cvdoc.Layout {
	l := main.Layout
	l.SectionOrder = main.SectionOrder()
	l.HiddenSections = append([]cvdoc.SectionKey{}, main.Layout.HiddenSections...)
	if template.Valid() {
		l.TemplateID = template
	}
	if language != "" {
		l.Language = language
	}
	return l
}
