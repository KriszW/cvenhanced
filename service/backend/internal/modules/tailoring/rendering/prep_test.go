package rendering

import (
	"archive/zip"
	"bytes"
	"io"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func TestThePrepWordsExistInEveryLanguage(t *testing.T) {
	all := PrepMessages()
	if len(all) != 3 {
		t.Fatalf("%d languages", len(all))
	}
	for lang, w := range all {
		v := reflect.ValueOf(w)
		for i := range v.NumField() {
			if s, ok := v.Field(i).Interface().(string); ok && strings.TrimSpace(s) == "" {
				t.Errorf("%s: %s is empty", lang, v.Type().Field(i).Name)
			}
		}
		var categories []string
		for k, s := range w.Categories {
			if strings.TrimSpace(s) != "" {
				categories = append(categories, k)
			}
		}
		sort.Strings(categories)
		var want []string
		for _, c := range domain.QuestionCategories {
			want = append(want, string(c))
		}
		sort.Strings(want)
		if !reflect.DeepEqual(categories, want) {
			t.Errorf("%s: categories %v", lang, categories)
		}
		for _, template := range []string{w.WhyTheyAsk, w.AnswerOutline, w.GapRequirement, w.GapStrategy, w.Notes, w.AnswerDraft} {
			if !strings.Contains(template, "{{text}}") {
				t.Errorf("%s: %q has no {{text}}", lang, template)
			}
		}
		if !strings.Contains(w.From, "{{items}}") {
			t.Errorf("%s: from %q", lang, w.From)
		}
	}
	if PrepWordsFor("hu-HU").Title != "Interjúfelkészülés" || PrepWordsFor("fr").Title != "Interview preparation" {
		t.Error("language fallback")
	}
}

func samplePrep(t *testing.T) (domain.Tailoring, cvdoc.Document, domain.InterviewPrep) {
	t.Helper()
	sample := cvdoc.Sample()
	work1 := uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001")
	q1, q2 := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	tl := domain.Tailoring{ID: uuid.Must(uuid.NewV7()), ListingTitle: "Senior Go Engineer", ListingCompany: "Example Systems Kft.",
		Status: domain.StatusReady, Source: &sample, Document: &sample, Language: "en"}
	p := domain.InterviewPrep{ID: uuid.Must(uuid.NewV7()), TailoringID: tl.ID, Status: domain.StatusReady, Language: "en",
		Content: &domain.PrepContent{
			Questions: []domain.Question{
				{ID: q1, Category: domain.CategoryGap, Question: "Have you used Rust?", WhyTheyAsk: "The team writes Rust.", GapRequirement: "Rust",
					GapStrategy: "I have not used Rust in production.", TalkingPoints: []domain.TalkingPoint{}},
				{ID: q2, Category: domain.CategoryTechnical, Question: "How did you make the API faster?", WhyTheyAsk: "Latency matters.",
					AnswerOutline: "Situation: a slow API.", TalkingPoints: []domain.TalkingPoint{{Text: "Cut p95 latency by 40%.", EvidenceItemIDs: []uuid.UUID{work1}}}},
			},
			QuestionsToAsk: []string{"How is on-call shared?"},
			Checklist:      []string{"Re-read the listing.", "Test the video call."},
		},
		Notes: domain.OwnerNotes{Questions: map[uuid.UUID]domain.QuestionNotes{q2: {Notes: "Start with the numbers.", AnswerDraft: "At Example Payments…"}},
			Checklist: []bool{true, false}},
	}
	return tl, sample, p
}

// The preparation as a CV document: categories in their order, then the questions to ask and the
// checklist; the owner's notes and the CV entries of the talking points are in it.
func TestThePrepDocument(t *testing.T) {
	tl, sample, p := samplePrep(t)
	doc := PrepDocument(tl, sample, p)
	if doc.Basics.Name != "Jordan Sample" || doc.Basics.Headline != "Interview preparation: Senior Go Engineer · Example Systems Kft." ||
		doc.Basics.Email != "" || doc.Layout.TemplateID != cvdoc.TemplateATSClassic || doc.Layout.Accent != sample.Layout.Accent {
		t.Errorf("basics %+v layout %+v", doc.Basics, doc.Layout)
	}
	var titles []string
	for _, s := range doc.CustomSections {
		titles = append(titles, s.Title)
	}
	if strings.Join(titles, "|") != "Technical questions|Gaps in your CV|Questions to ask them|Checklist" || len(doc.Layout.SectionOrder) != 4 {
		t.Fatalf("sections %v %v", titles, doc.Layout.SectionOrder)
	}
	tech := doc.CustomSections[0].Items[0]
	if tech.Title != "How did you make the API faster?" ||
		tech.Description != "Why they ask: Latency matters.\nAnswer outline: Situation: a slow API.\nYour notes: Start with the numbers.\nYour answer: At Example Payments…" ||
		!reflect.DeepEqual(tech.Highlights, []string{"Cut p95 latency by 40%. (from: Senior Backend Engineer, Example Payments Ltd.)"}) {
		t.Errorf("technical %+v", tech)
	}
	if gap := doc.CustomSections[1].Items[0]; !strings.Contains(gap.Description, "Missing requirement: Rust\n") ||
		!strings.Contains(gap.Description, "How to address it: I have not used Rust in production.") {
		t.Errorf("gap %+v", gap)
	}
	if c := doc.CustomSections[3].Items; c[0].Title != "Re-read the listing. (done)" || c[1].Title != "Test the video call." {
		t.Errorf("checklist %+v", c)
	}
	if again := PrepDocument(tl, sample, p); !reflect.DeepEqual(again, doc) {
		t.Error("the same preparation gave another document")
	}
	hu := p
	hu.Language = "hu"
	if d := PrepDocument(tl, sample, hu); d.Layout.Language != "hu" || !strings.HasPrefix(d.Basics.Headline, "Interjúfelkészülés: ") ||
		d.CustomSections[0].Title != "Szakmai kérdések" {
		t.Errorf("hu %+v", d.Basics)
	}
}

func TestThePrepDOCXHasTheText(t *testing.T) {
	tl, sample, p := samplePrep(t)
	data, _, err := cvdoc.WriteDOCX(PrepDocument(tl, sample, p), cvdoc.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var body string
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			body = string(b)
		}
	}
	for _, want := range []string{"Interview preparation: Senior Go Engineer", "How did you make the API faster?", "Start with the numbers.",
		"Cut p95 latency by 40%.", "Questions to ask them", "How is on-call shared?", "Re-read the listing. (done)"} {
		if !strings.Contains(body, want) {
			t.Errorf("the DOCX lacks %q", want)
		}
	}
	if strings.Contains(body, "jordan.sample@example.com") {
		t.Error("the preparation carries contact data")
	}
	if name := PrepFilename(sample, tl, "hu", PDF); name != "Jordan Sample - Example Systems Kft - Senior Go Engineer - Interjúfelkészülés.pdf" {
		t.Errorf("file name %q", name)
	}
}
