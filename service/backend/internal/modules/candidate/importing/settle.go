package importing

import (
	"strconv"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// settle makes sure a built draft passes cvdoc.Validate, the rules every save applies, so applying
// it never fails on the import's account: an item that still breaks a rule is left out (flagged).
// The builder keeps to the rules already; this is the guard behind it. A missing name stays: the
// apply keeps the main CV's name then (the error names it otherwise).
func (b *builder) settle(doc *cvdoc.Document) {
	for range 5 {
		errs := cvdoc.Validate(doc, "")
		drops := map[string]map[int]bool{}
		for _, e := range errs {
			parts := strings.Split(strings.TrimPrefix(e.Field, "/"), "/")
			if len(parts) < 2 {
				continue
			}
			index := parts[1]
			if parts[0] == "basics" {
				// "/basics/profiles/<i>/…": the only list of the basics.
				if len(parts) < 3 || parts[1] != "profiles" {
					continue
				}
				index = parts[2]
			}
			i, err := strconv.Atoi(index)
			if err != nil {
				continue
			}
			if drops[parts[0]] == nil {
				drops[parts[0]] = map[int]bool{}
			}
			drops[parts[0]][i] = true
		}
		if len(drops) == 0 {
			return
		}
		for section, indexes := range drops {
			b.dropItems(doc, section, indexes)
		}
		doc.Normalise()
	}
}

// dropItems leaves out the items of a section at the given indexes, each flagged.
func (b *builder) dropItems(doc *cvdoc.Document, section string, indexes map[int]bool) {
	flag := func(label string) { b.drop(domain.FlagInvalidValue, "/"+section, label) }
	switch section {
	case "work":
		doc.Work = without(doc.Work, indexes, func(w cvdoc.WorkItem) { flag(w.Position + " — " + w.Company) })
	case "education":
		doc.Education = without(doc.Education, indexes, func(e cvdoc.EducationItem) { flag(e.Institution) })
	case "skills":
		doc.Skills = without(doc.Skills, indexes, func(s cvdoc.SkillItem) { flag(s.Name) })
	case "projects":
		doc.Projects = without(doc.Projects, indexes, func(p cvdoc.ProjectItem) { flag(p.Name) })
	case "certifications":
		doc.Certifications = without(doc.Certifications, indexes, func(c cvdoc.CertificationItem) { flag(c.Name) })
	case "languages":
		doc.Languages = without(doc.Languages, indexes, func(l cvdoc.LanguageItem) { flag(l.Language) })
	case "awards":
		doc.Awards = without(doc.Awards, indexes, func(a cvdoc.AwardItem) { flag(a.Title) })
	case "publications":
		doc.Publications = without(doc.Publications, indexes, func(p cvdoc.PublicationItem) { flag(p.Name) })
	case "volunteer":
		doc.Volunteer = without(doc.Volunteer, indexes, func(v cvdoc.VolunteerItem) { flag(v.Organization) })
	case "interests":
		doc.Interests = without(doc.Interests, indexes, func(in cvdoc.InterestItem) { flag(in.Name) })
	case "basics":
		doc.Basics.Profiles = without(doc.Basics.Profiles, indexes, func(p cvdoc.Profile) { flag(p.URL) })
	}
}

func without[T any](items []T, indexes map[int]bool, dropped func(T)) []T {
	out := make([]T, 0, len(items))
	for i, it := range items {
		if indexes[i] {
			dropped(it)
			continue
		}
		out = append(out, it)
	}
	return out
}
