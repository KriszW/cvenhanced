package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// The cases of cleanText and cleanLine in extension/src/shared/listing.ts give the same result here.
func TestCleaningMirrorsTheExtension(t *testing.T) {
	text := []struct{ in, want string }{
		{"  a  \t b  ", "a b"},
		{"a\r\nb\rc", "a\nb\nc"},
		{"a \n  b", "a\nb"},
		{"a\n\n\n\nb", "a\n\nb"},
		{"a\u00a0\u2003\u200bb", "a b"},
		{"\ufeff\u2028 a \u3000", "a"},
		{"", ""},
	}
	for _, tt := range text {
		if got := CleanText(tt.in, 100); got != tt.want {
			t.Errorf("CleanText(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	line := []struct{ in, want string }{
		{"  Senior\n\tGo   Developer ", "Senior Go Developer"},
		{"a\u2029b", "a b"},
		{"   ", ""},
	}
	for _, tt := range line {
		if got := CleanLine(tt.in, 100); got != tt.want {
			t.Errorf("CleanLine(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	// Lengths and caps count UTF-16 code units, never splitting a character.
	if Len("é😀") != 3 || CleanLine("ab😀", 3) != "ab" || CleanLine("abc d", 4) != "abc" || CleanText("ab   cd", 3) != "ab" {
		t.Errorf("caps: %d %q %q %q", Len("é😀"), CleanLine("ab😀", 3), CleanLine("abc d", 4), CleanText("ab   cd", 3))
	}
	if CleanLine("a\xffb", 10) != "a\ufffdb" {
		t.Error("invalid UTF-8 is replaced")
	}
}

func TestHTTPAddresses(t *testing.T) {
	for in, want := range map[string]bool{
		"https://example.com/job":     true,
		"HTTP://Example.com":          true,
		" https://example.com ":       true,
		"https://@example.com/":       true,
		"https://user@example.com/":   false,
		"https://:pw@example.com/":    false,
		"ftp://example.com":           false,
		"javascript:alert(1)":         false,
		"mailto:jobs@example.com":     false,
		"https://":                    false,
		"/jobs/1":                     false,
		"example.com/job":             false,
		"":                            false,
		"https://exa mple.com/":       false,
		"http://[2001:db8::1]:8080/x": true,
	} {
		if got := IsHTTPURL(in); got != want {
			t.Errorf("IsHTTPURL(%q) = %v", in, got)
		}
	}
}

func TestAddressKeys(t *testing.T) {
	tests := []struct{ in, want string }{
		{"https://Boards.Example.com/acme/jobs/1", "boards.example.com/acme/jobs/1"},
		{"http://boards.example.com/acme/jobs/1/", "boards.example.com/acme/jobs/1"},
		{"https://boards.example.com:443/acme/jobs/1#apply", "boards.example.com/acme/jobs/1"},
		{"https://boards.example.com:8443/acme/jobs/1", "boards.example.com:8443/acme/jobs/1"},
		{"https://example.com/view?jk=abc&utm_source=x&fbclid=y&trk=z&gh_src=q", "example.com/view?jk=abc"},
		{"https://example.com/view?b=2&a=1", "example.com/view?a=1&b=2"},
		{"https://example.com/", "example.com"},
		{"https://example.com/Path/Case", "example.com/Path/Case"},
		{"http://[2001:db8::1]/x", "[2001:db8::1]/x"},
		{"ftp://example.com/x", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := AddressKey(tt.in); got != tt.want {
			t.Errorf("AddressKey(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if keys := AddressKeys("https://example.com/a?utm_source=x", "https://example.com/a/"); len(keys) != 1 {
		t.Errorf("one key for one page: %v", keys)
	}
	if DedupeKey("https://example.com/a", "") != "example.com/a" || DedupeKey("https://example.com/a", "https://example.com/c") != "example.com/c" {
		t.Error("dedupe key: canonical, else the address")
	}
}

func validRaw() RawCapture {
	title, lang, posted := "Go Developer", "en", "2026-11-20"
	return RawCapture{
		URL: "https://example.com/job", Source: "generic", Detection: "heuristic", Title: &title,
		DescriptionText: "Text", Requirements: []string{}, NiceToHave: []string{}, Responsibilities: []string{},
		Benefits: []string{}, ExtraInfo: []ExtraInfo{}, Language: &lang, PostedAt: &posted, Confidence: 0.5,
		CapturedAt: "2026-11-28T10:00:00.123Z",
	}
}

func ptr(s string) *string { return &s }

func TestParseCapture(t *testing.T) {
	c, err := ParseCapture(validRaw(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !c.PostedAt.Equal(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)) || c.CapturedAt.Nanosecond() != 123_000_000 || c.Title != "Go Developer" {
		t.Errorf("parsed %+v", c)
	}
	tests := []struct {
		name  string
		edit  func(r *RawCapture)
		field string
	}{
		{"empty url", func(r *RawCapture) { r.URL = "" }, "/url"},
		{"empty canonical url", func(r *RawCapture) { r.CanonicalURL = ptr("") }, "/canonical_url"},
		{"manual source", func(r *RawCapture) { r.Source = "manual" }, "/source"},
		{"language with spaces only", func(r *RawCapture) { r.Language = ptr("en us") }, "/language"},
		{"empty posting date", func(r *RawCapture) { r.PostedAt = ptr("") }, "/posted_at"},
		{"a date over 64 characters", func(r *RawCapture) { r.CapturedAt = "2026-11-28T10:00:00Z" + strings.Repeat(" ", 60) }, "/captured_at"},
		{"negative confidence", func(r *RawCapture) { r.Confidence = -0.1 }, "/confidence"},
		{"101 items", func(r *RawCapture) { r.NiceToHave = make([]string, 101) }, "/nice_to_have"},
	}
	for _, tt := range tests {
		r := validRaw()
		tt.edit(&r)
		_, err := ParseCapture(r, "/partial")
		var problems Problems
		if !errors.As(err, &problems) || len(problems) != 1 || problems[0].Field != "/partial"+tt.field {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
	// Whitespace-only optional text is dropped, as the extension drops it.
	r := validRaw()
	r.Language, r.Company = ptr("  "), ptr(" \n ")
	if c, err := ParseCapture(r, ""); err != nil || c.Language != "" || c.Company != "" {
		t.Errorf("%+v %v", c, err)
	}
	r = validRaw()
	r.DescriptionText = strings.Repeat("x", MaxDescription) + "   \n  "
	if _, err := ParseCapture(r, ""); err != nil {
		t.Errorf("60 000 characters after cleaning: %v", err)
	}
	r.DescriptionText = strings.Repeat("😀", MaxDescription/2+1)
	var tooLong *TextTooLong
	if _, err := ParseCapture(r, ""); !errors.As(err, &tooLong) || tooLong.Field != "/description_text" {
		t.Errorf("over the limit in UTF-16 units: %v", err)
	}
}

func listing() Listing {
	return Listing{
		Source: "generic", URL: "https://example.com/job", Detection: DetectionHeuristic, Confidence: 0.6, Status: StatusSaved,
		Content: Content{
			Title: "Go Developer", Company: "Acme", DescriptionText: "Short", Requirements: []string{"Go"},
			ExtraInfo: []ExtraInfo{{Label: "Team", Value: "Core"}},
		},
	}
}

func TestMergeRules(t *testing.T) {
	posted := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		base    func(l *Listing)
		capture Capture
		check   func(l Listing) bool
		changed string
	}{
		{"nothing new", nil, Capture{Content: Content{Title: "Go Dev", Requirements: []string{"Rust"}}}, func(l Listing) bool {
			return l.Title == "Go Developer" && l.Requirements[0] == "Go"
		}, ""},
		{"a blank field never blanks", nil, Capture{Content: Content{}}, func(l Listing) bool { return l.Company == "Acme" }, ""},
		{"the longer text wins", nil, Capture{Content: Content{Title: "Senior Go Developer", DescriptionText: "A longer description"}}, func(l Listing) bool {
			return l.Title == "Senior Go Developer" && l.DescriptionText == "A longer description"
		}, "title,description_text"},
		{"an edited field stays", func(l *Listing) { l.EditedFields = []string{FieldTitle, FieldRequirements} },
			Capture{Content: Content{Title: "Senior Go Developer", Requirements: []string{"Go", "SQL"}}}, func(l Listing) bool {
				return l.Title == "Go Developer" && len(l.Requirements) == 1
			}, ""},
		{"the longer list wins", nil, Capture{Content: Content{Requirements: []string{"Go", "SQL"}, Benefits: []string{"Bonus"}}}, func(l Listing) bool {
			return len(l.Requirements) == 2 && len(l.Benefits) == 1
		}, "requirements,benefits"},
		{"new labels join, known labels stay", nil, Capture{Content: Content{ExtraInfo: []ExtraInfo{{Label: "TEAM", Value: "Other"}, {Label: "Contract", Value: "Permanent"}}}}, func(l Listing) bool {
			return len(l.ExtraInfo) == 2 && l.ExtraInfo[0].Value == "Core"
		}, "extra_info"},
		{"missing values are filled, present ones kept", func(l *Listing) { l.Language = "hu" },
			Capture{CanonicalURL: "https://example.com/c", Content: Content{Language: "en", WorkplaceType: "remote", PostedAt: &posted}}, func(l Listing) bool {
				return l.CanonicalURL == "https://example.com/c" && l.Language == "hu" && l.WorkplaceType == "remote" && l.PostedAt.Equal(posted)
			}, "canonical_url,workplace_type,posted_at"},
		{"a surer detection and a site source win", nil, Capture{Source: "lever", Detection: DetectionSite, Confidence: 1}, func(l Listing) bool {
			return l.Source == "lever" && l.Detection == DetectionSite && l.Confidence == 1
		}, "confidence,detection,source"},
		{"a manual listing keeps its source and detection", func(l *Listing) { l.Source, l.Detection, l.Confidence = SourceManual, DetectionManual, 1 },
			Capture{Source: "lever", Detection: DetectionSite, Confidence: 1}, func(l Listing) bool {
				return l.Source == SourceManual && l.Detection == DetectionManual
			}, ""},
	}
	for _, tt := range tests {
		l := listing()
		if tt.base != nil {
			tt.base(&l)
		}
		before := strings.Join(l.Requirements, ",")
		merged, changed := Merge(l, tt.capture)
		if !tt.check(merged) || strings.Join(changed, ",") != tt.changed {
			t.Errorf("%s: %+v changed %v", tt.name, merged, changed)
		}
		if strings.Join(l.Requirements, ",") != before {
			t.Errorf("%s: the saved listing was changed in place", tt.name)
		}
	}
}

func TestStatusTransitions(t *testing.T) {
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	at := now.Add(-48 * time.Hour)
	tests := []struct {
		from, to Status
		restore  bool
		at       time.Time
		changed  bool
		err      error
	}{
		{StatusSaved, StatusApplied, false, at, true, nil},
		{StatusOffer, StatusSaved, false, at, true, nil},
		{StatusRejected, StatusInterviewing, false, at, true, nil},
		{StatusApplied, StatusApplied, false, at, false, nil},
		{StatusApplied, StatusArchived, false, at, true, nil},
		{StatusArchived, StatusArchived, false, at, false, nil},
		{StatusArchived, StatusSaved, false, at, false, ErrArchived},
		{StatusArchived, StatusApplied, true, at, true, nil},
		{StatusSaved, StatusApplied, false, now.Add(ClockSkew), true, nil},
		{StatusSaved, StatusApplied, false, now.Add(ClockSkew + time.Second), false, ErrFutureTime},
	}
	for _, tt := range tests {
		l := listing()
		l.Status = tt.from
		out, changed, err := Transition(l, tt.to, tt.at, now, tt.restore)
		if changed != tt.changed || !errors.Is(err, tt.err) {
			t.Errorf("%s -> %s (restore %v): changed %v, err %v", tt.from, tt.to, tt.restore, changed, err)
			continue
		}
		if changed && (out.Status != tt.to || (tt.to == StatusApplied) != (out.AppliedAt != nil)) {
			t.Errorf("%s -> %s: %+v", tt.from, tt.to, out)
		}
	}
	for _, s := range Statuses {
		if !s.Valid() {
			t.Errorf("%s", s)
		}
	}
	if Status("hired").Valid() {
		t.Error("hired is no status")
	}
}

func TestApplyEdit(t *testing.T) {
	l := listing()
	notes, deadline, title := "  Call back\r\nMonday  ", "2026-12-15", " Lead Go Developer "
	out, changed, err := ApplyEdit(l, Edit{Notes: &notes, Deadline: &deadline, Title: &title})
	if err != nil || out.Notes != "Call back\nMonday" || out.Deadline.Format(time.DateOnly) != deadline || out.Title != "Lead Go Developer" {
		t.Fatalf("%+v %v", out, err)
	}
	if strings.Join(changed, ",") != "title,notes,deadline" || strings.Join(out.EditedFields, ",") != "title" || len(l.EditedFields) != 0 {
		t.Errorf("changed %v edited %v", changed, out.EditedFields)
	}
	same := "Lead Go Developer"
	if _, changed, _ := ApplyEdit(out, Edit{Title: &same, Deadline: &deadline}); len(changed) != 0 {
		t.Errorf("no change: %v", changed)
	}
	empty := ""
	if out, changed, _ := ApplyEdit(out, Edit{Deadline: &empty}); out.Deadline != nil || len(changed) != 1 {
		t.Errorf("clear the deadline: %v", changed)
	}
	bad := []Edit{{Title: &empty}, {URL: &empty}, {Deadline: ptr("2026-13-01")}, {WorkplaceType: ptr("office")}, {Language: ptr("e")}}
	for _, e := range bad {
		if _, _, err := ApplyEdit(l, e); err == nil {
			t.Errorf("accepted %+v", e)
		}
	}
}
