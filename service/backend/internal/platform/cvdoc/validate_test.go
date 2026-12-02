package cvdoc

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apispec"
	"github.com/google/uuid"
)

func fields(t *testing.T, d Document) []string {
	t.Helper()
	d.Normalise()
	var out []string
	for _, e := range Validate(&d, "/document") {
		if e.Location != "body" || !strings.HasPrefix(e.Field, "/document/") {
			t.Errorf("field error %+v", e)
		}
		out = append(out, e.Field)
	}
	return out
}

func TestTheSampleIsValid(t *testing.T) {
	if got := fields(t, Sample()); len(got) != 0 {
		t.Fatalf("the sample has errors: %v", got)
	}
}

// A clone equals the document and shares no memory with it, so one goroutine may normalise its
// copy while another reads the original (the race the tailoring job had).
func TestACloneSharesNoMemory(t *testing.T) {
	d := Sample()
	id := uuid.Must(uuid.NewV7())
	d.Basics.PhotoID, d.Labels = &id, &Labels{Work: "Jobs"}
	c := d.Clone()
	if !reflect.DeepEqual(c, d) {
		t.Fatal("the clone differs from the document")
	}
	noSharedMemory(t, reflect.ValueOf(d), reflect.ValueOf(c), "document")
	c.Work[0].Highlights[0] = "changed"
	c.Basics.Profiles[0].URL = "https://changed.example.com"
	if d.Work[0].Highlights[0] == "changed" || d.Basics.Profiles[0].URL == "https://changed.example.com" {
		t.Error("changing the clone changed the document")
	}
}

func noSharedMemory(t *testing.T, a, b reflect.Value, path string) {
	t.Helper()
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() {
			return
		}
		if a.Pointer() == b.Pointer() {
			t.Errorf("%s: the same pointer", path)
		}
		noSharedMemory(t, a.Elem(), b.Elem(), path)
	case reflect.Slice:
		if a.Len() > 0 && a.Pointer() == b.Pointer() {
			t.Errorf("%s: the same backing array", path)
		}
		for i := range a.Len() {
			noSharedMemory(t, a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", path, i))
		}
	case reflect.Map:
		if !a.IsNil() && a.Pointer() == b.Pointer() {
			t.Errorf("%s: the same map", path)
		}
	case reflect.Struct:
		for i := range a.NumField() {
			noSharedMemory(t, a.Field(i), b.Field(i), path+"."+a.Type().Field(i).Name)
		}
	default:
	}
}

// The Go type is the contract's CvDocument: the sample, written as JSON by this type, matches the
// schema, and every required list is an array (never null).
func TestTheTypeMatchesTheContract(t *testing.T) {
	doc, err := apispec.Load()
	if err != nil {
		t.Fatal(err)
	}
	schema := doc.Components.Schemas["CvDocument"].Value
	for name, d := range map[string]Document{"sample": Sample(), "empty": emptyDocument()} {
		data, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		if err := schema.VisitJSON(v); err != nil {
			t.Errorf("%s does not match CvDocument: %v", name, err)
		}
		if strings.Contains(string(data), "null") {
			t.Errorf("%s has a null: %s", name, data)
		}
	}
}

func emptyDocument() Document {
	d := Document{Basics: Basics{Name: "Sam Sample"}}
	d.Normalise()
	return d
}

func TestNormalise(t *testing.T) {
	custom := NewID()
	d := Document{
		Basics:         Basics{Name: "  Sam  ", Location: Location{CountryCode: "hu"}},
		Work:           []WorkItem{{ID: NewID(), Company: " Co ", Position: "Dev", StartDate: "2020-01", Highlights: []string{" a "}}},
		CustomSections: []CustomSection{{ID: custom, Title: "Talks"}},
		Layout: Layout{SectionOrder: []SectionKey{"work", "work", "nonsense", SectionKey("custom:" + strings.ToUpper(custom.String())), "custom:" + SectionKey(uuid.NewString())},
			HiddenSections: []SectionKey{"awards", "awards"}},
		Labels: &Labels{Work: "  "},
	}
	d.Normalise()
	if d.Basics.Name != "Sam" || d.Basics.Location.CountryCode != "HU" || d.Work[0].Company != "Co" || d.Work[0].Highlights[0] != "a" {
		t.Errorf("not trimmed: %+v", d)
	}
	if d.Education == nil || d.Work[0].Keywords == nil || d.CustomSections[0].Items == nil || d.Basics.Profiles == nil {
		t.Error("lists must not be nil")
	}
	l := d.Layout
	if l.TemplateID != TemplateATSClassic || l.Accent != AccentTeal || l.PageSize != PageA4 || l.FontScale != FontNormal || l.Language != "en" || d.SchemaVersion != 1 {
		t.Errorf("defaults: %+v", l)
	}
	if want := []SectionKey{"work", CustomSectionKey(custom)}; !equalKeys(l.SectionOrder, want) {
		t.Errorf("order %v, want %v", l.SectionOrder, want)
	}
	if !equalKeys(l.HiddenSections, []SectionKey{"awards"}) || d.Labels != nil {
		t.Errorf("hidden %v, labels %+v", l.HiddenSections, d.Labels)
	}
	order := d.SectionOrder()
	if len(order) != len(StandardSections)+1 || order[0] != SectionWork || order[1] != CustomSectionKey(custom) || order[2] != SectionSummary {
		t.Errorf("effective order %v", order)
	}
}

func equalKeys(a, b []SectionKey) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestValidate(t *testing.T) {
	dup := NewID()
	long := func(n int) string { return strings.Repeat("é", n) }
	tests := []struct {
		name   string
		change func(*Document)
		want   string // the first field error; "" = valid
	}{
		{"the sample", func(*Document) {}, ""},
		{"blank name", func(d *Document) { d.Basics.Name = "   " }, "/document/basics/name"},
		{"100-character name", func(d *Document) { d.Basics.Name = long(100) }, ""},
		{"101-character name", func(d *Document) { d.Basics.Name = long(101) }, "/document/basics/name"},
		{"no e-mail", func(d *Document) { d.Basics.Email = "" }, ""},
		{"bad e-mail", func(d *Document) { d.Basics.Email = "jordan at example" }, "/document/basics/email"},
		{"country code", func(d *Document) { d.Basics.Location.CountryCode = "HUN" }, "/document/basics/location/country_code"},
		{"website without scheme", func(d *Document) { d.Basics.Website = "jordan.example.com" }, "/document/basics/website"},
		{"profile without URL", func(d *Document) { d.Basics.Profiles[0].URL = "" }, "/document/basics/profiles/0/url"},
		{"nil id", func(d *Document) { d.Work[1].ID = uuid.Nil }, "/document/work/1/id"},
		{"duplicate id across sections", func(d *Document) { d.Work[0].ID = dup; d.Skills[2].ID = dup }, "/document/skills/2/id"},
		{"no start date", func(d *Document) { d.Work[0].StartDate = "" }, "/document/work/0/start_date"},
		{"not a date", func(d *Document) { d.Work[0].StartDate = "2021-13" }, "/document/work/0/start_date"},
		{"not a day", func(d *Document) { d.Work[0].StartDate = "2021-02-30" }, "/document/work/0/start_date"},
		{"a day", func(d *Document) { d.Work[0].StartDate = "2021-02-28" }, ""},
		{"end before start", func(d *Document) { d.Work[1].EndDate = "2016-01" }, "/document/work/1/end_date"},
		{"end in the start month", func(d *Document) { d.Work[1].StartDate = "2017-09-15"; d.Work[1].EndDate = "2017-09" }, ""},
		{"employment type", func(d *Document) { d.Work[0].EmploymentType = "gig" }, "/document/work/0/employment_type"},
		{"blank highlight", func(d *Document) { d.Work[0].Highlights[1] = " " }, "/document/work/0/highlights/1"},
		{"too many highlights", func(d *Document) { d.Work[0].Highlights = make([]string, 31) }, "/document/work/0/highlights"},
		{"long highlight", func(d *Document) { d.Work[0].Highlights[0] = long(501) }, "/document/work/0/highlights/0"},
		{"fluency", func(d *Document) { d.Languages[0].Fluency = "fluent" }, "/document/languages/0/fluency"},
		{"education end before start", func(d *Document) { d.Education[0].EndDate = "2014-01" }, "/document/education/0/end_date"},
		{"certificate date", func(d *Document) { d.Certifications[0].Date = "May 2023" }, "/document/certifications/0/date"},
		{"custom item title", func(d *Document) { d.CustomSections[0].Items[0].Title = "" }, "/document/custom_sections/0/items/0/title"},
		{"template", func(d *Document) { d.Layout.TemplateID = "fancy" }, "/document/layout/template_id"},
		{"accent", func(d *Document) { d.Layout.Accent = "#ff0000" }, "/document/layout/accent"},
		{"page size", func(d *Document) { d.Layout.PageSize = "A5" }, "/document/layout/page_size"},
		{"language", func(d *Document) { d.Layout.Language = "english" }, "/document/layout/language"},
		{"language with region", func(d *Document) { d.Layout.Language = "de-AT" }, ""},
		{"long label", func(d *Document) { d.Labels = &Labels{Work: long(61)} }, "/document/labels/work"},
		{"schema version", func(d *Document) { d.SchemaVersion = 2 }, "/document/schema_version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Sample()
			tt.change(&d)
			got := fields(t, d)
			if tt.want == "" {
				if len(got) != 0 {
					t.Errorf("errors %v", got)
				}
				return
			}
			if len(got) == 0 || got[0] != tt.want {
				t.Errorf("errors %v, want %s first", got, tt.want)
			}
		})
	}
}

func TestValidateCapsTheErrors(t *testing.T) {
	d := Sample()
	d.Skills = make([]SkillItem, 100)
	if got := Validate(&d, ""); len(got) != MaxFieldErrors {
		t.Errorf("%d errors", len(got))
	}
}
