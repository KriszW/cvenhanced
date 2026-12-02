package domain

import (
	"math"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

func TestPatterns(t *testing.T) {
	tests := []struct {
		spec, text string
		want       bool
	}{
		{"first name", "Your first name", true},
		{"first name", "First-name", true},
		{"first name", "Name first", false},
		{"=name", "Name *", true},
		{"=name", "Company name", false},
		{"telefon*", "Telefonszám", true},
		{"telefon*", "Mobiltelefon", false},
		{"years+experience", "Experience (years)", true},
		{"years+experience", "Experience", false},
		{"vezeteknev*", "Vezetékneve", true},
		{"strasse*", "Straße", true},
	}
	for _, tt := range tests {
		if got := P(tt.spec).Match(Tokens(tt.text)); got != tt.want {
			t.Errorf("P(%q).Match(%q) = %v", tt.spec, tt.text, got)
		}
	}
	if got := AttrTokens("jobApplication[first_name]"); len(got) != 4 || got[1] != "application" || got[2] != "first" {
		t.Errorf("AttrTokens %v", got)
	}
}

func TestYesNoOptions(t *testing.T) {
	tests := []struct {
		label   string
		yes, ok bool
	}{
		{"Yes", true, true}, {"No", false, true}, {"Igen", true, true}, {"Nem", false, true}, {"Ja", true, true},
		{"Nein", false, true}, {"Yes, I am authorized", true, true}, {"No, I am not", false, true},
		{"I will require sponsorship", true, true}, {"I do not require sponsorship", false, true},
		{"I don't need a visa", false, true}, {"Ich benötige kein Visum", false, true}, {"Rendelkezem", true, true},
		{"Nem rendelkezem", false, true}, {"Maybe", false, false}, {"Hungary", false, false},
	}
	for _, tt := range tests {
		yes, ok := YesNoOf(Option{Label: tt.label})
		if yes != tt.yes || ok != tt.ok {
			t.Errorf("YesNoOf(%q) = %v, %v", tt.label, yes, ok)
		}
	}
	if yes, ok := YesNoOf(Option{Value: "true", Label: ""}); !yes || !ok {
		t.Error("value true")
	}
}

func TestPlaceholders(t *testing.T) {
	for _, o := range []Option{{"", "Select..."}, {"", "-- Please select --"}, {"", "Choose one"}, {"", "Válassz"},
		{"", "Bitte wählen"}, {"", ""}, {"0", "-"}} {
		if !isPlaceholder(o) {
			t.Errorf("%+v is a placeholder", o)
		}
	}
	for _, o := range []Option{{"1", "Yes"}, {"", "None"}, {"HU", "Hungary"}, {"x", "Select Systems Ltd. (former employer)"}} {
		if isPlaceholder(o) {
			t.Errorf("%+v is a choice", o)
		}
	}
}

func TestRanges(t *testing.T) {
	tests := []struct {
		label string
		v     float64
		want  float64
	}{
		{"0-2 years", 1, 1}, {"0-2 years", 3, 0}, {"10+ years", 10, 1}, {"10+ years", 25, 1}, {"More than 10", 10, 0},
		{"More than 10", 11, 1}, {"Less than 1 year", 0, 1}, {"Less than 1 year", 1, 0}, {"Up to 2 years", 2, 1},
		{"1 – 3", 3, 0.9}, {"3 to 5", 3, 1}, {"7", 7, 1}, {"7", 8, 0},
		{"€40k – €55k", 55000, 0.9}, {"€55k – €70k", 65000, 1}, {"€70k+", 65000, 0}, {"40,000 - 60,000 USD", 50000, 1},
		{"20 000 000 – 25 000 000 Ft", 24000000, 1}, {"500 ezer Ft felett", 600000, 1}, {"über 5 Jahre", 6, 1},
		{"ab 3 Jahren", 3, 1}, {"Experienced", 3, 0},
	}
	for _, tt := range tests {
		if got := rangeScore(Option{Label: tt.label}, tt.v); got != tt.want {
			t.Errorf("rangeScore(%q, %v) = %v, want %v", tt.label, tt.v, got, tt.want)
		}
	}
}

func TestDurations(t *testing.T) {
	tests := []struct {
		label    string
		from, to float64
		ok       bool
	}{
		{"Immediately", 0, 0, true}, {"2 weeks", 14, 14, true}, {"1 month", 30, 30, true}, {"1-2 months", 30, 60, true},
		{"3 hónap", 90, 90, true}, {"Azonnal", 0, 0, true}, {"4 Wochen", 28, 28, true}, {"30 nap", 30, 30, true},
		{"More than 3 months", 90, math.Inf(1), true}, {"Negotiable", 0, 0, false},
	}
	for _, tt := range tests {
		r, ok := durationDays(tt.label)
		if ok != tt.ok || (ok && (r.from != tt.from || r.to != tt.to)) {
			t.Errorf("durationDays(%q) = %+v %v", tt.label, r, ok)
		}
	}
}

func TestCountries(t *testing.T) {
	for in, want := range map[string]string{"HU": "HU", "hu": "HU", "HUN": "HU", "Hungary": "HU", "Magyarország": "HU",
		"Ungarn": "HU", "Germany": "DE", "Deutschland": "DE", "Németország": "DE", "United Kingdom": "GB", "UK": "GB",
		"USA": "US", "EU": "EU", "European Union": "EU", "EEA": "EEA", "Atlantis": ""} {
		if got := CountryCode(in); got != want {
			t.Errorf("CountryCode(%q) = %q, want %q", in, got, want)
		}
	}
	for text, want := range map[string]string{
		"Are you legally authorized to work in the United States?": "US",
		"Are you authorized to work in the US?":                    "US",
		"Will you require us to sponsor a visa?":                   "",
		"Dolgozhatsz Magyarországon?":                              "HU",
		"Arbeitserlaubnis für Österreich":                          "AT",
		"Are you eligible to work in the EU?":                      "EU",
		"Budapest, Hungary":                                        "HU",
	} {
		got := CountriesIn(text)
		first := ""
		if len(got) > 0 {
			first = got[0]
		}
		if first != want {
			t.Errorf("CountriesIn(%q) = %v, want %q", text, got, want)
		}
	}
	for _, tt := range []struct {
		region, target  string
		covers, certain bool
	}{
		{"EU", "DE", true, true}, {"EU", "US", false, true}, {"EU", "EU", true, true}, {"EEA", "NO", true, true},
		{"EU", "NO", false, true}, {"HU", "HU", true, true}, {"HU", "EU", true, false}, {"HU", "DE", false, true},
	} {
		covers, certain := RegionCovers(tt.region, tt.target)
		if covers != tt.covers || certain != tt.certain {
			t.Errorf("RegionCovers(%s, %s) = %v, %v", tt.region, tt.target, covers, certain)
		}
	}
	if got := CountryName("HU", "hu"); got != "Magyarország" {
		t.Errorf("CountryName %q", got)
	}
}

func TestPhones(t *testing.T) {
	tests := []struct {
		in, country, code, national string
	}{
		{"+36 1 555 0100", "", "36", "1 555 0100"},
		{"+3615550100", "", "36", "15550100"},
		{"0036 1 555 0100", "", "36", "1 555 0100"},
		{"+1 (555) 010-0100", "", "1", "(555) 010-0100"},
		{"+44 20 7946 0000", "", "44", "20 7946 0000"},
		{"+420 601 123 456", "", "420", "601 123 456"},
		{"+4202601123456", "", "420", "2601123456"},
		{"06 30 555 0100", "HU", "36", "06 30 555 0100"},
		{"555 0100", "", "", "555 0100"},
	}
	for _, tt := range tests {
		p := ParsePhone(tt.in, tt.country)
		if p.CallingCode != tt.code || p.National != tt.national {
			t.Errorf("ParsePhone(%q) = %+v", tt.in, p)
		}
	}
	if s := callingCodeScore(Option{Value: "HU", Label: "Hungary"}, "36", "HU"); s < 0.9 {
		t.Errorf("own country code %v", s)
	}
	if s := callingCodeScore(Option{Value: "x", Label: "Germany (+49)"}, "36", "HU"); s != 0 {
		t.Errorf("another code %v", s)
	}
}

func TestLevels(t *testing.T) {
	for label, want := range map[string]int{"A2": levelA2, "B2 - Upper intermediate": levelB2, "C1": levelC1, "Native": levelNative,
		"Anyanyelvi": levelNative, "Felsőfok": levelC1, "Középfok": levelB2, "Alapfok": levelA2, "Fließend": levelC1,
		"Grundkenntnisse": levelA2, "Verhandlungssicher": levelC2, "Basic": levelA2, "Fluent": levelC1, "Conversational": levelB2} {
		if got, ok := LanguageLevelOf(label); !ok || got != want {
			t.Errorf("LanguageLevelOf(%q) = %d, %v; want %d", label, got, ok, want)
		}
	}
	for text, want := range map[string]int{"MSc": eduMaster, "Master of Science": eduMaster, "BSc": eduBachelor, "PhD": eduDoctorate,
		"High school diploma": eduSecondary, "Érettségi": eduSecondary, "Egyetemi diploma": eduMaster, "Abitur": eduSecondary} {
		if got, ok := EducationLevelOf(text); !ok || got != want {
			t.Errorf("EducationLevelOf(%q) = %d, %v; want %d", text, got, ok, want)
		}
	}
	for name, want := range map[string]string{"English": "en", "angol": "en", "Englisch": "en", "Hungarian": "hu",
		"Deutsch": "de", "German": "de", "Klingon": ""} {
		if got, _ := LanguageCode(name); got != want {
			t.Errorf("LanguageCode(%q) = %q, want %q", name, got, want)
		}
	}
}

// Years of experience come from the work dates: overlaps once, the current job to today, whole
// years cut down; nothing without a readable start.
func TestYearsOfExperience(t *testing.T) {
	today := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	job := func(start, end string) cvdoc.WorkItem { return cvdoc.WorkItem{StartDate: start, EndDate: end} }
	tests := []struct {
		name  string
		work  []cvdoc.WorkItem
		years int
		ok    bool
	}{
		{"none", nil, 0, false},
		{"one finished", []cvdoc.WorkItem{job("2018-01", "2020-12")}, 3, true},
		{"current", []cvdoc.WorkItem{job("2020-12", "")}, 6, true},
		{"overlap counts once", []cvdoc.WorkItem{job("2018-01", "2021-12"), job("2020-01", "2022-12")}, 5, true},
		{"gap", []cvdoc.WorkItem{job("2010-01", "2010-12"), job("2020-01", "2020-12")}, 2, true},
		{"just under", []cvdoc.WorkItem{job("2019-01", "2020-11")}, 1, true},
		{"days", []cvdoc.WorkItem{job("2019-01-15", "2021-01-10")}, 2, true},
		{"unreadable start", []cvdoc.WorkItem{job("sometime", "")}, 0, false},
		{"future end", []cvdoc.WorkItem{job("2025-11", "2030-01")}, 1, true},
		{"the sample", cvdoc.Sample().Work, 10, true},
	}
	for _, tt := range tests {
		years, ok := YearsOfExperience(tt.work, today)
		if years != tt.years || ok != tt.ok {
			t.Errorf("%s: %d %v, want %d %v", tt.name, years, ok, tt.years, tt.ok)
		}
	}
	jobs := WorkByRecency([]cvdoc.WorkItem{job("2010-01", "2012-01"), job("2015-01", ""), job("2012-02", "2014-12")})
	if jobs[0].StartDate != "2015-01" || jobs[1].StartDate != "2012-02" {
		t.Errorf("by recency %+v", jobs)
	}
}

func TestDateText(t *testing.T) {
	for placeholder, want := range map[string]string{"MM/DD/YYYY": "02/01/2027", "DD/MM/YYYY": "01/02/2027",
		"TT.MM.JJJJ": "01.02.2027", "ÉÉÉÉ.HH.NN": "2027.02.01.", "MM/YYYY": "02/2027", "YYYY": "2027", "": "Feb 1, 2027"} {
		if got := formatDateText("2027-02-01", placeholder, "en"); got != want {
			t.Errorf("formatDateText(%q) = %q, want %q", placeholder, got, want)
		}
	}
}
