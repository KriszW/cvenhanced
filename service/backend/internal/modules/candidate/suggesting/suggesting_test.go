package suggesting

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func TestIntroducesNumbers(t *testing.T) {
	for _, tt := range []struct {
		original, proposed string
		want               bool
	}{
		{"Made the builds faster.", "Cut the build time by [X%] by caching dependencies.", false},
		{"Made the builds faster.", "Cut the build time by 40% by caching dependencies.", true},
		{"Cut costs by 25% in 2020.", "Reduced cloud costs by 25% in 2020.", false},
		{"Cut costs by 25%.", "Reduced cloud costs by 25.5%.", true},
		{"Led a team.", "Led a team of [N] engineers across [number] sites.", false},
		{"Led a team.", "Led a team of [N] engineers, 2 of them seniors.", true},
		{"Served 3,000 users.", "Served over 3,000 users.", false},
		{"Served 3,000 users.", "Served over 3000 users.", true},
		{"Shipped 12 releases.", "", false},
		{"Built a tool.", "Built a tool used by [١٢] teams.", false},
		{"Built a tool.", "Built a tool used by ١٢ teams.", true},
	} {
		if got := IntroducesNumbers(tt.original, tt.proposed); got != tt.want {
			t.Errorf("IntroducesNumbers(%q, %q) = %v", tt.original, tt.proposed, got)
		}
	}
}

func TestPlaceholders(t *testing.T) {
	p := "Cut the build time by [X%] for [N] teams, [X%] faster"
	if got := Placeholders(p); !slices.Equal(got, []string{"[X%]", "[N]"}) {
		t.Errorf("placeholders %v", got)
	}
	if !HasPlaceholder(p, "Cut the build time by 40% for [N] teams") || HasPlaceholder(p, "Cut the build time by 40% for 3 teams") {
		t.Error("HasPlaceholder")
	}
	if len(Placeholders("Uses [] and [a very long text that is not a placeholder at all, really]")) != 0 {
		t.Error("an empty or long bracket is a placeholder")
	}
}

func TestChecksFindWhatNeedsNoAI(t *testing.T) {
	if got := Checks(cvdoc.Sample()); len(got) != 0 {
		t.Errorf("the sample has findings: %+v", got)
	}
	d := cvdoc.Sample()
	d.Basics.Email, d.Basics.Phone, d.Basics.Location = "", "", cvdoc.Location{}
	d.Work[1].Highlights = nil
	d.Work[2].Highlights = []string{strings.Repeat("Wrote the booking module ", 9)}
	d.Education[0].StartDate, d.Education[0].EndDate = "", ""
	d.Volunteer[0].StartDate = ""
	d.Projects[0].StartDate = "2022-01-15"
	got := Checks(d)
	var codes []string
	for _, s := range got {
		codes = append(codes, s.Section+s.Field+":"+s.MessageCode)
	}
	want := []string{
		"basics/email:missing_email", "basics/phone:missing_phone", "basics/location:missing_location",
		"work/highlights:empty_highlights", "work/highlights/0:long_bullet", "education/end_date:missing_dates",
		"volunteer/start_date:missing_dates", ":mixed_date_precision",
	}
	if !slices.Equal(codes, want) {
		t.Errorf("checks\n%v\nwant\n%v", codes, want)
	}
	for _, s := range got {
		if s.Source != domain.SourceCheck || s.State != domain.SuggestionOpen || s.Proposed != nil {
			t.Errorf("check %+v", s)
		}
		applicable := s.MessageCode == CodeLongBullet || s.MessageCode == CodeMissingEmail || s.MessageCode == CodeMissingPhone
		if s.Applicable != applicable {
			t.Errorf("%s applicable %v", s.MessageCode, s.Applicable)
		}
	}
	if got[3].ItemID == nil || *got[3].ItemID != d.Work[1].ID || got[4].Original != d.Work[2].Highlights[0] {
		t.Errorf("addresses %+v %+v", got[3], got[4])
	}
}

func suggestion(itemID *string, field, kind, code string, proposed *string, rationale string) map[string]any {
	return map[string]any{"item_id": itemID, "field": field, "kind": kind, "message_code": code, "proposed": proposed, "rationale": rationale}
}

func str(s string) *string { return &s }

// The AI's answer is checked: unknown texts are left out, a proposal with a new number is removed,
// a placeholder is fine, the original is the CV's own text, repeats go.
func TestAnalyseChecksTheAIsSuggestions(t *testing.T) {
	if err := ai.CheckSchema(Schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	d := cvdoc.Sample()
	job := d.Work[0].ID.String()
	answer, _ := json.Marshal(map[string]any{"suggestions": []any{
		suggestion(str(job), "/highlights/2", "missing_metric", "add_metric", str("Mentored four engineers, raising team output by [X%]."), "A number shows the effect."),
		suggestion(str(job), "/highlights/1", "missing_metric", "add_metric", str("Introduced contract-first APIs for 14 services."), "Be specific."),
		suggestion(nil, "/headline", "vague", "be_specific", str("Senior Backend Engineer (payments)"), strings.Repeat("Long. ", 200)),
		suggestion(str(job), "/highlights/9", "typo", "fix_spelling", str("x"), "No such bullet."),
		suggestion(str(uuid.Must(uuid.NewV7()).String()), "/summary", "vague", "be_specific", nil, "No such item."),
		suggestion(str(job), "/company", "vague", "be_specific", str("Other"), "Not a field suggestions may change."),
		suggestion(str(job), "/highlights/2", "missing_metric", "add_metric", str("Again."), "A repeat."),
		suggestion(str(job), "/highlights/0", "duplicate", "remove_duplicate", str(""), "Says the same as the summary."),
		suggestion(str(job), "/summary", "other", "improve_wording", str("Card payments platform team of eight engineers."), "Same text."),
	}})
	fake := aitest.NewFake().On(Task, string(answer))
	items, dropped, err := Analyse(context.Background(), fake, d, "hu")
	if err != nil {
		t.Fatal(err)
	}
	if dropped.UnknownField != 3 || dropped.NewNumbers != 1 {
		t.Errorf("dropped %+v", dropped)
	}
	if len(items) != 5 {
		t.Fatalf("items %+v", items)
	}
	if s := items[0]; s.Original != d.Work[0].Highlights[2] || s.Proposed == nil || !strings.Contains(*s.Proposed, "[X%]") ||
		s.Section != "work" || s.Source != domain.SourceAI || !s.Applicable {
		t.Errorf("first %+v", s)
	}
	if items[1].Proposed != nil || items[1].Rationale == nil {
		t.Errorf("a proposal with a new number stayed: %+v", items[1])
	}
	if s := items[2]; s.ItemID != nil || s.Section != "basics" || len([]rune(*s.Rationale)) != MaxRationale {
		t.Errorf("headline %+v", s)
	}
	if s := items[3]; s.Proposed == nil || *s.Proposed != "" {
		t.Errorf("removing a bullet point is a proposal: %+v", s)
	}
	if s := items[4]; s.Proposed != nil {
		t.Errorf("a proposal equal to the text: %+v", s)
	}
	calls := fake.CallsFor(Task)
	var sent input
	if err := json.Unmarshal([]byte(calls[0].Messages[len(calls[0].Messages)-1].Text), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.ExplanationLanguage != "Hungarian" || sent.CVLanguage != "en" || len(sent.Texts) < 10 {
		t.Errorf("sent %+v", sent)
	}

	fake.Script(Task, aitest.QuotaExhausted())
	if _, _, err := Analyse(context.Background(), fake, d, "en"); err == nil {
		t.Error("no error")
	} else if entry, ok := ai.Code(err); !ok || entry != apierrors.AIQuotaExhausted {
		t.Errorf("err %v", err)
	}
}

func TestAcceptWritesTheFinalText(t *testing.T) {
	d := cvdoc.Sample()
	job := d.Work[0].ID
	open := func(field, original string, proposed *string) domain.Suggestion {
		return domain.Suggestion{Source: domain.SourceAI, ItemID: &job, Section: "work", Field: field, Original: original,
			Proposed: proposed, Applicable: true, State: domain.SuggestionOpen}
	}
	s := open("/highlights/2", d.Work[0].Highlights[2], str("Mentored [N] engineers; [N] now lead teams."))
	if err := Accept(&d, s, "Mentored [N] engineers; two now lead teams."); !errors.Is(err, ErrPlaceholder) {
		t.Errorf("placeholder left: %v", err)
	}
	if err := Accept(&d, s, "Mentored four engineers; two of them now lead their own teams."); err != nil {
		t.Fatal(err)
	}
	if d.Work[0].Highlights[2] != "Mentored four engineers; two of them now lead their own teams." {
		t.Errorf("highlight %q", d.Work[0].Highlights[2])
	}
	if err := Accept(&d, s, "Again"); !errors.Is(err, ErrOutdated) {
		t.Errorf("the text changed since: %v", err)
	}
	// An empty text removes a bullet point.
	if err := Accept(&d, open("/highlights/0", d.Work[0].Highlights[0], str("")), ""); err != nil || len(d.Work[0].Highlights) != 2 {
		t.Errorf("remove: %v %v", err, d.Work[0].Highlights)
	}
	email := domain.Suggestion{Source: domain.SourceCheck, Field: "/email", Section: "basics", Applicable: true, State: domain.SuggestionOpen}
	d.Basics.Email = ""
	if err := Accept(&d, email, "jordan@example.com"); err != nil || d.Basics.Email != "jordan@example.com" {
		t.Errorf("email: %v %q", err, d.Basics.Email)
	}
	if err := Accept(&d, domain.Suggestion{Field: "/location", Applicable: false}, "x"); !errors.Is(err, ErrNotApplicable) {
		t.Errorf("not applicable: %v", err)
	}
	gone := uuid.Must(uuid.NewV7())
	if err := Accept(&d, domain.Suggestion{ItemID: &gone, Field: "/summary", Applicable: true}, "x"); !errors.Is(err, ErrOutdated) {
		t.Errorf("an item that is gone: %v", err)
	}
}

func TestFieldsAddressEveryText(t *testing.T) {
	d := cvdoc.Sample()
	for _, f := range Fields(d) {
		got, ok := Current(d, f.ItemID, f.Pointer)
		if !ok || got != f.Text {
			t.Errorf("%v %s: %q %v", f.ItemID, f.Pointer, got, ok)
		}
	}
	if _, ok := Current(d, &d.Work[0].ID, "/highlights/01"); ok {
		t.Error("a pointer with a leading zero")
	}
}
