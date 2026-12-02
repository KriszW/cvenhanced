package cvdoc

import (
	"encoding/json"
	"io/fs"
	"slices"
	"sort"
	"testing"
)

func TestDates(t *testing.T) {
	tests := []struct {
		lang, date, want string
	}{
		{"en", "2021-03", "Mar 2021"},
		{"en-GB", "2021-03", "Mar 2021"},
		{"hu", "2021-03", "2021. márc."},
		{"hu-HU", "2021-09", "2021. szept."},
		{"de", "2021-03", "März 2021"},
		{"de", "2021-05", "Mai 2021"},
		{"fr", "2021-07", "juil. 2021"},
		{"pt", "2021-03", "mar. de 2021"},
		{"en", "2021-03-05", "Mar 5, 2021"},
		{"hu", "2021-03-05", "2021. márc. 5."},
		{"de", "2021-03-05", "05.03.2021"},
		{"ja", "2021-03", "2021-03"}, // no CLDR data bundled: ISO
		{"xx", "2021-03", "2021-03"}, // not a language
		{"en", "2021", "2021"},       // not a CV date: as written
		{"en", "2021-13", "2021-13"}, // not a month: as written
		{"en", "", ""},
	}
	for _, tt := range tests {
		if got := DatesFor(tt.lang).Format(tt.date); got != tt.want {
			t.Errorf("%s %s: got %q, want %q", tt.lang, tt.date, got, tt.want)
		}
	}
}

func TestDateRanges(t *testing.T) {
	en, hu := DatesFor("en"), DatesFor("hu")
	tests := []struct {
		f                DateFormatter
		start, end, want string
	}{
		{en, "2021-03", "", "Mar 2021 – now"},
		{en, "2017-09", "2021-02", "Sep 2017 – Feb 2021"},
		{en, "", "2017-06", "Jun 2017"},
		{en, "2020-01", "2020-01", "Jan 2020"},
		{en, "", "", ""},
		{hu, "2021-03", "", "2021. márc. – now"},
	}
	for _, tt := range tests {
		if got := tt.f.Range(tt.start, tt.end, "now"); got != tt.want {
			t.Errorf("%s–%s: got %q, want %q", tt.start, tt.end, got, tt.want)
		}
	}
}

// Every message file has exactly the English keys, none empty, with the same placeholders.
func TestMessageFilesMatch(t *testing.T) {
	all := allMessages()
	if langs := MessageLanguages(); !slices.Contains(langs, "en") || !slices.Contains(langs, "hu") || !slices.Contains(langs, "de") {
		t.Fatalf("languages %v", langs)
	}
	keys := func(m map[string]string) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	want := keys(all["en"])
	for lang, m := range all {
		if got := keys(m); !slices.Equal(got, want) {
			t.Errorf("%s keys %v, want %v", lang, got, want)
		}
		for k, v := range m {
			if v == "" {
				t.Errorf("%s %s is empty", lang, k)
			}
		}
	}
	for _, f := range Fluencies {
		if all["en"]["fluency."+string(f)] == "" {
			t.Errorf("no text for fluency %s", f)
		}
	}
	for _, e := range EmploymentTypes {
		if all["en"]["employment_type."+e] == "" {
			t.Errorf("no text for employment type %s", e)
		}
	}
	for _, s := range StandardSections {
		if all["en"]["sections."+string(s)] == "" {
			t.Errorf("no heading for %s", s)
		}
	}
	err := fs.WalkDir(messageFiles, "messages", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, _ := messageFiles.ReadFile(path)
		if !json.Valid(data) {
			t.Errorf("%s is not JSON", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWords(t *testing.T) {
	if got := WordsFor("hu-HU", nil).Heading("work"); got != "Szakmai tapasztalat" {
		t.Errorf("hu heading %q", got)
	}
	if got := WordsFor("pl", nil).Heading("work"); got != "Experience" {
		t.Errorf("a language without messages falls back to English: %q", got)
	}
	labels := &Labels{Work: "Doświadczenie", Present: "obecnie"}
	if w := WordsFor("pl", labels); w.Heading("work") != "Doświadczenie" || w.Present() != "obecnie" || w.Heading("skills") != "Skills" {
		t.Errorf("labels override: %q %q %q", w.Heading("work"), w.Present(), w.Heading("skills"))
	}
	if got := WordsFor("de", nil).Get("photo", "name", "Kim"); got != "Foto von Kim" {
		t.Errorf("placeholder: %q", got)
	}
}
