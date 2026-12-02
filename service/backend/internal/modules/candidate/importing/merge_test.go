package importing

import (
	"slices"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func draftOf(t *testing.T) cvdoc.Document {
	t.Helper()
	d := cvdoc.Document{SchemaVersion: 1,
		Basics: cvdoc.Basics{Name: "Draft Name", Headline: "Draft headline", Email: "draft@example.com", Phone: "+36 1 555 0000",
			Location: cvdoc.Location{City: "Szeged", CountryCode: "HU"},
			Profiles: []cvdoc.Profile{{Network: "Portfolio", URL: "https://portfolio.example.com/jordan-sample/"}, {Network: "Code", URL: "https://code.example.com/j"}}},
		Work: []cvdoc.WorkItem{
			// The sample's first job, written a little differently: the same by the merge key.
			{ID: newID(), Company: "EXAMPLE PAYMENTS LTD", Position: "Senior backend engineer", StartDate: "2021-03-01", Highlights: []string{}},
			// The same company and position, another start: a second stint.
			{ID: newID(), Company: "Example Payments Ltd.", Position: "Senior Backend Engineer", StartDate: "2014-01", EndDate: "2015-01", Highlights: []string{}},
		},
		Education: []cvdoc.EducationItem{
			{ID: newID(), Institution: "Example University of Technology", Area: "Computer science"},
			{ID: newID(), Institution: "Example University of Technology", Area: "Mathematics"},
		},
		Skills:    []cvdoc.SkillItem{{ID: newID(), Name: "backend"}, {ID: newID(), Name: "Data"}},
		Languages: []cvdoc.LanguageItem{{ID: newID(), Language: "English", Fluency: cvdoc.FluencyC2}, {ID: newID(), Language: "Spanish", Fluency: cvdoc.FluencyA2}},
		Interests: []cvdoc.InterestItem{{ID: newID(), Name: "Chess"}},
	}
	d.Normalise()
	return d
}

func TestMergeAddsOnlyWhatTheCVLacks(t *testing.T) {
	current := cvdoc.Sample()
	current.Basics.Phone = ""
	draft := draftOf(t)
	merged, applied := Merge(&current, draft)
	if errs := cvdoc.Validate(&merged, ""); len(errs) > 0 {
		t.Fatalf("merged invalid: %+v", errs)
	}
	// Added: the second stint, Mathematics, Data, Spanish, Chess. Skipped: the first job, Computer
	// science, backend, English.
	if applied.Added != 5 || applied.Skipped != 4 {
		t.Errorf("applied %+v", applied)
	}
	if len(merged.Work) != 4 || merged.Work[3].StartDate != "2014-01" || len(merged.Education) != 2 || len(merged.Skills) != 4 ||
		len(merged.Languages) != 4 || len(merged.Interests) != 3 {
		t.Errorf("sections %d %d %d %d %d", len(merged.Work), len(merged.Education), len(merged.Skills), len(merged.Languages), len(merged.Interests))
	}
	b := merged.Basics
	if b.Name != "Jordan Sample" || b.Headline != "Senior Backend Engineer" || b.Email != "jordan.sample@example.com" ||
		b.Phone != "+36 1 555 0000" || b.Location.City != "Budapest" {
		t.Errorf("basics: existing details changed or empty one not filled: %+v", b)
	}
	if len(b.Profiles) != 2 || b.Profiles[1].URL != "https://code.example.com/j" {
		t.Errorf("profiles %+v", b.Profiles)
	}
	// Nothing the CV had changed; its layout and custom sections stay.
	if merged.Work[0].ID != current.Work[0].ID || merged.Work[0].Company != current.Work[0].Company || len(merged.Work[0].Highlights) != 3 {
		t.Error("an existing job changed")
	}
	if merged.Layout.SectionOrder[0] != current.Layout.SectionOrder[0] || len(merged.CustomSections) != 1 {
		t.Errorf("layout %+v", merged.Layout)
	}
	if len(current.Work) != 3 {
		t.Error("the merge changed the caller's document")
	}
}

func TestDuplicatesAreWhatAMergeLeavesOut(t *testing.T) {
	current := cvdoc.Sample()
	draft := draftOf(t)
	got := Duplicates(&current, draft)
	want := []uuid.UUID{draft.Work[0].ID, draft.Education[0].ID, draft.Skills[0].ID, draft.Languages[0].ID}
	if !slices.Equal(got, want) {
		t.Errorf("duplicates %v, want %v", got, want)
	}
	if len(Duplicates(nil, draft)) != 0 {
		t.Error("duplicates without a saved CV")
	}
}

func TestMergeStopsAtTheSectionLimits(t *testing.T) {
	current := cvdoc.Sample()
	draft := draftOf(t)
	for i := range 60 {
		draft.Skills = append(draft.Skills, cvdoc.SkillItem{ID: newID(), Name: "Skill " + string(rune('A'+i%26)) + string(rune('a'+i/26))})
	}
	for i := range 30 {
		draft.Interests = append(draft.Interests, cvdoc.InterestItem{ID: newID(), Name: "Interest " + string(rune('A'+i))})
	}
	merged, applied := Merge(&current, draft)
	if len(merged.Interests) != 30 || applied.Skipped < 3 {
		t.Errorf("interests %d applied %+v", len(merged.Interests), applied)
	}
	if errs := cvdoc.Validate(&merged, ""); len(errs) > 0 {
		t.Errorf("merged invalid: %+v", errs)
	}
}

func TestReplaceKeepsThePresentation(t *testing.T) {
	current := cvdoc.Sample()
	photo := newID()
	current.Basics.PhotoID = &photo
	current.Layout.TemplateID, current.Layout.Accent, current.Layout.PhotoVisible = cvdoc.TemplateCompact, cvdoc.AccentPlum, true
	current.Labels = &cvdoc.Labels{Work: "Jobs"}
	draft := draftOf(t)
	draft.Layout.Language = "hu"
	draft.Basics.Name = ""
	out, applied := Replace(&current, draft)
	if out.Layout.TemplateID != cvdoc.TemplateCompact || out.Layout.Accent != cvdoc.AccentPlum || !out.Layout.PhotoVisible ||
		out.Layout.Language != "hu" || out.Basics.PhotoID == nil || *out.Basics.PhotoID != photo || out.Labels == nil {
		t.Errorf("presentation %+v %+v", out.Layout, out.Labels)
	}
	if out.Basics.Name != "Jordan Sample" || out.Basics.Headline != "Draft headline" || len(out.Work) != 2 || len(out.CustomSections) != 0 {
		t.Errorf("content %+v", out.Basics)
	}
	if applied.Added != 9 {
		t.Errorf("applied %+v", applied)
	}
	// The section order loses the sample's custom section, which the draft does not have.
	if errs := cvdoc.Validate(&out, ""); len(errs) > 0 {
		t.Errorf("replaced invalid: %+v", errs)
	}
	if fresh, _ := Replace(nil, draft); fresh.Layout.TemplateID != cvdoc.TemplateATSClassic || fresh.Basics.Name != "" {
		t.Errorf("without a CV %+v", fresh.Layout)
	}
}
