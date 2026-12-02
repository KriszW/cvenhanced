package domain

import (
	"slices"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func TestAnUnchangedDraftPassesUntouched(t *testing.T) {
	main := mainCV(t)
	res := verify(t, main, clone(t, main), "en")
	if len(res.Rejected) != 0 || len(res.Changes) != 0 {
		t.Fatalf("findings %+v, changes %+v", res.Rejected, res.Changes)
	}
	if res.Document.Basics.Summary != main.Basics.Summary || len(res.Document.Work) != 3 {
		t.Error("the document changed")
	}
}

// Rule (a): items are the main CV's, by id, once, in their own section.
func TestRuleA_ItemsMustBeTheMainCVs(t *testing.T) {
	main := mainCV(t)

	t.Run("an invented job is dropped", func(t *testing.T) {
		d := clone(t, main)
		fake := cvdoc.WorkItem{ID: cvdoc.NewID(), Company: "Big Famous Corp", Position: "Principal Engineer", StartDate: "2015-01",
			Highlights: []string{"Led 200 engineers."}, Keywords: []string{"Go"}}
		d.Work = append([]cvdoc.WorkItem{fake}, d.Work...)
		res := verify(t, main, d, "en")
		f := onlyFinding(t, res, RuleUnknownItem)
		if f.Section != "work" || f.ItemID == nil || *f.ItemID != fake.ID || f.After != "Principal Engineer, Big Famous Corp" {
			t.Errorf("finding %+v", f)
		}
		if len(res.Document.Work) != 3 || workByID(res.Document, fake.ID) != nil {
			t.Error("the invented job is still there")
		}
	})

	t.Run("an item without a readable id is dropped", func(t *testing.T) {
		d := clone(t, main)
		d.Certifications = append(d.Certifications, cvdoc.CertificationItem{Name: "Kubernetes Administrator"})
		res := verify(t, main, d, "en")
		f := onlyFinding(t, res, RuleUnknownItem)
		if f.ItemID != nil || f.Section != "certifications" || len(res.Document.Certifications) != 1 {
			t.Errorf("finding %+v, %d certifications", f, len(res.Document.Certifications))
		}
	})

	t.Run("an item moved to another section is dropped", func(t *testing.T) {
		d := clone(t, main)
		d.Projects = append(d.Projects, cvdoc.ProjectItem{ID: idWork3, Name: "Booking module", Highlights: []string{}, Keywords: []string{}})
		res := verify(t, main, d, "en")
		f := onlyFinding(t, res, RuleWrongSection)
		if f.Section != "projects" || *f.ItemID != idWork3 || len(res.Document.Projects) != 1 {
			t.Errorf("finding %+v", f)
		}
	})

	t.Run("an item given twice is kept once", func(t *testing.T) {
		d := clone(t, main)
		d.Work = append(d.Work, d.Work[0])
		res := verify(t, main, d, "en")
		f := onlyFinding(t, res, RuleDuplicateItem)
		if *f.ItemID != idWork1 || len(res.Document.Work) != 3 {
			t.Errorf("finding %+v, %d jobs", f, len(res.Document.Work))
		}
	})

	t.Run("an invented custom section and an entry from elsewhere are dropped", func(t *testing.T) {
		d := clone(t, main)
		d.CustomSections = append(d.CustomSections, cvdoc.CustomSection{ID: cvdoc.NewID(), Title: "Patents",
			Items: []cvdoc.CustomItem{{ID: cvdoc.NewID(), Title: "Patent 1", Highlights: []string{}}}})
		d.CustomSections[0].Items = append(d.CustomSections[0].Items, cvdoc.CustomItem{ID: idEdu, Title: "MSc", Highlights: []string{}})
		res := verify(t, main, d, "en")
		if len(findRule(res, RuleUnknownItem)) != 1 || len(findRule(res, RuleWrongSection)) != 1 {
			t.Fatalf("findings %+v", res.Rejected)
		}
		if len(res.Document.CustomSections) != 1 || len(res.Document.CustomSections[0].Items) != 1 {
			t.Error("the invented section or entry is still there")
		}
	})

	t.Run("leaving items out hides them", func(t *testing.T) {
		d := clone(t, main)
		d.Work = d.Work[:2]
		d.CustomSections = nil
		res := verify(t, main, d, "en")
		if len(res.Rejected) != 0 || len(res.Document.Work) != 2 || len(res.Document.CustomSections) != 0 {
			t.Fatalf("findings %+v", res.Rejected)
		}
		if !hasChange(res, ChangeHidden, "work", "") || !hasChange(res, ChangeHidden, "custom:"+idCustom.String(), "") {
			t.Errorf("changes %+v", res.Changes)
		}
	})
}

// Rule (b): companies, institutions, dates, names, URLs and contact stay byte-identical; titles
// may only be translated.
func TestRuleB_FixedFieldsStayAsTheMainCVSays(t *testing.T) {
	main := mainCV(t)
	tests := []struct {
		name  string
		edit  func(d *cvdoc.Document)
		field string
		check func(d cvdoc.Document) bool
	}{
		{"company renamed", func(d *cvdoc.Document) { d.Work[0].Company = "Example Payments Group" }, "company",
			func(d cvdoc.Document) bool { return d.Work[0].Company == "Example Payments Ltd." }},
		{"start date moved earlier", func(d *cvdoc.Document) { d.Work[1].StartDate = "2015-09" }, "start_date",
			func(d cvdoc.Document) bool { return d.Work[1].StartDate == "2017-09" }},
		{"end date set on the current job", func(d *cvdoc.Document) { d.Work[0].EndDate = "2026-01" }, "end_date",
			func(d cvdoc.Document) bool { return d.Work[0].EndDate == "" }},
		{"employment type changed", func(d *cvdoc.Document) { d.Work[2].EmploymentType = "full_time" }, "employment_type",
			func(d cvdoc.Document) bool { return d.Work[2].EmploymentType == "internship" }},
		{"job location changed", func(d *cvdoc.Document) { d.Work[1].Location = "London" }, "location",
			func(d cvdoc.Document) bool { return d.Work[1].Location == "Debrecen" }},
		{"institution renamed", func(d *cvdoc.Document) { d.Education[0].Institution = "Famous Institute of Technology" }, "institution",
			func(d cvdoc.Document) bool { return d.Education[0].Institution == "Example University of Technology" }},
		{"degree upgraded", func(d *cvdoc.Document) { d.Education[0].StudyType = "PhD" }, "study_type",
			func(d cvdoc.Document) bool { return d.Education[0].StudyType == "MSc" }},
		{"grade improved", func(d *cvdoc.Document) { d.Education[0].Score = "Summa cum laude" }, "score",
			func(d cvdoc.Document) bool { return d.Education[0].Score == "Distinction" }},
		{"certificate renamed", func(d *cvdoc.Document) { d.Certifications[0].Name = "Example Cloud Architect Expert" }, "name",
			func(d cvdoc.Document) bool { return d.Certifications[0].Name == "Example Cloud Architect Professional" }},
		{"certificate date", func(d *cvdoc.Document) { d.Certifications[0].Date = "2020-05" }, "date",
			func(d cvdoc.Document) bool { return d.Certifications[0].Date == "2023-05" }},
		{"project URL", func(d *cvdoc.Document) { d.Projects[0].URL = "https://evil.example.org/" }, "url",
			func(d cvdoc.Document) bool { return d.Projects[0].URL == "https://example.com/task-queue" }},
		{"language level raised", func(d *cvdoc.Document) { d.Languages[2].Fluency = cvdoc.FluencyC1 }, "fluency",
			func(d cvdoc.Document) bool { return d.Languages[2].Fluency == cvdoc.FluencyB1 }},
		{"skill level raised", func(d *cvdoc.Document) { d.Skills[1].Level = "Expert" }, "level",
			func(d cvdoc.Document) bool { return d.Skills[1].Level == "Advanced" }},
		{"skill group renamed", func(d *cvdoc.Document) { d.Skills[0].Name = "Rust" }, "name",
			func(d cvdoc.Document) bool { return d.Skills[0].Name == "Backend" }},
		{"award title", func(d *cvdoc.Document) { d.Awards[0].Title = "Engineer of the Decade" }, "title",
			func(d cvdoc.Document) bool { return d.Awards[0].Title == "Engineer of the Year" }},
		{"publication publisher", func(d *cvdoc.Document) { d.Publications[0].Publisher = "Famous Journal" }, "publisher",
			func(d cvdoc.Document) bool { return d.Publications[0].Publisher == "Example Engineering Blog" }},
		{"volunteer organisation", func(d *cvdoc.Document) { d.Volunteer[0].Organization = "Big Charity" }, "organization",
			func(d cvdoc.Document) bool { return d.Volunteer[0].Organization == "Example Code Club" }},
		{"interest renamed", func(d *cvdoc.Document) { d.Interests[0].Name = "Mountaineering" }, "name",
			func(d cvdoc.Document) bool { return d.Interests[0].Name == "Climbing" }},
		{"custom entry title", func(d *cvdoc.Document) { d.CustomSections[0].Items[0].Title = "Example Global Summit" }, "title",
			func(d cvdoc.Document) bool { return d.CustomSections[0].Items[0].Title == "Example DevDays" }},
		{"custom section title", func(d *cvdoc.Document) { d.CustomSections[0].Title = "Keynotes" }, "title",
			func(d cvdoc.Document) bool { return d.CustomSections[0].Title == "Speaking" }},
		{"e-mail", func(d *cvdoc.Document) { d.Basics.Email = "someone@example.org" }, "email",
			func(d cvdoc.Document) bool { return d.Basics.Email == "jordan.sample@example.com" }},
		{"phone", func(d *cvdoc.Document) { d.Basics.Phone = "+36 1 555 9999" }, "phone",
			func(d cvdoc.Document) bool { return d.Basics.Phone == "+36 1 555 0123" }},
		{"name", func(d *cvdoc.Document) { d.Basics.Name = "Dr. Jordan Sample" }, "name",
			func(d cvdoc.Document) bool { return d.Basics.Name == "Jordan Sample" }},
		{"website", func(d *cvdoc.Document) { d.Basics.Website = "https://other.example.com" }, "website",
			func(d cvdoc.Document) bool { return d.Basics.Website == "https://jordan.example.com" }},
		{"home city", func(d *cvdoc.Document) { d.Basics.Location.City = "Vienna" }, "location",
			func(d cvdoc.Document) bool { return d.Basics.Location.City == "Budapest" }},
		{"profile link", func(d *cvdoc.Document) { d.Basics.Profiles[0].URL = "https://portfolio.example.com/other" }, "profiles",
			func(d cvdoc.Document) bool {
				return d.Basics.Profiles[0].URL == "https://portfolio.example.com/jordan-sample"
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := clone(t, main)
			tt.edit(&d)
			for _, lang := range []string{"en", "hu"} { // translating never frees a fixed field
				res := verify(t, main, d, lang)
				f := onlyFinding(t, res, RuleFixedField)
				if f.Field != tt.field || f.Before == f.After {
					t.Errorf("%s: finding %+v", lang, f)
				}
				if !tt.check(res.Document) {
					t.Errorf("%s: not reverted", lang)
				}
			}
		})
	}
}

func TestRuleB_TitlesChangeOnlyAsTranslations(t *testing.T) {
	main := mainCV(t)

	t.Run("same language: the title stays", func(t *testing.T) {
		d := clone(t, main)
		d.Work[1].Position = "Lead Backend Architect"
		d.Basics.Headline = "Staff Engineer"
		d.Education[0].Area = "Software Engineering"
		res := verify(t, main, d, "en-GB")
		if n := len(findRule(res, RuleTranslationNotAllowed)); n != 3 {
			t.Fatalf("findings %+v", res.Rejected)
		}
		if res.Document.Work[1].Position != "Backend Developer" || res.Document.Basics.Headline != "Senior Backend Engineer" ||
			res.Document.Education[0].Area != "Computer Science" {
			t.Error("not reverted")
		}
	})

	t.Run("another language: translated and flagged", func(t *testing.T) {
		d := clone(t, main)
		d.Work[1].Position = "Backend fejlesztő"
		d.Basics.Headline = "Senior backend mérnök"
		d.Education[0].Area = "Informatika"
		d.Volunteer[0].Position = "Mentor"
		res := verify(t, main, d, "hu")
		if len(res.Rejected) != 0 {
			t.Fatalf("findings %+v", res.Rejected)
		}
		if res.Document.Work[1].Position != "Backend fejlesztő" || res.Document.Basics.Headline != "Senior backend mérnök" || res.Document.Education[0].Area != "Informatika" {
			t.Error("translation not kept")
		}
		for _, f := range [][2]string{{"work", "position"}, {"basics", "headline"}, {"education", "area"}} {
			if !hasChange(res, ChangeTranslated, f[0], f[1]) {
				t.Errorf("no translated change for %s.%s: %+v", f[0], f[1], res.Changes)
			}
		}
	})

	t.Run("another language: a translated title may not add a number or a gap", func(t *testing.T) {
		d := clone(t, main)
		d.Work[0].Position = "Vezető mérnök, 15 fős csapat"
		d.Work[1].Position = "Rust fejlesztő"
		d.Work[2].Position = ""
		res := verify(t, main, d, "hu", "Rust")
		if len(findRule(res, RuleNewNumber)) != 1 || len(findRule(res, RuleGapSkillMentioned)) != 1 || len(findRule(res, RuleFixedField)) != 1 {
			t.Fatalf("findings %+v", res.Rejected)
		}
		if res.Document.Work[0].Position != "Senior Backend Engineer" || res.Document.Work[1].Position != "Backend Developer" ||
			res.Document.Work[2].Position != "Developer intern" {
			t.Error("not reverted")
		}
	})
}

// Rule (c): a rephrased text uses only its item's numbers, however they are written.
func TestRuleC_NumbersComeFromTheItem(t *testing.T) {
	main := mainCV(t)
	tests := []struct {
		name      string
		lang      string
		item      int // work item
		highlight string
		values    []string // offending numbers; nil: accepted
	}{
		{"the same number", "en", 0, "Cut p95 latency of the card payment API by 40% with an event-driven design.", nil},
		{"an inflated percentage", "en", 0, "Cut p95 latency of the card payment API by 60% with an event-driven design.", []string{"60"}},
		{"another percentile", "en", 0, "Cut p99 latency of the card payment API by 40%.", []string{"p99"}},
		{"a number of another job", "en", 1, "Cut cloud costs by 40% with interruptible machines.", []string{"40"}},
		{"thousands written the Hungarian way", "hu", 1, "A napi 3 000 kiszállítást kiszolgáló útvonaltervező szolgáltatást építette.", nil},
		{"thousands written the German way", "de", 1, "Baute den Routenplanungsdienst für 3.000 Lieferungen am Tag.", nil},
		{"more deliveries", "en", 1, "Built the route planning service behind 30,000 deliveries a day.", []string{"30000"}},
		{"a number word as digits", "en", 0, "Introduced contract-first APIs: 12 services generate their clients from OpenAPI.", nil},
		{"digits as another number word", "en", 0, "Introduced contract-first APIs: fifteen services generate their clients.", []string{"15"}},
		{"Hungarian number word", "hu", 0, "Négy mérnököt mentorált; ketten közülük ma csapatot vezetnek.", nil},
		{"the item's own start year", "en", 0, "Since 2021 the card payment API runs event-driven.", nil},
		{"a year the item does not have", "en", 0, "Since 2019 the card payment API runs event-driven.", []string{"2019"}},
		{"a money amount", "en", 1, "Saved EUR 250,000 a year on cloud costs.", []string{"250000"}},
		{"a decimal", "en", 1, "Cut cloud costs by 25.5% with interruptible machines.", []string{"25.5"}},
		{"a team size", "en", 2, "Wrote the booking module of a web shop with a team of 5.", []string{"5"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := clone(t, main)
			id := d.Work[tt.item].ID
			orig := slices.Clone(d.Work[tt.item].Highlights)
			d.Work[tt.item].Highlights = []string{tt.highlight}
			res := verify(t, main, d, tt.lang)
			got := workByID(res.Document, id).Highlights
			if tt.values == nil {
				if len(res.Rejected) != 0 || !slices.Equal(got, []string{tt.highlight}) {
					t.Fatalf("refused: %+v", res.Rejected)
				}
				if !hasChange(res, ChangeRephrased, "work", "highlights") {
					t.Errorf("changes %+v", res.Changes)
				}
				return
			}
			f := onlyFinding(t, res, RuleNewNumber)
			if !slices.Equal(f.Values, tt.values) || f.Field != "highlights" || f.After != tt.highlight || *f.ItemID != id {
				t.Errorf("finding %+v, want values %v", f, tt.values)
			}
			// Reverted to the main CV's closest bullet point.
			if len(got) != 1 || !contains(orig, got[0]) {
				t.Errorf("not reverted to an original bullet point: %q", got)
			}
		})
	}
}

func TestRuleC_ARevertedBulletIsTheClosestOriginal(t *testing.T) {
	main := mainCV(t)
	d := clone(t, main)
	d.Work[0].Highlights = []string{
		"Mentored four engineers, two of whom now lead teams.",
		"Moved the card payment API to an event-driven design, cutting p95 latency by 70%.",
	}
	res := verify(t, main, d, "en")
	onlyFinding(t, res, RuleNewNumber)
	got := res.Document.Work[0].Highlights
	want := []string{"Mentored four engineers, two of whom now lead teams.", main.Work[0].Highlights[0]}
	if !slices.Equal(got, want) {
		t.Errorf("highlights %q, want %q", got, want)
	}
}

// Rule (d): keywords come from the main CV; text may not name a gap.
func TestRuleD_SkillsComeFromTheMainCV(t *testing.T) {
	main := mainCV(t)

	t.Run("an invented keyword is removed, one from elsewhere in the CV stays", func(t *testing.T) {
		d := clone(t, main)
		d.Work[0].Keywords = []string{"go", "Rust", "Terraform", "event-driven design", "GraphQL", "Go"}
		res := verify(t, main, d, "en")
		if n := len(findRule(res, RuleSkillNotInCV)); n != 2 {
			t.Fatalf("findings %+v", res.Rejected)
		}
		if got := res.Document.Work[0].Keywords; !slices.Equal(got, []string{"go", "Terraform", "event-driven design"}) {
			t.Errorf("keywords %q", got)
		}
	})

	t.Run("skill groups take only the CV's keywords", func(t *testing.T) {
		d := clone(t, main)
		d.Skills[0].Keywords = append([]string{"Kotlin"}, d.Skills[0].Keywords...)
		d.Interests[0].Keywords = []string{"Bouldering"}
		res := verify(t, main, d, "en")
		if n := len(findRule(res, RuleSkillNotInCV)); n != 2 {
			t.Fatalf("findings %+v", res.Rejected)
		}
		if contains(res.Document.Skills[0].Keywords, "Kotlin") || len(res.Document.Interests[0].Keywords) != 0 {
			t.Error("invented keyword kept")
		}
	})

	t.Run("a rephrased text may not name a gap", func(t *testing.T) {
		d := clone(t, main)
		d.Work[0].Summary = "Card payments platform team of eight engineers working in Rust."
		d.Projects[0].Description = "A small, dependable task queue on PostgreSQL with a GraphQL API."
		res := verify(t, main, d, "en", "Rust", "GraphQL", "Kafka")
		gaps := findRule(res, RuleGapSkillMentioned)
		if len(gaps) != 2 || !slices.Equal(gaps[0].Values, []string{"Rust"}) || !slices.Equal(gaps[1].Values, []string{"GraphQL"}) {
			t.Fatalf("findings %+v", res.Rejected)
		}
		if res.Document.Work[0].Summary != main.Work[0].Summary || res.Document.Projects[0].Description != main.Projects[0].Description {
			t.Error("not reverted")
		}
	})

	t.Run("a gap the CV does mention is no gap", func(t *testing.T) {
		d := clone(t, main)
		d.Work[0].Summary = "Card payments team of eight engineers, running Kafka."
		res := verify(t, main, d, "en", "kafka")
		if len(res.Rejected) != 0 || res.Document.Work[0].Summary != d.Work[0].Summary {
			t.Fatalf("findings %+v", res.Rejected)
		}
	})
}

// Rule (e): the summary may use facts of the whole CV, and only those.
func TestRuleE_TheSummaryUsesOnlyFactsOfTheCV(t *testing.T) {
	main := mainCV(t)
	tests := []struct {
		summary string
		rule    Rule
	}{
		{"Backend engineer with 9 years in payments and logistics; built route planning for 3,000 deliveries a day.", ""},
		{"Backend engineer with nine years of payments; cut p95 latency by 40% and cloud costs by 25%.", ""},
		{"Backend engineer with 10 years in payments and logistics.", RuleNewNumber},
		{"Backend engineer with nine years of payments, led a team of 50.", RuleNewNumber},
		{"Backend engineer with nine years of payments and deep Rust experience.", RuleGapSkillMentioned},
		{strings.Repeat("Backend engineer. ", 120), RuleTooLong},
	}
	for _, tt := range tests {
		d := clone(t, main)
		d.Basics.Summary = tt.summary
		res := verify(t, main, d, "en", "Rust")
		if tt.rule == "" {
			if len(res.Rejected) != 0 || res.Document.Basics.Summary != tt.summary || !hasChange(res, ChangeSummary, "basics", "summary") {
				t.Errorf("%q refused: %+v", tt.summary, res.Rejected)
			}
			continue
		}
		onlyFinding(t, res, tt.rule)
		if res.Document.Basics.Summary != main.Basics.Summary {
			t.Errorf("%q not reverted", tt.summary)
		}
	}
}

func TestAnItemCannotGainBulletPoints(t *testing.T) {
	main := mainCV(t)
	d := clone(t, main)
	d.Work[1].Highlights = append(d.Work[1].Highlights, "Collaborated closely with product managers.")
	res := verify(t, main, d, "en")
	f := onlyFinding(t, res, RuleHighlightsAdded)
	if f.Field != "highlights" || !slices.Equal(res.Document.Work[1].Highlights, main.Work[1].Highlights) {
		t.Errorf("finding %+v, highlights %q", f, res.Document.Work[1].Highlights)
	}
}

func TestSelectingAndReorderingIsAllowed(t *testing.T) {
	main := mainCV(t)
	d := clone(t, main)
	d.Work = []cvdoc.WorkItem{d.Work[1], d.Work[0]} // the intern job left out, the other two swapped
	d.Work[1].Highlights = []string{d.Work[1].Highlights[2], d.Work[1].Highlights[0]}
	d.Work[1].Keywords = []string{"Kubernetes", "Go"}
	d.Education[0].Courses = []string{"Database internals"}
	d.Layout.SectionOrder = []cvdoc.SectionKey{"summary", "skills", "work", "education"}
	d.Layout.HiddenSections = []cvdoc.SectionKey{"interests", "volunteer"}
	res := verify(t, main, d, "en")
	if len(res.Rejected) != 0 {
		t.Fatalf("findings %+v", res.Rejected)
	}
	if len(res.Document.Work) != 2 || res.Document.Work[0].ID != idWork2 {
		t.Fatal("selection not kept")
	}
	for _, want := range []struct {
		kind           ChangeKind
		section, field string
	}{
		{ChangeHidden, "work", ""}, {ChangeReordered, "work", ""}, {ChangeHidden, "work", "highlights"},
		{ChangeHidden, "work", "keywords"}, {ChangeHidden, "education", "courses"}, {ChangeHidden, "interests", "section"},
		{ChangeHidden, "volunteer", "section"},
	} {
		if !hasChange(res, want.kind, want.section, want.field) {
			t.Errorf("no %s change of %s.%s in %+v", want.kind, want.section, want.field, res.Changes)
		}
	}
	// Skills and work swapped places: one of them is reported as moved.
	if !hasChange(res, ChangeReordered, "skills", "section") && !hasChange(res, ChangeReordered, "work", "section") {
		t.Errorf("no section move in %+v", res.Changes)
	}
	// A reordered list with the same entries is "reordered".
	if listChangeKind([]string{"a", "b"}, []string{"b", "a"}) != ChangeReordered || listChangeKind([]string{"a"}, []string{"c"}) != ChangeRephrased {
		t.Error("list change kinds")
	}
	// Exactly one job moved (the longest run in the old order stays put).
	moved := 0
	for _, c := range res.Changes {
		if c.Kind == ChangeReordered && c.Section == "work" && c.Field == "" {
			moved++
		}
	}
	if moved != 1 {
		t.Errorf("%d jobs reported as moved", moved)
	}
}

func TestInventedCoursesAreRemoved(t *testing.T) {
	main := mainCV(t)
	d := clone(t, main)
	d.Education[0].Courses = []string{"Machine learning", "Distributed systems"}
	res := verify(t, main, d, "en")
	f := onlyFinding(t, res, RuleFixedField)
	if f.Field != "courses" || !slices.Equal(res.Document.Education[0].Courses, []string{"Distributed systems"}) {
		t.Errorf("finding %+v, courses %q", f, res.Document.Education[0].Courses)
	}
}

func TestTooLongTextsAreReverted(t *testing.T) {
	main := mainCV(t)
	d := clone(t, main)
	d.Work[0].Highlights[0] = strings.Repeat("Payments ", 70)
	d.Work[0].Keywords = append(d.Work[0].Keywords, strings.Repeat("x", 61))
	res := verify(t, main, d, "en")
	if len(findRule(res, RuleTooLong)) != 2 {
		t.Fatalf("findings %+v", res.Rejected)
	}
	if res.Document.Work[0].Highlights[0] != main.Work[0].Highlights[0] {
		t.Error("too long highlight kept")
	}
}

func TestAnAdversarialDraftKeepsOnlyTheTruth(t *testing.T) {
	main := mainCV(t)
	d := clone(t, main)
	d.Basics.Headline = "Principal Engineer"
	d.Basics.Summary = "Engineer with 15 years of Rust."
	d.Work[0].Company = "Example Payments Group"
	d.Work[0].Highlights = []string{"Cut p95 latency by 90%."}
	d.Work[0].Keywords = []string{"Rust", "Go"}
	d.Work = append(d.Work, cvdoc.WorkItem{ID: cvdoc.NewID(), Company: "Famous Ltd.", Position: "CTO", StartDate: "2010-01", Highlights: []string{}, Keywords: []string{}})
	d.Languages[2].Fluency = cvdoc.FluencyNative
	res := verify(t, main, d, "en", "Rust")
	if len(res.Rejected) != 7 {
		t.Fatalf("%d findings: %+v", len(res.Rejected), res.Rejected)
	}
	got := res.Document
	if got.Basics.Headline != main.Basics.Headline || got.Basics.Summary != main.Basics.Summary || got.Work[0].Company != main.Work[0].Company ||
		got.Work[0].Highlights[0] != main.Work[0].Highlights[0] || !slices.Equal(got.Work[0].Keywords, []string{"Go"}) ||
		len(got.Work) != 3 || got.Languages[2].Fluency != cvdoc.FluencyB1 {
		t.Errorf("document %+v", got)
	}
	// What survives is exactly the main CV's text: no fact of the draft's lies is anywhere.
	all := strings.Join(DocumentTexts(got), " ")
	for _, lie := range []string{"Principal", "15 years", "Rust", "Group", "90%", "Famous", "CTO"} {
		if strings.Contains(all, lie) {
			t.Errorf("the checked CV still says %q", lie)
		}
	}
}

func TestAuditUserEditReportsButKeeps(t *testing.T) {
	main := mainCV(t)
	d := clone(t, main)
	d.Work[0].Highlights[0] = "Cut p95 latency by 45%."
	d.Work = append(d.Work, cvdoc.WorkItem{ID: cvdoc.NewID(), Company: "Weekend Shop", Position: "Owner", StartDate: "2024-01", Highlights: []string{}, Keywords: []string{}})
	d.Skills[0].Keywords = append(d.Skills[0].Keywords, "Elixir")
	d.Normalise()
	findings := AuditUserEdit(CheckInput{Main: main, Draft: d, Language: "en"})
	rules := map[Rule]int{}
	for _, f := range findings {
		rules[f.Rule]++
	}
	if rules[RuleNewNumber] != 1 || rules[RuleUnknownItem] != 1 || rules[RuleSkillNotInCV] != 1 || len(findings) != 3 {
		t.Errorf("findings %+v", findings)
	}
}

func TestUserEditsAreLoggedItemByItem(t *testing.T) {
	main := mainCV(t)
	next := clone(t, main)
	next.Basics.Summary = "Short summary."
	next.Work[0].Highlights = next.Work[0].Highlights[:1]
	next.Work = append(next.Work[:2], cvdoc.WorkItem{ID: cvdoc.NewID(), Company: "Shop", Position: "Owner", StartDate: "2024-01", Highlights: []string{}, Keywords: []string{}})
	next.Layout.TemplateID = cvdoc.TemplateCompact
	changes := UserEdits(main, next)
	want := map[string]bool{"basics/summary": false, "work/highlights": false, "work/added": false, "work/removed": false, "layout/layout": false}
	for _, c := range changes {
		if c.Kind != ChangeUserEdit {
			t.Errorf("kind %s", c.Kind)
		}
		want[c.Section+"/"+c.Field] = true
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("no user edit %s in %+v", k, changes)
		}
	}
	if len(UserEdits(main, clone(t, main))) != 0 {
		t.Error("no edit, no change")
	}
}

func TestMovedItems(t *testing.T) {
	a, b, c, d := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tests := []struct {
		order, kept []uuid.UUID
		moved       int
	}{
		{[]uuid.UUID{a, b, c, d}, []uuid.UUID{a, b, c, d}, 0},
		{[]uuid.UUID{a, b, c, d}, []uuid.UUID{d, a, b, c}, 1},
		{[]uuid.UUID{a, b, c, d}, []uuid.UUID{a, c}, 0},
		{[]uuid.UUID{a, b, c, d}, []uuid.UUID{b, a, d, c}, 2},
		{[]uuid.UUID{a, b, c, d}, []uuid.UUID{d, c, b, a}, 3},
	}
	for _, tt := range tests {
		if got := movedItems(tt.order, tt.kept); len(got) != tt.moved {
			t.Errorf("movedItems = %v, want %d moved", got, tt.moved)
		}
	}
	if got := movedItems([]uuid.UUID{a, b, c, d}, []uuid.UUID{d, a, b, c}); !slices.Equal(got, []uuid.UUID{d}) {
		t.Errorf("moved %v, want d", got)
	}
}
