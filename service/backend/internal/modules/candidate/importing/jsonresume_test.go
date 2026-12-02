package importing

import (
	"errors"
	"slices"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// A fictional JSON Resume (schema v1.0.0) with the oddities files in the wild have.
const jsonResumeExample = `{
  "$schema": "https://raw.githubusercontent.com/jsonresume/resume-schema/v1.0.0/schema.json",
  "basics": {
    "name": "Robin Example", "label": "Data Engineer", "image": "https://example.com/robin.jpg",
    "email": "robin@example.com", "phone": "+49 30 5550 1234", "url": "robin.example.com",
    "summary": "Builds data pipelines.",
    "location": {"address": "Example Street 1", "postalCode": "10115", "city": "Berlin", "countryCode": "de", "region": "Berlin"},
    "profiles": [{"network": "Code", "username": "robin", "url": "https://code.example.com/robin"}, {"network": "Nowhere", "username": "x"}]
  },
  "work": [
    {"name": "Example Data GmbH", "position": "Data Engineer", "url": "https://data.example.com", "startDate": "2020-04-01",
     "summary": "Streaming team.", "highlights": ["Moved nightly batches to streaming.", "  ", "Ran the on-call rota."],
     "description": "A data company"},
    {"name": "Example Shop", "position": "Analyst", "startDate": "2017", "endDate": "2020-03"},
    {"name": "No Title AG", "startDate": "2016-01"}
  ],
  "volunteer": [{"organization": "Example Coding Club", "position": "Mentor", "url": "https://club.example.org", "startDate": "2018-05"}],
  "education": [{"institution": "Example University", "area": "Statistics", "studyType": "BSc", "startDate": "2013-10", "endDate": "2017-06", "score": 3.8, "courses": ["Time series"]}],
  "awards": [{"title": "Best Thesis", "date": "2017-07-15", "awarder": "Example University"}],
  "certificates": [{"name": "Example Streaming Associate", "date": "2021-11", "issuer": "Example Foundation", "url": "not a url"}],
  "publications": [{"name": "Streams in practice", "publisher": "Example Press", "releaseDate": "2022-02"}],
  "skills": [{"name": "Data", "level": "Advanced", "keywords": ["Python", "SQL", "python"]}],
  "languages": [{"language": "German", "fluency": "Native speaker"}, {"language": "English", "fluency": "Fluent"},
    {"language": "French", "fluency": "C1"}, {"language": "Klingon", "fluency": "a little"}],
  "interests": [{"name": "Cycling", "keywords": ["Gravel"]}],
  "references": [{"name": "Sam Referee", "reference": "Robin is great."}],
  "projects": [{"name": "Open pipeline", "description": "A pipeline kit.", "highlights": ["Used by two teams."], "keywords": ["Python"],
    "startDate": "2021-01", "url": "https://example.com/pipeline", "roles": ["Maintainer"], "entity": "Example Foundation"}],
  "meta": {"version": "v1.0.0"}
}`

func TestFromJSONResumeMapsEveryField(t *testing.T) {
	doc, flags, err := FromJSONResume([]byte(jsonResumeExample), newID)
	if err != nil {
		t.Fatal(err)
	}
	if errs := cvdoc.Validate(&doc, ""); len(errs) > 0 {
		t.Fatalf("draft invalid: %+v", errs)
	}
	b := doc.Basics
	if b.Name != "Robin Example" || b.Headline != "Data Engineer" || b.Email != "robin@example.com" || b.Phone != "+49 30 5550 1234" ||
		b.Website != "https://robin.example.com" || b.Location.CountryCode != "DE" || b.Location.PostalCode != "10115" ||
		len(b.Profiles) != 1 || b.Profiles[0].URL != "https://code.example.com/robin" || b.PhotoID != nil {
		t.Errorf("basics %+v", b)
	}
	if len(doc.Work) != 2 {
		t.Fatalf("work %+v", doc.Work)
	}
	if w := doc.Work[0]; w.Company != "Example Data GmbH" || w.StartDate != "2020-04-01" || w.URL != "https://data.example.com" ||
		!slices.Equal(w.Highlights, []string{"Moved nightly batches to streaming.", "Ran the on-call rota."}) {
		t.Errorf("first job %+v", w)
	}
	if w := doc.Work[1]; w.StartDate != "2017-01" || w.EndDate != "2020-03" {
		t.Errorf("second job %+v", w)
	}
	if e := doc.Education[0]; e.Score != "3.8" || e.StudyType != "BSc" || !slices.Equal(e.Courses, []string{"Time series"}) {
		t.Errorf("education %+v", e)
	}
	if len(doc.Certifications) != 1 || doc.Certifications[0].URL != "" || doc.Awards[0].Date != "2017-07-15" ||
		doc.Publications[0].ReleaseDate != "2022-02" || doc.Volunteer[0].Organization != "Example Coding Club" ||
		doc.Projects[0].URL != "https://example.com/pipeline" || doc.Interests[0].Keywords[0] != "Gravel" {
		t.Errorf("other sections %+v %+v %+v %+v %+v", doc.Certifications, doc.Awards, doc.Publications, doc.Volunteer, doc.Projects)
	}
	if !slices.Equal(doc.Skills[0].Keywords, []string{"Python", "SQL"}) {
		t.Errorf("skill keywords %v", doc.Skills[0].Keywords)
	}
	var levels []string
	for _, l := range doc.Languages {
		levels = append(levels, l.Language+":"+string(l.Fluency))
	}
	if !slices.Equal(levels, []string{"German:native", "English:C1", "French:C1"}) {
		t.Errorf("languages %v", levels)
	}
	if doc.Layout.Language != "en" || doc.Layout.TemplateID != cvdoc.TemplateATSClassic {
		t.Errorf("layout %+v", doc.Layout)
	}

	for _, want := range []domain.Flag{
		{Code: domain.FlagNotImported, Action: domain.ActionDropped, Path: "/basics/photo_id", Value: "https://example.com/robin.jpg"},
		{Code: domain.FlagNotImported, Action: domain.ActionDropped, Path: "/work", Value: "A data company"},
		{Code: domain.FlagNotImported, Action: domain.ActionDropped, Path: "/volunteer", Value: "https://club.example.org"},
		{Code: domain.FlagNotImported, Action: domain.ActionDropped, Path: "/references", Value: "Sam Referee"},
		{Code: domain.FlagNotImported, Action: domain.ActionDropped, Path: "/projects", Value: "Maintainer; Example Foundation"},
		{Code: domain.FlagDateMonthUnverified, Action: domain.ActionKept, Path: "/work/1/start_date", Value: "2017-01"},
		{Code: domain.FlagInvalidValue, Action: domain.ActionDropped, Path: "/work", Value: "No Title AG"},
		{Code: domain.FlagInvalidValue, Action: domain.ActionDropped, Path: "/certifications/0/url", Value: "not a url"},
		{Code: domain.FlagInvalidValue, Action: domain.ActionDropped, Path: "/basics/profiles", Value: "Nowhere x"},
		{Code: domain.FlagLevelMapped, Action: domain.ActionKept, Path: "/languages/0/fluency", Value: "Native speaker → native"},
		{Code: domain.FlagLevelMapped, Action: domain.ActionKept, Path: "/languages/1/fluency", Value: "Fluent → C1"},
		{Code: domain.FlagInvalidValue, Action: domain.ActionDropped, Path: "/languages", Value: "Klingon (a little)"},
	} {
		if !slices.Contains(flags, want) {
			t.Errorf("no flag %+v in %+v", want, flags)
		}
	}
}

func TestFromJSONResumeRefusesWhatIsNotOne(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON":             `{"basics": `,
		"an array":             `[{"basics": {}}]`,
		"no resume section":    `{"name": "Robin", "jobs": []}`,
		"a section of a type":  `{"work": "Example GmbH"}`,
		"a nested wrong value": `{"basics": {"name": {"first": "Robin"}}}`,
	} {
		if _, _, err := FromJSONResume([]byte(data), newID); !errors.Is(err, ErrUnreadable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCEFRFromWords(t *testing.T) {
	for in, want := range map[string]cvdoc.Fluency{
		"Native": cvdoc.FluencyNative, "Anyanyelv": cvdoc.FluencyNative, "Bilingual proficiency": cvdoc.FluencyNative,
		"B2 (upper intermediate)": cvdoc.FluencyB2, "Full professional proficiency": cvdoc.FluencyC1,
		"Professional working proficiency": cvdoc.FluencyB2, "Intermediate": cvdoc.FluencyB1, "Basic": cvdoc.FluencyA2,
		"Beginner": cvdoc.FluencyA1,
	} {
		if got, ok := cefrFromWords(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	if _, ok := cefrFromWords("some"); ok {
		t.Error("an unclear level is mapped")
	}
}
