package importing

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Applied is what applying a draft did: items of the draft now in the CV, and items a merge left
// out (already there, or no room in the section).
type Applied struct {
	Added   int
	Skipped int
}

// Replace makes the draft the CV's content. The current CV's presentation stays (template, accent,
// page size, text size, photo, section order, labels); the language is the draft's. A draft without
// a name keeps the current name. current is nil while no CV is saved.
func Replace(current *cvdoc.Document, draft cvdoc.Document) (cvdoc.Document, Applied) {
	out := draft
	if current != nil {
		lang := draft.Layout.Language
		out.Layout = current.Layout
		out.Layout.Language = lang
		out.Labels = current.Labels
		out.Basics.PhotoID = current.Basics.PhotoID
		if out.Basics.Name == "" {
			out.Basics.Name = current.Basics.Name
		}
	}
	out.Normalise()
	return out, Applied{Added: countItems(draft)}
}

// Merge adds the draft's items the CV does not have yet, at the end of each section: work by
// company, position and start month; education by institution and area; the others by name
// (title, language, organisation). Empty personal details are filled from the draft and online
// profiles with a new address are added; nothing the CV has is changed. current is nil while no CV
// is saved (then the draft is the whole CV).
func Merge(current *cvdoc.Document, draft cvdoc.Document) (cvdoc.Document, Applied) {
	if current == nil {
		return Replace(nil, draft)
	}
	var out cvdoc.Document
	deepCopyDoc(*current, &out)
	var res Applied
	fillBasics(&out.Basics, draft.Basics)
	out.Work = mergeItems(out.Work, draft.Work, 50, workKey, &res)
	out.Education = mergeItems(out.Education, draft.Education, 30, educationKey, &res)
	out.Skills = mergeItems(out.Skills, draft.Skills, 100, func(s cvdoc.SkillItem) string { return fold(s.Name) }, &res)
	out.Projects = mergeItems(out.Projects, draft.Projects, 50, func(p cvdoc.ProjectItem) string { return fold(p.Name) }, &res)
	out.Certifications = mergeItems(out.Certifications, draft.Certifications, 50, func(c cvdoc.CertificationItem) string { return fold(c.Name) }, &res)
	out.Languages = mergeItems(out.Languages, draft.Languages, 30, func(l cvdoc.LanguageItem) string { return fold(l.Language) }, &res)
	out.Awards = mergeItems(out.Awards, draft.Awards, 50, func(a cvdoc.AwardItem) string { return fold(a.Title) }, &res)
	out.Publications = mergeItems(out.Publications, draft.Publications, 50, func(p cvdoc.PublicationItem) string { return fold(p.Name) }, &res)
	out.Volunteer = mergeItems(out.Volunteer, draft.Volunteer, 30, func(v cvdoc.VolunteerItem) string { return fold(v.Organization) }, &res)
	out.Interests = mergeItems(out.Interests, draft.Interests, 30, func(in cvdoc.InterestItem) string { return fold(in.Name) }, &res)
	out.Normalise()
	return out, res
}

// Duplicates are the ids of the draft's items the CV has already (by the keys of Merge): what a
// merge would leave out.
func Duplicates(current *cvdoc.Document, draft cvdoc.Document) []uuid.UUID {
	out := []uuid.UUID{}
	if current == nil {
		return out
	}
	out = dupIDs(out, current.Work, draft.Work, workKey, func(w cvdoc.WorkItem) uuid.UUID { return w.ID })
	out = dupIDs(out, current.Education, draft.Education, educationKey, func(e cvdoc.EducationItem) uuid.UUID { return e.ID })
	out = dupIDs(out, current.Skills, draft.Skills, func(s cvdoc.SkillItem) string { return fold(s.Name) }, func(s cvdoc.SkillItem) uuid.UUID { return s.ID })
	out = dupIDs(out, current.Projects, draft.Projects, func(p cvdoc.ProjectItem) string { return fold(p.Name) }, func(p cvdoc.ProjectItem) uuid.UUID { return p.ID })
	out = dupIDs(out, current.Certifications, draft.Certifications, func(c cvdoc.CertificationItem) string { return fold(c.Name) }, func(c cvdoc.CertificationItem) uuid.UUID { return c.ID })
	out = dupIDs(out, current.Languages, draft.Languages, func(l cvdoc.LanguageItem) string { return fold(l.Language) }, func(l cvdoc.LanguageItem) uuid.UUID { return l.ID })
	out = dupIDs(out, current.Awards, draft.Awards, func(a cvdoc.AwardItem) string { return fold(a.Title) }, func(a cvdoc.AwardItem) uuid.UUID { return a.ID })
	out = dupIDs(out, current.Publications, draft.Publications, func(p cvdoc.PublicationItem) string { return fold(p.Name) }, func(p cvdoc.PublicationItem) uuid.UUID { return p.ID })
	out = dupIDs(out, current.Volunteer, draft.Volunteer, func(v cvdoc.VolunteerItem) string { return fold(v.Organization) }, func(v cvdoc.VolunteerItem) uuid.UUID { return v.ID })
	out = dupIDs(out, current.Interests, draft.Interests, func(in cvdoc.InterestItem) string { return fold(in.Name) }, func(in cvdoc.InterestItem) uuid.UUID { return in.ID })
	return out
}

func workKey(w cvdoc.WorkItem) string {
	start := w.StartDate
	if len(start) > 7 {
		start = start[:7]
	}
	return fold(w.Company) + "|" + fold(w.Position) + "|" + start
}

func educationKey(e cvdoc.EducationItem) string { return fold(e.Institution) + "|" + fold(e.Area) }

func fold(s string) string { return normalise(s) }

func mergeItems[T any](have, add []T, maxItems int, key func(T) string, res *Applied) []T {
	seen := map[string]bool{}
	for _, it := range have {
		seen[key(it)] = true
	}
	out := append([]T{}, have...)
	for _, it := range add {
		k := key(it)
		if seen[k] || len(out) >= maxItems {
			res.Skipped++
			continue
		}
		seen[k] = true
		out = append(out, it)
		res.Added++
	}
	return out
}

func dupIDs[T any](out []uuid.UUID, have, draft []T, key func(T) string, id func(T) uuid.UUID) []uuid.UUID {
	seen := map[string]bool{}
	for _, it := range have {
		seen[key(it)] = true
	}
	for _, it := range draft {
		if seen[key(it)] {
			out = append(out, id(it))
		}
	}
	return out
}

func fillBasics(b *cvdoc.Basics, from cvdoc.Basics) {
	fill := func(dst *string, src string) {
		if *dst == "" {
			*dst = src
		}
	}
	fill(&b.Name, from.Name)
	fill(&b.Headline, from.Headline)
	fill(&b.Email, from.Email)
	fill(&b.Phone, from.Phone)
	fill(&b.Website, from.Website)
	fill(&b.Summary, from.Summary)
	fill(&b.Location.Address, from.Location.Address)
	fill(&b.Location.PostalCode, from.Location.PostalCode)
	fill(&b.Location.City, from.Location.City)
	fill(&b.Location.Region, from.Location.Region)
	fill(&b.Location.CountryCode, from.Location.CountryCode)
	have := map[string]bool{}
	for _, p := range b.Profiles {
		have[comparableURL(p.URL)] = true
	}
	for _, p := range from.Profiles {
		if len(b.Profiles) >= 10 || have[comparableURL(p.URL)] {
			continue
		}
		have[comparableURL(p.URL)] = true
		b.Profiles = append(b.Profiles, p)
	}
}

func countItems(d cvdoc.Document) int {
	return len(d.Work) + len(d.Education) + len(d.Skills) + len(d.Projects) + len(d.Certifications) + len(d.Languages) +
		len(d.Awards) + len(d.Publications) + len(d.Volunteer) + len(d.Interests)
}

// deepCopyDoc copies a document so the merge never changes the caller's slices.
func deepCopyDoc(from cvdoc.Document, to *cvdoc.Document) {
	*to = from
	to.Basics.Profiles = append([]cvdoc.Profile{}, from.Basics.Profiles...)
	to.Work = append([]cvdoc.WorkItem{}, from.Work...)
	to.Education = append([]cvdoc.EducationItem{}, from.Education...)
	to.Skills = append([]cvdoc.SkillItem{}, from.Skills...)
	to.Projects = append([]cvdoc.ProjectItem{}, from.Projects...)
	to.Certifications = append([]cvdoc.CertificationItem{}, from.Certifications...)
	to.Languages = append([]cvdoc.LanguageItem{}, from.Languages...)
	to.Awards = append([]cvdoc.AwardItem{}, from.Awards...)
	to.Publications = append([]cvdoc.PublicationItem{}, from.Publications...)
	to.Volunteer = append([]cvdoc.VolunteerItem{}, from.Volunteer...)
	to.Interests = append([]cvdoc.InterestItem{}, from.Interests...)
	to.CustomSections = append([]cvdoc.CustomSection{}, from.CustomSections...)
	to.Layout.SectionOrder = append([]cvdoc.SectionKey{}, from.Layout.SectionOrder...)
	to.Layout.HiddenSections = append([]cvdoc.SectionKey{}, from.Layout.HiddenSections...)
}
