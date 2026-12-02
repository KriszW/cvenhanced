package importing

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// A fictional profile as the extension sends it: grouped positions (two at one company), a
// current one, dates as the extension normalised them and as a page writes them in en/hu/de.
func exampleProfile() Profile {
	return Profile{
		URL:      "https://www.linkedin.com/in/alex-example/",
		Name:     "Alex Example",
		Headline: "Backend engineer · Go, PostgreSQL",
		Location: "Budapest, Budapest, Hungary",
		About:    "I build calm, well-tested services.\nMostly in Go.",
		Experience: []ProfilePosition{
			{Company: "Northwind Analytics", Title: "Senior Backend Engineer", Location: "Budapest, Hungary", EmploymentType: "Full-time",
				Start: "2023-02", Lines: []string{"• Led the move of the billing service to Go.", "- Cut the nightly batch from 40 to 9 minutes."}},
			{Company: "Northwind Analytics", Title: "Backend Engineer", EmploymentType: "Full-time", Start: "2020-09", End: "2023-01"},
			{Company: "Example Payments Kft.", Title: "Software Developer", EmploymentType: "Teljes munkaidős", Start: "2018. márc.", End: "2020. aug."},
			{Company: "Beispiel Daten GmbH", Title: "Werkstudent", EmploymentType: "Teilzeit", Start: "Okt. 2016", End: "Feb. 2018"},
		},
		Education: []ProfileEducation{
			{School: "Example University of Technology", Degree: "MSc", Field: "Computer Science", Start: "2014", End: "2016", Grade: "Excellent"},
		},
		Skills:         []string{"Go", "PostgreSQL", "Kubernetes"},
		Certifications: []ProfileCertification{{Name: "Example Cloud Architect", Issuer: "Example Cloud", Issued: "2022-05", URL: "https://example.com/c/1"}},
		Languages: []ProfileLanguage{
			{Language: "Hungarian", Proficiency: "Native or bilingual proficiency"},
			{Language: "English", Proficiency: "Full professional proficiency"},
		},
		Projects: []ProfileProject{{Name: "Open data portal", Start: "2021-01", End: "2021-06", URL: "https://example.com/portal",
			Lines: []string{"Published the city's open data."}}},
		Sections: []string{"intro", "about", "experience", "education", "skills", "certifications", "languages", "projects"},
	}
}

func flagAt(flags []domain.Flag, code domain.FlagCode, action, path string) bool {
	return slices.ContainsFunc(flags, func(f domain.Flag) bool { return f.Code == code && f.Action == action && f.Path == path })
}

func TestFromProfileMapsEverySection(t *testing.T) {
	doc, flags, err := FromProfile(exampleProfile(), newID)
	if err != nil {
		t.Fatal(err)
	}
	if errs := cvdoc.Validate(&doc, ""); len(errs) > 0 {
		t.Fatalf("draft invalid: %+v", errs)
	}
	b := doc.Basics
	if b.Name != "Alex Example" || b.Headline != "Backend engineer · Go, PostgreSQL" || b.Summary != "I build calm, well-tested services.\nMostly in Go." ||
		b.Location.City != "Budapest" || b.Location.Region != "" || b.Location.CountryCode != "HU" {
		t.Errorf("basics %+v", b)
	}
	if len(b.Profiles) != 1 || b.Profiles[0] != (cvdoc.Profile{Network: "LinkedIn", Username: "alex-example", URL: "https://www.linkedin.com/in/alex-example/"}) {
		t.Errorf("profiles %+v", b.Profiles)
	}
	type work struct{ company, position, start, end, employment string }
	var got []work
	for _, w := range doc.Work {
		got = append(got, work{w.Company, w.Position, w.StartDate, w.EndDate, w.EmploymentType})
	}
	want := []work{
		{"Northwind Analytics", "Senior Backend Engineer", "2023-02", "", "full_time"},
		{"Northwind Analytics", "Backend Engineer", "2020-09", "2023-01", "full_time"},
		{"Example Payments Kft.", "Software Developer", "2018-03", "2020-08", "full_time"},
		{"Beispiel Daten GmbH", "Werkstudent", "2016-10", "2018-02", "part_time"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("work\n got %+v\nwant %+v", got, want)
	}
	if h := doc.Work[0].Highlights; !slices.Equal(h, []string{"Led the move of the billing service to Go.", "Cut the nightly batch from 40 to 9 minutes."}) {
		t.Errorf("highlights (bullet signs stripped) %q", h)
	}
	if doc.Work[0].Location != "Budapest, Hungary" {
		t.Errorf("work location %q", doc.Work[0].Location)
	}
	e := doc.Education[0]
	if e.Institution != "Example University of Technology" || e.StudyType != "MSc" || e.Area != "Computer Science" || e.Score != "Excellent" ||
		e.StartDate != "2014-01" || e.EndDate != "2016-01" {
		t.Errorf("education %+v", e)
	}
	// A year alone is January of it, kept to check.
	if !flagAt(flags, domain.FlagDateMonthUnverified, domain.ActionKept, "/education/0/start_date") {
		t.Errorf("flags %+v", flags)
	}
	if len(doc.Skills) != 1 || doc.Skills[0].Name != "Skills" || !slices.Equal(doc.Skills[0].Keywords, []string{"Go", "PostgreSQL", "Kubernetes"}) {
		t.Errorf("skills %+v", doc.Skills)
	}
	if c := doc.Certifications[0]; c.Name != "Example Cloud Architect" || c.Issuer != "Example Cloud" || c.Date != "2022-05" || c.URL != "https://example.com/c/1" {
		t.Errorf("certifications %+v", doc.Certifications)
	}
	if len(doc.Languages) != 2 || doc.Languages[0].Fluency != cvdoc.FluencyNative || doc.Languages[1].Fluency != cvdoc.FluencyC1 {
		t.Errorf("languages %+v", doc.Languages)
	}
	if !flagAt(flags, domain.FlagLevelMapped, domain.ActionKept, "/languages/1/fluency") {
		t.Errorf("level not flagged %+v", flags)
	}
	if p := doc.Projects[0]; p.Name != "Open data portal" || p.StartDate != "2021-01" || p.EndDate != "2021-06" ||
		!slices.Equal(p.Highlights, []string{"Published the city's open data."}) {
		t.Errorf("projects %+v", doc.Projects)
	}
	ids := map[string]bool{}
	for _, w := range doc.Work {
		if ids[w.ID.String()] {
			t.Error("ids repeat")
		}
		ids[w.ID.String()] = true
	}
}

func TestProfileDates(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"2021-03", "2021-03"},
		{"2021", "2021"},
		{"2021-03-15", "2021-03-15"},
		{"Mar 2021", "2021-03"},
		{"March 2021", "2021-03"},
		{"Sept 2019", "2019-09"},
		{"2021. márc.", "2021-03"},
		{"2019. szept.", "2019-09"},
		{"2020. máj.", "2020-05"},
		{"2018 jún.", "2018-06"},
		{"März 2021", "2021-03"},
		{"Mai 2020", "2020-05"},
		{"Okt. 2016", "2016-10"},
		{"Dez. 2015", "2015-12"},
		{"Jänner 2014", "2014-01"},
		{"03/2021", "2021-03"},
		{"  ", ""},
		// Not dates: returned as written, so the builder flags them.
		{"Spring 2021", "Spring 2021"},
		{"2019 2020", "2019 2020"},
		{"Jan Feb 2020", "Jan Feb 2020"},
		{"soon", "soon"},
	}
	for _, tt := range tests {
		if got := profileDate(tt.in); got != tt.want {
			t.Errorf("profileDate(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	for _, present := range []string{"Present", "present", "Jelenleg", "jelenleg", "Heute", "heute", "bis heute", "Now", ""} {
		if got := profileEnd(present); got != "" {
			t.Errorf("profileEnd(%q) = %q, want none (the current position)", present, got)
		}
	}
	if got := profileEnd("Feb. 2018"); got != "2018-02" {
		t.Errorf("profileEnd = %q", got)
	}
}

func TestFromProfileFlagsWhatItCannotRead(t *testing.T) {
	p := Profile{
		URL:  "https://www.linkedin.com/in/alex-example/",
		Name: "Alex Example",
		Experience: []ProfilePosition{
			{Company: "Northwind Analytics", Title: "Engineer", Start: "Spring 2021"},
			{Company: "Example Shop", Title: "Owner", EmploymentType: "Self-employed", Start: "2019-01", End: "2018-06"},
		},
		Languages: []ProfileLanguage{
			{Language: "German", Proficiency: "Verhandlungssicher"},
			{Language: "Hungarian", Proficiency: "Anyanyelvi vagy kétnyelvű szint"},
			{Language: "French", Proficiency: "Grundkenntnisse"},
			{Language: "Italian", Proficiency: "Szakmai munkavégzéshez elegendő"},
			{Language: "Spanish", Proficiency: "Korlátozott munkavégzéshez elegendő"},
			{Language: "Dutch", Proficiency: "Fließend"},
			{Language: "Klingon", Proficiency: "a little"},
			{Language: "Latin"},
		},
		Skills: manySkills(55),
	}
	doc, flags, err := FromProfile(p, newID)
	if err != nil {
		t.Fatal(err)
	}
	if errs := cvdoc.Validate(&doc, ""); len(errs) > 0 {
		t.Fatalf("draft invalid: %+v", errs)
	}
	// A start that cannot be read leaves the position out; an end before the start is dropped.
	if len(doc.Work) != 1 || doc.Work[0].Company != "Example Shop" || doc.Work[0].EndDate != "" || doc.Work[0].EmploymentType != "" {
		t.Fatalf("work %+v", doc.Work)
	}
	if !slices.ContainsFunc(flags, func(f domain.Flag) bool {
		return f.Code == domain.FlagInvalidValue && f.Action == domain.ActionDropped && f.Path == "/work" && strings.Contains(f.Value, "Spring 2021")
	}) {
		t.Errorf("unreadable start not flagged: %+v", flags)
	}
	if !flagAt(flags, domain.FlagInvalidValue, domain.ActionDropped, "/work/0/end_date") ||
		!flagAt(flags, domain.FlagNotImported, domain.ActionDropped, "/work/0/employment_type") {
		t.Errorf("flags %+v", flags)
	}
	levels := map[string]cvdoc.Fluency{}
	for _, l := range doc.Languages {
		levels[l.Language] = l.Fluency
	}
	want := map[string]cvdoc.Fluency{"German": cvdoc.FluencyC1, "Hungarian": cvdoc.FluencyNative, "French": cvdoc.FluencyA2,
		"Italian": cvdoc.FluencyB2, "Spanish": cvdoc.FluencyB1, "Dutch": cvdoc.FluencyB2}
	if len(levels) != len(want) {
		t.Errorf("languages %+v", levels)
	}
	for language, level := range want {
		if levels[language] != level {
			t.Errorf("%s: %q, want %q", language, levels[language], level)
		}
	}
	for _, value := range []string{"Klingon (a little)", "Latin ()"} {
		if !slices.ContainsFunc(flags, func(f domain.Flag) bool {
			return f.Code == domain.FlagInvalidValue && f.Path == "/languages" && f.Value == value
		}) {
			t.Errorf("language %q not flagged: %+v", value, flags)
		}
	}
	// One skill group holds the CV's maximum of keywords; the rest are flagged.
	if len(doc.Skills) != 1 || len(doc.Skills[0].Keywords) != cvdoc.MaxKeywords {
		t.Errorf("skills %+v", doc.Skills)
	}
	if n := countFlags(flags, domain.FlagLimitExceeded, "/skills/0/keywords"); n != 5 {
		t.Errorf("%d limit flags", n)
	}
}

func manySkills(n int) []string {
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, "Skill "+strings.Repeat("a", i%5+1)+string(rune('A'+i%26))+string(rune('a'+i/26)))
	}
	return out
}

func countFlags(flags []domain.Flag, code domain.FlagCode, path string) int {
	n := 0
	for _, f := range flags {
		if f.Code == code && f.Path == path {
			n++
		}
	}
	return n
}

func TestProfileEmploymentTypes(t *testing.T) {
	tests := map[string]string{
		"Full-time": "full_time", "Teljes munkaidő": "full_time", "Vollzeit": "full_time",
		"Part-time": "part_time", "Részmunkaidős": "part_time", "Teilzeit": "part_time",
		"Freelance": "freelance", "Szabadúszó": "freelance", "Freiberuflich": "freelance",
		"Internship": "internship", "Gyakornoki": "internship", "Praktikum": "internship",
		"Contract": "contract", "Apprenticeship": "apprenticeship", "Ausbildung": "apprenticeship", "Befristet": "temporary",
	}
	for words, want := range tests {
		if got, ok := employmentFromWords(words); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", words, got, ok, want)
		}
	}
	for _, words := range []string{"Self-employed", "Önálló vállalkozó", "Selbstständig", "Seasonal"} {
		if got, ok := employmentFromWords(words); ok {
			t.Errorf("%q mapped to %q", words, got)
		}
	}
}

func TestProfileLocation(t *testing.T) {
	tests := []struct {
		in   string
		want rawLocation
	}{
		{"Budapest, Hungary", rawLocation{City: "Budapest", CountryCode: "HU"}},
		{"Szeged, Csongrád, Magyarország", rawLocation{City: "Szeged", Region: "Csongrád", CountryCode: "HU"}},
		{"München, Bayern, Deutschland", rawLocation{City: "München", Region: "Bayern", CountryCode: "DE"}},
		{"Vienna, Austria", rawLocation{City: "Vienna", CountryCode: "AT"}},
		{"Hungary", rawLocation{CountryCode: "HU"}},
		{"Greater Budapest Metropolitan Area", rawLocation{City: "Greater Budapest Metropolitan Area"}},
		{"Debrecen, Hajdú-Bihar", rawLocation{City: "Debrecen", Region: "Hajdú-Bihar"}},
		{"", rawLocation{}},
	}
	for _, tt := range tests {
		if got := profileLocation(tt.in); got != tt.want {
			t.Errorf("profileLocation(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

func TestFromProfileWithNothingToImport(t *testing.T) {
	_, _, err := FromProfile(Profile{URL: "https://www.linkedin.com/in/alex-example/", Sections: []string{"skills"}}, newID)
	if !errors.Is(err, ErrProfileEmpty) {
		t.Errorf("err %v", err)
	}
	// Entries that are all left out leave nothing either.
	_, _, err = FromProfile(Profile{URL: "https://www.linkedin.com/in/alex-example/",
		Experience: []ProfilePosition{{Company: "Northwind Analytics", Title: "Engineer", Start: "someday"}}}, newID)
	if !errors.Is(err, ErrProfileEmpty) {
		t.Errorf("err %v", err)
	}
}

func TestProfileFileName(t *testing.T) {
	if got := ProfileFileName("https://www.linkedin.com/in/alex-example/"); got != "www.linkedin.com/in/alex-example" {
		t.Errorf("%q", got)
	}
	if got := profileHandle("https://www.linkedin.com/in/alex-example/"); got != "alex-example" {
		t.Errorf("handle %q", got)
	}
	if got := profileHandle("https://www.linkedin.com/company/x/"); got != "" {
		t.Errorf("handle %q", got)
	}
}
