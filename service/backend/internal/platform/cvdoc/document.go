// Package cvdoc is the one CV document type of CVEnhanced (D-04) and its renderers (D-22): the
// main CV and, later, every tailored CV are a Document. The contract's schema `CvDocument` is
// this type (oapi-codegen's x-go-type), so the API, the store and the renderers share it.
//
//   - document.go, normalise.go, validate.go: the shape, its clean-up and its rules
//   - sample.go: the committed fictional sample (D-24)
//   - render.go, templates/, fonts/, palette.go, messages/, dates.go: self-contained HTML for the
//     three templates (D-08), which is also the web preview
//   - pdf.go: the PDF through Gotenberg's Chromium route; docx.go: the DOCX, written here
package cvdoc

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// SchemaVersion is the version of the shape a Document has.
const SchemaVersion = 1

// Document is a whole CV. Every list item has a stable id, so a tailored CV can select, reorder
// and rephrase items by id and the backend can check it added nothing (D-09). Empty strings and
// absent optional fields mean "not given".
type Document struct {
	SchemaVersion  int                 `json:"schema_version"`
	Basics         Basics              `json:"basics"`
	Work           []WorkItem          `json:"work"`
	Education      []EducationItem     `json:"education"`
	Skills         []SkillItem         `json:"skills"`
	Projects       []ProjectItem       `json:"projects"`
	Certifications []CertificationItem `json:"certifications"`
	Languages      []LanguageItem      `json:"languages"`
	Awards         []AwardItem         `json:"awards"`
	Publications   []PublicationItem   `json:"publications"`
	Volunteer      []VolunteerItem     `json:"volunteer"`
	Interests      []InterestItem      `json:"interests"`
	CustomSections []CustomSection     `json:"custom_sections"`
	Layout         Layout              `json:"layout"`
	// Labels replace built-in headings (e.g. for a language without message files).
	Labels *Labels `json:"labels,omitempty"`
}

// Clone returns a deep copy of d that shares no slice, map or pointer with it, so the copy may be
// changed (normalised, for example) while d is read elsewhere. A Document handed over by another
// module (contracts.Candidate) may share its memory with other callers: clone it before changing
// it. The copy goes through the document's JSON form, which is exactly what is stored.
func (d Document) Clone() Document {
	data, err := json.Marshal(d)
	if err != nil {
		panic(fmt.Sprintf("cvdoc: a document cannot be encoded: %v", err)) // only strings, numbers, ids and lists
	}
	var c Document
	if err := json.Unmarshal(data, &c); err != nil {
		panic(fmt.Sprintf("cvdoc: a document's own encoding cannot be decoded: %v", err))
	}
	return c
}

// Basics is who the CV is about.
type Basics struct {
	Name     string     `json:"name"`
	Headline string     `json:"headline"`
	Email    string     `json:"email"`
	Phone    string     `json:"phone"`
	Location Location   `json:"location"`
	Website  string     `json:"website,omitempty"`
	Profiles []Profile  `json:"profiles"`
	Summary  string     `json:"summary"`
	PhotoID  *uuid.UUID `json:"photo_id,omitempty"`
}

// Location is where the person lives; every part is optional.
type Location struct {
	Address     string `json:"address,omitempty"`
	PostalCode  string `json:"postal_code,omitempty"`
	City        string `json:"city,omitempty"`
	Region      string `json:"region,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
}

// Profile is an online profile (a code host, a portfolio, …).
type Profile struct {
	Network  string `json:"network"`
	Username string `json:"username,omitempty"`
	URL      string `json:"url"`
}

// WorkItem is a job; without EndDate it is the current one.
type WorkItem struct {
	ID             uuid.UUID `json:"id"`
	Company        string    `json:"company"`
	Position       string    `json:"position"`
	Location       string    `json:"location,omitempty"`
	EmploymentType string    `json:"employment_type,omitempty"`
	StartDate      string    `json:"start_date"`
	EndDate        string    `json:"end_date,omitempty"`
	Summary        string    `json:"summary,omitempty"`
	Highlights     []string  `json:"highlights"`
	Keywords       []string  `json:"keywords"`
	URL            string    `json:"url,omitempty"`
}

// EducationItem is a school or a course of study.
type EducationItem struct {
	ID          uuid.UUID `json:"id"`
	Institution string    `json:"institution"`
	Area        string    `json:"area,omitempty"`
	StudyType   string    `json:"study_type,omitempty"`
	StartDate   string    `json:"start_date,omitempty"`
	EndDate     string    `json:"end_date,omitempty"`
	Score       string    `json:"score,omitempty"`
	Courses     []string  `json:"courses"`
	Highlights  []string  `json:"highlights"`
}

// SkillItem is a skill or a group of skills.
type SkillItem struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Level    string    `json:"level,omitempty"`
	Category string    `json:"category,omitempty"`
	Keywords []string  `json:"keywords"`
}

// ProjectItem is a project.
type ProjectItem struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Highlights  []string  `json:"highlights"`
	Keywords    []string  `json:"keywords"`
	URL         string    `json:"url,omitempty"`
	StartDate   string    `json:"start_date,omitempty"`
	EndDate     string    `json:"end_date,omitempty"`
}

// CertificationItem is a certificate.
type CertificationItem struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Issuer string    `json:"issuer,omitempty"`
	Date   string    `json:"date,omitempty"`
	URL    string    `json:"url,omitempty"`
}

// LanguageItem is a spoken language with its CEFR level or "native".
type LanguageItem struct {
	ID       uuid.UUID `json:"id"`
	Language string    `json:"language"`
	Fluency  Fluency   `json:"fluency"`
}

// AwardItem is an award or honour.
type AwardItem struct {
	ID      uuid.UUID `json:"id"`
	Title   string    `json:"title"`
	Awarder string    `json:"awarder,omitempty"`
	Date    string    `json:"date,omitempty"`
	Summary string    `json:"summary,omitempty"`
}

// PublicationItem is a publication or a talk.
type PublicationItem struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Publisher   string    `json:"publisher,omitempty"`
	ReleaseDate string    `json:"release_date,omitempty"`
	URL         string    `json:"url,omitempty"`
	Summary     string    `json:"summary,omitempty"`
}

// VolunteerItem is volunteer work.
type VolunteerItem struct {
	ID           uuid.UUID `json:"id"`
	Organization string    `json:"organization"`
	Position     string    `json:"position,omitempty"`
	StartDate    string    `json:"start_date,omitempty"`
	EndDate      string    `json:"end_date,omitempty"`
	Summary      string    `json:"summary,omitempty"`
	Highlights   []string  `json:"highlights"`
}

// InterestItem is an interest.
type InterestItem struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Keywords []string  `json:"keywords"`
}

// CustomSection is a section the owner names.
type CustomSection struct {
	ID    uuid.UUID    `json:"id"`
	Title string       `json:"title"`
	Items []CustomItem `json:"items"`
}

// CustomItem is an entry of a custom section. Date is shown as written.
type CustomItem struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Subtitle    string    `json:"subtitle,omitempty"`
	Date        string    `json:"date,omitempty"`
	Description string    `json:"description,omitempty"`
	Highlights  []string  `json:"highlights"`
}

// Layout is how the document is rendered.
type Layout struct {
	TemplateID     TemplateID   `json:"template_id"`
	SectionOrder   []SectionKey `json:"section_order"`
	HiddenSections []SectionKey `json:"hidden_sections"`
	Accent         Accent       `json:"accent"`
	PhotoVisible   bool         `json:"photo_visible"`
	PageSize       PageSize     `json:"page_size"`
	FontScale      FontScale    `json:"font_scale"`
	// Language is the BCP 47 tag of the document's content (one language per CV, D-12).
	Language string `json:"language"`
}

// Labels replace built-in headings and words of the rendered CV.
type Labels struct {
	Summary        string `json:"summary,omitempty"`
	Work           string `json:"work,omitempty"`
	Education      string `json:"education,omitempty"`
	Skills         string `json:"skills,omitempty"`
	Projects       string `json:"projects,omitempty"`
	Certifications string `json:"certifications,omitempty"`
	Languages      string `json:"languages,omitempty"`
	Awards         string `json:"awards,omitempty"`
	Publications   string `json:"publications,omitempty"`
	Volunteer      string `json:"volunteer,omitempty"`
	Interests      string `json:"interests,omitempty"`
	Contact        string `json:"contact,omitempty"`
	Present        string `json:"present,omitempty"`
}

// TemplateID names a template (D-08).
type TemplateID string

// The templates, in display order.
const (
	TemplateATSClassic      TemplateID = "ats_classic"
	TemplateModernTwoColumn TemplateID = "modern_two_column"
	TemplateCompact         TemplateID = "compact"
)

// Templates lists every template in display order.
var Templates = []TemplateID{TemplateATSClassic, TemplateModernTwoColumn, TemplateCompact}

// Valid reports whether t is a known template.
func (t TemplateID) Valid() bool { return slices.Contains(Templates, t) }

// Fluency is a language level: a CEFR level or native.
type Fluency string

// The language levels.
const (
	FluencyA1     Fluency = "A1"
	FluencyA2     Fluency = "A2"
	FluencyB1     Fluency = "B1"
	FluencyB2     Fluency = "B2"
	FluencyC1     Fluency = "C1"
	FluencyC2     Fluency = "C2"
	FluencyNative Fluency = "native"
)

// Fluencies lists every language level, lowest first.
var Fluencies = []Fluency{FluencyA1, FluencyA2, FluencyB1, FluencyB2, FluencyC1, FluencyC2, FluencyNative}

// Valid reports whether f is a known level.
func (f Fluency) Valid() bool { return slices.Contains(Fluencies, f) }

// EmploymentTypes are the values of WorkItem.EmploymentType.
var EmploymentTypes = []string{"full_time", "part_time", "contract", "freelance", "internship", "apprenticeship", "temporary"}

// PageSize is the paper size.
type PageSize string

// The paper sizes.
const (
	PageA4     PageSize = "A4"
	PageLetter PageSize = "Letter"
)

// Valid reports whether p is a known paper size.
func (p PageSize) Valid() bool { return p == PageA4 || p == PageLetter }

// FontScale scales the template's type sizes.
type FontScale string

// The font scales.
const (
	FontSmall  FontScale = "small"
	FontNormal FontScale = "normal"
	FontLarge  FontScale = "large"
)

// Valid reports whether f is a known font scale.
func (f FontScale) Valid() bool { return f == FontSmall || f == FontNormal || f == FontLarge }

// SectionKey names a section: one of the standard keys, or "custom:<id>".
type SectionKey string

// The standard sections, in the default order.
const (
	SectionSummary        SectionKey = "summary"
	SectionWork           SectionKey = "work"
	SectionEducation      SectionKey = "education"
	SectionSkills         SectionKey = "skills"
	SectionProjects       SectionKey = "projects"
	SectionCertifications SectionKey = "certifications"
	SectionLanguages      SectionKey = "languages"
	SectionAwards         SectionKey = "awards"
	SectionPublications   SectionKey = "publications"
	SectionVolunteer      SectionKey = "volunteer"
	SectionInterests      SectionKey = "interests"
)

// StandardSections lists the standard sections in the default order.
var StandardSections = []SectionKey{
	SectionSummary, SectionWork, SectionEducation, SectionSkills, SectionProjects, SectionCertifications,
	SectionLanguages, SectionAwards, SectionPublications, SectionVolunteer, SectionInterests,
}

const customPrefix = "custom:"

// CustomSectionKey is the section key of a custom section.
func CustomSectionKey(id uuid.UUID) SectionKey { return SectionKey(customPrefix + id.String()) }

// CustomID returns the id of a custom section's key; false for a standard key or a malformed one.
func (k SectionKey) CustomID() (uuid.UUID, bool) {
	rest, ok := strings.CutPrefix(string(k), customPrefix)
	if !ok {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(rest)
	return id, err == nil
}

// Standard reports whether k is one of the standard sections.
func (k SectionKey) Standard() bool { return slices.Contains(StandardSections, k) }

// NewID returns a new item id (UUIDv7).
func NewID() uuid.UUID { return uuid.Must(uuid.NewV7()) }
