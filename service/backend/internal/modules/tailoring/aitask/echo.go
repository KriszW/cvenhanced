package aitask

import "github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Echo is the answer that changes nothing: the CV's items as they are, in its order, with an
// empty match analysis (score 70). Tests and the browser tests' fixtures start from it.
func Echo(d cvdoc.Document) TailorOutput {
	o := TailorOutput{SectionOrder: []string{}, HiddenSections: []string{}, Match: MatchOut{Score: 70, MatchedKeywords: []string{}, MissingKeywords: []string{},
		RequirementCoverage: []CoverageOut{}, Notes: []string{}}}
	for _, k := range d.SectionOrder() {
		o.SectionOrder = append(o.SectionOrder, string(k))
	}
	for _, w := range d.Work {
		o.Work = append(o.Work, workOut{ID: w.ID.String(), Company: w.Company, Position: w.Position, Location: w.Location,
			EmploymentType: w.EmploymentType, StartDate: w.StartDate, EndDate: w.EndDate, URL: w.URL,
			Summary: w.Summary, Highlights: w.Highlights, Keywords: w.Keywords})
	}
	for _, e := range d.Education {
		o.Education = append(o.Education, educationOut{ID: e.ID.String(), Institution: e.Institution, Area: e.Area, StudyType: e.StudyType,
			StartDate: e.StartDate, EndDate: e.EndDate, Score: e.Score, Courses: e.Courses, Highlights: e.Highlights})
	}
	for _, s := range d.Skills {
		o.Skills = append(o.Skills, skillOut{ID: s.ID.String(), Name: s.Name, Level: s.Level, Category: s.Category, Keywords: s.Keywords})
	}
	for _, p := range d.Projects {
		o.Projects = append(o.Projects, projectOut{ID: p.ID.String(), Name: p.Name, Description: p.Description, Highlights: p.Highlights,
			Keywords: p.Keywords, URL: p.URL, StartDate: p.StartDate, EndDate: p.EndDate})
	}
	for _, c := range d.Certifications {
		o.Certifications = append(o.Certifications, certificationOut{ID: c.ID.String(), Name: c.Name, Issuer: c.Issuer, Date: c.Date, URL: c.URL})
	}
	for _, l := range d.Languages {
		o.Languages = append(o.Languages, languageOut{ID: l.ID.String(), Language: l.Language, Fluency: string(l.Fluency)})
	}
	for _, a := range d.Awards {
		o.Awards = append(o.Awards, awardOut{ID: a.ID.String(), Title: a.Title, Awarder: a.Awarder, Date: a.Date, Summary: a.Summary})
	}
	for _, p := range d.Publications {
		o.Publications = append(o.Publications, publicationOut{ID: p.ID.String(), Name: p.Name, Publisher: p.Publisher,
			ReleaseDate: p.ReleaseDate, URL: p.URL, Summary: p.Summary})
	}
	for _, v := range d.Volunteer {
		o.Volunteer = append(o.Volunteer, volunteerOut{ID: v.ID.String(), Organization: v.Organization, Position: v.Position,
			StartDate: v.StartDate, EndDate: v.EndDate, Summary: v.Summary, Highlights: v.Highlights})
	}
	for _, i := range d.Interests {
		o.Interests = append(o.Interests, interestOut{ID: i.ID.String(), Name: i.Name, Keywords: i.Keywords})
	}
	for _, s := range d.CustomSections {
		cs := customSectionOut{ID: s.ID.String(), Title: s.Title, Items: []customItemOut{}}
		for _, it := range s.Items {
			cs.Items = append(cs.Items, customItemOut{ID: it.ID.String(), Title: it.Title, Subtitle: it.Subtitle, Date: it.Date,
				Description: it.Description, Highlights: it.Highlights})
		}
		o.CustomSections = append(o.CustomSections, cs)
	}
	return o
}
