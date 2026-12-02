package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/money"
)

var testToday = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

// testProfile is a fictional saved application profile.
func testProfile() contracts.ApplicationProfile {
	days := 30
	return contracts.ApplicationProfile{
		Contact: contracts.ProfileContact{GivenName: "Alex", FamilyName: "Example", Email: "alex@example.com", Phone: "+36 1 555 0100",
			Address: contracts.PostalAddress{Street: "1 Example Street", PostalCode: "1011", City: "Budapest", Region: "Pest", CountryCode: "HU"}},
		Links: contracts.ProfileLinks{LinkedIn: "https://www.linkedin.com/in/alex-example", GitHub: "https://github.com/alex-example",
			Portfolio: "https://alex.example.com", Other: []contracts.ProfileLink{{Label: "Blog", URL: "https://blog.example.com"}}},
		WorkAuthorisation: contracts.WorkAuthorisation{AuthorisedRegions: []string{"EU"}, VisaStatus: "EU citizen"},
		Salary: &contracts.SalaryExpectation{Amount: money.Money{AmountMinor: 6500000, Currency: "EUR"}, Period: contracts.SalaryYear,
			Negotiable: true},
		NoticePeriodDays: &days,
		EarliestStart:    "2027-02-01",
		Relocation:       contracts.Relocation{Willing: true, Regions: []string{}},
		RemotePreference: contracts.RemoteHybrid,
		DrivingLicence:   contracts.DrivingLicence{Has: true, Categories: []string{"B"}},
		References:       []contracts.ProfileReference{},
	}
}

func testFacts(lang string) *Facts {
	cv := cvdoc.Sample()
	return &Facts{Profile: testProfile(), ProfileSaved: true, MainCV: &cv, Language: lang, Today: testToday}
}

func yesNo() []Option {
	return []Option{{Value: "", Label: "Select..."}, {Value: "1", Label: "Yes"}, {Value: "0", Label: "No"}}
}

type want struct {
	action Action
	value  string // text (set), option value (select), "true"/"false" (check), joined option values (check on a group)
	source Source
	reason Reason
	review bool
}

func fillsByKey(fields []Field, fx *Facts) map[string]Fill {
	out := map[string]Fill{}
	for _, m := range MapFields(fields, fx) {
		out[m.Field.Key] = m.Fill
	}
	return out
}

func checkFill(t *testing.T, name string, got Fill, w want) {
	t.Helper()
	var value string
	switch got.Action {
	case ActionSet:
		value = got.Value
	case ActionSelect:
		if got.OptionValue != nil {
			value = *got.OptionValue
		}
	case ActionCheck:
		if got.Checked != nil {
			value = map[bool]string{true: "true", false: "false"}[*got.Checked]
		} else {
			value = strings.Join(got.OptionValues, ",")
		}
	}
	if got.Action != w.action || value != w.value || (w.source != "" && got.Source != w.source) || got.Reason != w.reason ||
		got.NeedsReview != w.review {
		t.Errorf("%s: got %s %q source %s reason %q review %v; want %s %q source %s reason %q review %v", name, got.Action, value,
			got.Source, got.Reason, got.NeedsReview, w.action, w.value, w.source, w.reason, w.review)
	}
}

// Every mapping rule, field by field: the profile and the CV fill what they know, with the label
// in English, Hungarian or German, the attributes, or the autocomplete token.
func TestProfileAndCVMapping(t *testing.T) {
	tests := []struct {
		name  string
		lang  string
		field Field
		want  want
	}{
		// Names.
		{"first name", "en", Field{Label: "First name"}, want{ActionSet, "Alex", SourceProfile, "", false}},
		{"last name", "en", Field{Label: "Last name"}, want{ActionSet, "Example", SourceProfile, "", false}},
		{"given name autocomplete", "en", Field{Label: "", Autocomplete: "given-name"}, want{ActionSet, "Alex", SourceProfile, "", false}},
		{"section-prefixed autocomplete", "en", Field{Label: "", Autocomplete: "section-x family-name"}, want{ActionSet, "Example", SourceProfile, "", false}},
		{"name attribute", "en", Field{Name: "job_application[first_name]"}, want{ActionSet, "Alex", SourceProfile, "", false}},
		{"camel case id", "en", Field{IDAttr: "lastName"}, want{ActionSet, "Example", SourceProfile, "", false}},
		{"placeholder only", "en", Field{Placeholder: "Email address", Type: TypeEmail}, want{ActionSet, "alex@example.com", SourceProfile, "", false}},
		{"full name", "en", Field{Label: "Full name"}, want{ActionSet, "Alex Example", SourceProfile, "", false}},
		{"name alone", "en", Field{Label: "Name *"}, want{ActionSet, "Alex Example", SourceProfile, "", false}},
		{"full name hungarian order", "hu", Field{Label: "Teljes név"}, want{ActionSet, "Example Alex", SourceProfile, "", false}},
		{"first and last name", "en", Field{Label: "First and last name"}, want{ActionSet, "Alex Example", SourceProfile, "", false}},
		{"preferred name is reviewed", "en", Field{Label: "Preferred name"}, want{ActionSet, "Alex", SourceProfile, "", true}},
		{"middle name", "en", Field{Label: "Middle name"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		{"hu vezeteknev", "hu", Field{Label: "Vezetéknév"}, want{ActionSet, "Example", SourceProfile, "", false}},
		{"hu keresztnev", "hu", Field{Label: "Keresztnév"}, want{ActionSet, "Alex", SourceProfile, "", false}},
		{"hu nev", "hu", Field{Label: "Név"}, want{ActionSet, "Example Alex", SourceProfile, "", false}},
		{"de vorname", "de", Field{Label: "Vorname"}, want{ActionSet, "Alex", SourceProfile, "", false}},
		{"de nachname", "de", Field{Label: "Nachname"}, want{ActionSet, "Example", SourceProfile, "", false}},
		{"de vor- und nachname", "de", Field{Label: "Vor- und Nachname"}, want{ActionSet, "Alex Example", SourceProfile, "", false}},
		// Contact.
		{"email", "en", Field{Label: "Email", Type: TypeEmail}, want{ActionSet, "alex@example.com", SourceProfile, "", false}},
		{"confirm email", "en", Field{Label: "Confirm email", Type: TypeEmail}, want{ActionSet, "alex@example.com", SourceProfile, "", false}},
		{"email by type", "en", Field{Label: "Where can we reach you", Type: TypeEmail}, want{ActionSet, "alex@example.com", SourceProfile, "", false}},
		{"hu email", "hu", Field{Label: "E-mail cím"}, want{ActionSet, "alex@example.com", SourceProfile, "", false}},
		{"de email", "de", Field{Label: "E-Mail-Adresse"}, want{ActionSet, "alex@example.com", SourceProfile, "", false}},
		{"phone", "en", Field{Label: "Phone", Type: TypeTel}, want{ActionSet, "+36 1 555 0100", SourceProfile, "", false}},
		{"mobile number", "en", Field{Label: "Mobile number"}, want{ActionSet, "+36 1 555 0100", SourceProfile, "", false}},
		{"hu telefonszam", "hu", Field{Label: "Telefonszám"}, want{ActionSet, "+36 1 555 0100", SourceProfile, "", false}},
		{"de telefonnummer", "de", Field{Label: "Telefonnummer"}, want{ActionSet, "+36 1 555 0100", SourceProfile, "", false}},
		{"phone national autocomplete", "en", Field{Label: "Number", Autocomplete: "tel-national"}, want{ActionSet, "1 555 0100", SourceProfile, "", false}},
		{"calling code text", "en", Field{Label: "Country code"}, want{ActionSet, "+36", SourceProfile, "", false}},
		{"calling code select", "en", Field{Label: "Country code", Type: TypeSelect, Options: []Option{{"US", "United States (+1)"},
			{"HU", "Hungary (+36)"}, {"DE", "Germany (+49)"}}}, want{ActionSelect, "HU", SourceProfile, "", false}},
		{"calling code by value", "en", Field{Label: "Dial code", Type: TypeSelect, Options: []Option{{"+1", "+1"}, {"+36", "+36"}}},
			want{ActionSelect, "+36", SourceProfile, "", false}},
		// Address.
		{"street", "en", Field{Label: "Address line 1"}, want{ActionSet, "1 Example Street", SourceProfile, "", false}},
		{"address line 2", "en", Field{Label: "Address line 2"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		{"city", "en", Field{Label: "City"}, want{ActionSet, "Budapest", SourceProfile, "", false}},
		{"postal code", "en", Field{Label: "Postal code"}, want{ActionSet, "1011", SourceProfile, "", false}},
		{"zip", "en", Field{Label: "ZIP"}, want{ActionSet, "1011", SourceProfile, "", false}},
		{"state", "en", Field{Label: "State/Province"}, want{ActionSet, "Pest", SourceProfile, "", false}},
		{"country text", "en", Field{Label: "Country"}, want{ActionSet, "Hungary", SourceProfile, "", false}},
		{"country text hu", "hu", Field{Label: "Ország"}, want{ActionSet, "Magyarország", SourceProfile, "", false}},
		{"country text de", "de", Field{Label: "Land"}, want{ActionSet, "Ungarn", SourceProfile, "", false}},
		{"country by code", "en", Field{Label: "Country", Type: TypeSelect, Options: []Option{{"", "Choose a country"}, {"DE", "Germany"},
			{"HU", "Hungary"}}}, want{ActionSelect, "HU", SourceProfile, "", false}},
		{"country by name", "en", Field{Label: "Country", Type: TypeSelect, Options: []Option{{"1", "Germany"}, {"2", "Hungary"}}},
			want{ActionSelect, "2", SourceProfile, "", false}},
		{"country by alpha-3", "en", Field{Label: "Country", Type: TypeSelect, Options: []Option{{"DEU", "DEU"}, {"HUN", "HUN"}}},
			want{ActionSelect, "HUN", SourceProfile, "", false}},
		{"country by hungarian name", "hu", Field{Label: "Ország", Type: TypeSelect, Options: []Option{{"a", "Németország"},
			{"b", "Magyarország"}}}, want{ActionSelect, "b", SourceProfile, "", false}},
		{"country autocomplete", "en", Field{Label: "Where", Autocomplete: "country", Type: TypeSelect, Options: []Option{{"HU", "Hungary"}}},
			want{ActionSelect, "HU", SourceProfile, "", false}},
		{"address alone", "en", Field{Label: "Address"}, want{ActionSet, "1 Example Street, 1011 Budapest, Pest, Hungary", SourceProfile, "", false}},
		{"location", "en", Field{Label: "Location"}, want{ActionSet, "Budapest, Hungary", SourceProfile, "", false}},
		{"location question", "en", Field{Label: "Where are you based?"}, want{ActionSet, "Budapest, Hungary", SourceProfile, "", false}},
		{"hu iranyitoszam", "hu", Field{Label: "Irányítószám"}, want{ActionSet, "1011", SourceProfile, "", false}},
		{"hu telepules", "hu", Field{Label: "Település"}, want{ActionSet, "Budapest", SourceProfile, "", false}},
		{"hu utca", "hu", Field{Label: "Utca, házszám"}, want{ActionSet, "1 Example Street", SourceProfile, "", false}},
		{"de strasse", "de", Field{Label: "Straße und Hausnummer"}, want{ActionSet, "1 Example Street", SourceProfile, "", false}},
		{"de plz", "de", Field{Label: "PLZ"}, want{ActionSet, "1011", SourceProfile, "", false}},
		{"de ort", "de", Field{Label: "Ort"}, want{ActionSet, "Budapest", SourceProfile, "", false}},
		{"de plz ort", "de", Field{Label: "PLZ / Ort"}, want{ActionSet, "1011 Budapest", SourceProfile, "", false}},
		// Links.
		{"linkedin", "en", Field{Label: "LinkedIn Profile", Type: TypeURL}, want{ActionSet, "https://www.linkedin.com/in/alex-example", SourceProfile, "", false}},
		{"linkedin question", "en", Field{Label: "Please share the URL of your LinkedIn profile here"}, want{ActionSet, "https://www.linkedin.com/in/alex-example", SourceProfile, "", false}},
		{"github", "en", Field{Label: "GitHub URL"}, want{ActionSet, "https://github.com/alex-example", SourceProfile, "", false}},
		{"portfolio", "en", Field{Label: "Portfolio"}, want{ActionSet, "https://alex.example.com", SourceProfile, "", false}},
		{"website", "en", Field{Label: "Website"}, want{ActionSet, "https://alex.example.com", SourceProfile, "", false}},
		{"hu weboldal", "hu", Field{Label: "Weboldal"}, want{ActionSet, "https://alex.example.com", SourceProfile, "", false}},
		{"blog", "en", Field{Label: "Blog"}, want{ActionSet, "https://blog.example.com", SourceProfile, "", false}},
		{"other website", "en", Field{Label: "Other website"}, want{ActionSet, "https://blog.example.com", SourceProfile, "", false}},
		{"twitter unknown", "en", Field{Label: "Twitter"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		// Work.
		{"current company", "en", Field{Label: "Current company"}, want{ActionSet, "Example Payments Ltd.", SourceCV, "", false}},
		{"current title", "en", Field{Label: "Current title"}, want{ActionSet, "Senior Backend Engineer", SourceCV, "", false}},
		{"job title", "en", Field{Label: "Job title"}, want{ActionSet, "Senior Backend Engineer", SourceCV, "", false}},
		{"organization autocomplete", "en", Field{Label: "", Autocomplete: "organization"}, want{ActionSet, "Example Payments Ltd.", SourceCV, "", false}},
		{"hu jelenlegi munkaltato", "hu", Field{Label: "Jelenlegi munkáltató"}, want{ActionSet, "Example Payments Ltd.", SourceCV, "", false}},
		{"de aktueller arbeitgeber", "de", Field{Label: "Aktueller Arbeitgeber"}, want{ActionSet, "Example Payments Ltd.", SourceCV, "", false}},
		{"de berufsbezeichnung", "de", Field{Label: "Berufsbezeichnung"}, want{ActionSet, "Senior Backend Engineer", SourceCV, "", false}},
		{"title outside a work section", "en", Field{Label: "Title"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		{"why the company", "en", Field{Label: "Why do you want to join our company and what would you bring to the team?", Type: TypeTextarea},
			want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		{"years of experience", "en", Field{Label: "Years of experience", Type: TypeNumber}, want{ActionSet, "10", SourceCV, ReasonDerivedValue, false}},
		{"years question", "en", Field{Label: "How many years of professional experience do you have?"}, want{ActionSet, "10", SourceCV, ReasonDerivedValue, false}},
		{"years ranges", "en", Field{Label: "Total years of experience", Type: TypeSelect, Options: []Option{{"", "Select"},
			{"a", "0-2 years"}, {"b", "3-5 years"}, {"c", "6-9 years"}, {"d", "10+ years"}}}, want{ActionSelect, "d", SourceCV, ReasonDerivedValue, false}},
		{"years of one skill", "en", Field{Label: "Years of experience with Go", Type: TypeNumber}, want{ActionSkip, "", SourceNone, ReasonNoData, true}},
		{"hu evek", "hu", Field{Label: "Hány év szakmai tapasztalattal rendelkezel?"}, want{ActionSet, "10", SourceCV, ReasonDerivedValue, false}},
		{"de jahre", "de", Field{Label: "Jahre Berufserfahrung", Type: TypeNumber}, want{ActionSet, "10", SourceCV, ReasonDerivedValue, false}},
		{"applied position without listing", "en", Field{Label: "Position applied for"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		// Education.
		{"school", "en", Field{Label: "School"}, want{ActionSet, "Example University of Technology", SourceCV, "", false}},
		{"university", "en", Field{Label: "University"}, want{ActionSet, "Example University of Technology", SourceCV, "", false}},
		{"degree", "en", Field{Label: "Degree"}, want{ActionSet, "MSc", SourceCV, "", false}},
		{"degree select", "en", Field{Label: "Degree", Type: TypeSelect, Options: []Option{{"ba", "Bachelor's Degree"}, {"ma", "Master's Degree"}}},
			want{ActionSelect, "ma", SourceCV, "", true}},
		{"field of study", "en", Field{Label: "Field of study"}, want{ActionSet, "Computer Science", SourceCV, "", false}},
		{"education level", "en", Field{Label: "Highest level of education", Type: TypeSelect, Options: []Option{{"1", "High school"},
			{"2", "Bachelor's degree"}, {"3", "Master's degree"}, {"4", "Doctorate (PhD)"}}}, want{ActionSelect, "3", SourceCV, "", false}},
		{"hu vegzettseg", "hu", Field{Label: "Legmagasabb iskolai végzettség", Type: TypeSelect, Options: []Option{{"1", "Érettségi"},
			{"2", "Főiskola (BSc)"}, {"3", "Egyetem (MSc)"}}}, want{ActionSelect, "3", SourceCV, "", false}},
		{"graduation in education section", "en", Field{Label: "Graduation date", SectionHeading: "Education", Type: TypeMonth},
			want{ActionSet, "2017-06", SourceCV, "", false}},
		{"de hochschule", "de", Field{Label: "Hochschule"}, want{ActionSet, "Example University of Technology", SourceCV, "", false}},
		// Work authorisation.
		{"authorised in germany", "en", Field{Label: "Are you legally authorized to work in Germany?", Type: TypeRadio, Options: yesNo()},
			want{ActionSelect, "1", SourceProfile, "", false}},
		{"authorised in the eu", "en", Field{Label: "Are you eligible to work in the EU?", Type: TypeRadio, Options: yesNo()},
			want{ActionSelect, "1", SourceProfile, "", false}},
		{"not authorised in the us", "en", Field{Label: "Are you legally authorized to work in the United States?", Type: TypeRadio,
			Options: yesNo()}, want{ActionSelect, "0", SourceProfile, "", true}},
		{"authorised country unknown", "en", Field{Label: "Are you legally authorized to work in the country of this role?", Type: TypeRadio,
			Options: yesNo()}, want{ActionSkip, "", SourceNone, ReasonNoData, true}},
		{"hu munkavallalasi", "hu", Field{Label: "Rendelkezel munkavállalási engedéllyel Magyarországon?", Type: TypeRadio,
			Options: []Option{{"i", "Igen"}, {"n", "Nem"}}}, want{ActionSelect, "i", SourceProfile, "", false}},
		{"de arbeitserlaubnis", "de", Field{Label: "Besitzen Sie eine Arbeitserlaubnis für Deutschland?", Type: TypeRadio,
			Options: []Option{{"j", "Ja"}, {"n", "Nein"}}}, want{ActionSelect, "j", SourceProfile, "", false}},
		{"sponsorship", "en", Field{Label: "Will you now or in the future require sponsorship for employment visa status?", Type: TypeRadio,
			Options: yesNo()}, want{ActionSelect, "0", SourceProfile, "", true}},
		{"sponsorship statements", "en", Field{Label: "Visa sponsorship", Type: TypeRadio, Options: []Option{
			{"a", "I will require sponsorship"}, {"b", "I do not require sponsorship"}}}, want{ActionSelect, "b", SourceProfile, "", true}},
		{"sponsorship text", "en", Field{Label: "Do you need visa sponsorship to work in Austria?"}, want{ActionSet, "No", SourceProfile, "", false}},
		{"visa status", "en", Field{Label: "Visa status"}, want{ActionSet, "EU citizen", SourceProfile, "", false}},
		{"citizenship", "en", Field{Label: "Citizenship"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		// Salary.
		{"salary text", "en", Field{Label: "Expected salary"}, want{ActionSet, "65,000 EUR per year", SourceProfile, "", false}},
		{"salary text hu", "hu", Field{Label: "Bérigény"}, want{ActionSet, "65 000 EUR / év", SourceProfile, "", false}},
		{"salary text de", "de", Field{Label: "Gehaltsvorstellung"}, want{ActionSet, "65.000 EUR pro Jahr", SourceProfile, "", false}},
		{"salary number", "en", Field{Label: "Desired salary", Type: TypeNumber}, want{ActionSet, "65000", SourceProfile, "", false}},
		{"salary per year named", "en", Field{Label: "Expected annual salary (EUR)"}, want{ActionSet, "65,000 EUR", SourceProfile, "", false}},
		{"salary monthly", "en", Field{Label: "Expected monthly gross salary", Type: TypeNumber}, want{ActionSet, "5417", SourceProfile, ReasonDerivedValue, true}},
		{"salary hourly", "en", Field{Label: "Expected hourly rate salary", Type: TypeNumber}, want{ActionSkip, "", SourceNone, ReasonNoData, true}},
		{"salary net", "en", Field{Label: "Expected net salary"}, want{ActionSkip, "", SourceNone, ReasonNoData, true}},
		{"salary other currency", "en", Field{Label: "Expected salary in HUF"}, want{ActionSkip, "", SourceNone, ReasonNoData, true}},
		{"salary ranges", "en", Field{Label: "Salary expectation", Type: TypeSelect, Options: []Option{{"a", "€40k – €55k"},
			{"b", "€55k – €70k"}, {"c", "€70k+"}}}, want{ActionSelect, "b", SourceProfile, "", false}},
		{"current salary", "en", Field{Label: "Current salary"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		{"salary currency", "en", Field{Label: "Currency", Type: TypeSelect, Options: []Option{{"HUF", "HUF"}, {"EUR", "EUR"}, {"USD", "USD"}}},
			want{ActionSelect, "EUR", SourceProfile, "", false}},
		{"salary currency symbols", "en", Field{Label: "Currency", Type: TypeSelect, Options: []Option{{"1", "Ft"}, {"2", "€"}, {"3", "$"}}},
			want{ActionSelect, "2", SourceProfile, "", false}},
		// Availability.
		{"notice text", "en", Field{Label: "Notice period"}, want{ActionSet, "30 days", SourceProfile, "", false}},
		{"notice hu", "hu", Field{Label: "Felmondási idő"}, want{ActionSet, "30 nap", SourceProfile, "", false}},
		{"notice de", "de", Field{Label: "Kündigungsfrist"}, want{ActionSet, "30 Tage", SourceProfile, "", false}},
		{"notice weeks", "en", Field{Label: "Notice period (weeks)", Type: TypeNumber}, want{ActionSet, "5", SourceProfile, ReasonDerivedValue, false}},
		{"notice options", "en", Field{Label: "Notice period", Type: TypeSelect, Options: []Option{{"0", "Immediately"},
			{"1", "2 weeks"}, {"2", "1 month"}, {"3", "3 months"}}}, want{ActionSelect, "2", SourceProfile, "", false}},
		{"start date", "en", Field{Label: "Earliest start date", Type: TypeDate}, want{ActionSet, "2027-02-01", SourceProfile, "", false}},
		{"start month", "en", Field{Label: "When can you start?", Type: TypeMonth}, want{ActionSet, "2027-02", SourceProfile, "", false}},
		{"start text", "en", Field{Label: "Available from"}, want{ActionSet, "Feb 1, 2027", SourceProfile, "", false}},
		{"start text placeholder", "en", Field{Label: "Start date", Placeholder: "DD.MM.YYYY"}, want{ActionSet, "01.02.2027", SourceProfile, "", false}},
		{"de eintritt", "de", Field{Label: "Frühestmöglicher Eintrittstermin", Type: TypeDate}, want{ActionSet, "2027-02-01", SourceProfile, "", false}},
		{"relocation", "en", Field{Label: "Are you willing to relocate?", Type: TypeRadio, Options: yesNo()}, want{ActionSelect, "1", SourceProfile, "", false}},
		{"relocation checkbox", "en", Field{Label: "I am willing to relocate", Type: TypeCheckbox}, want{ActionCheck, "true", SourceProfile, "", false}},
		{"relocation text de", "de", Field{Label: "Umzugsbereitschaft"}, want{ActionSet, "Ja", SourceProfile, "", false}},
		{"remote options", "en", Field{Label: "Preferred work arrangement", Type: TypeRadio, Options: []Option{{"o", "On-site"},
			{"h", "Hybrid"}, {"r", "Remote"}}}, want{ActionSelect, "h", SourceProfile, "", false}},
		{"onsite question", "en", Field{Label: "Are you open to working on-site three days a week?", Type: TypeRadio, Options: yesNo()},
			want{ActionSelect, "1", SourceProfile, "", true}},
		{"remote text hu", "hu", Field{Label: "Távmunka preferencia"}, want{ActionSet, "Hibrid", SourceProfile, "", false}},
		{"driving licence", "en", Field{Label: "Do you have a driving licence?", Type: TypeRadio, Options: yesNo()}, want{ActionSelect, "1", SourceProfile, "", false}},
		{"driving licence hu", "hu", Field{Label: "Jogosítvány", Type: TypeRadio, Options: []Option{{"i", "Igen"}, {"n", "Nem"}}},
			want{ActionSelect, "i", SourceProfile, "", false}},
		{"driving categories", "en", Field{Label: "Driving licence categories"}, want{ActionSet, "B", SourceProfile, "", false}},
		{"de fuhrerschein", "de", Field{Label: "Führerschein vorhanden?", Type: TypeCheckbox}, want{ActionCheck, "true", SourceProfile, "", false}},
		// Languages.
		{"languages text", "en", Field{Label: "Languages"}, want{ActionSet, "Hungarian (native), English (C1), German (B1)", SourceCV, "", false}},
		{"languages hu", "hu", Field{Label: "Nyelvtudás"}, want{ActionSet, "Hungarian (anyanyelvi), English (C1), German (B1)", SourceCV, "", false}},
		{"languages group", "en", Field{Label: "Which languages do you speak?", Type: TypeCheckboxGroup, Options: []Option{{"en", "English"},
			{"de", "German"}, {"fr", "French"}}}, want{ActionCheck, "en,de", SourceCV, "", false}},
		{"english level", "en", Field{Label: "English level", Type: TypeSelect, Options: []Option{{"1", "Basic"}, {"2", "Intermediate"},
			{"3", "Advanced"}, {"4", "Native"}}}, want{ActionSelect, "3", SourceCV, "", false}},
		{"german level cefr", "en", Field{Label: "German proficiency", Type: TypeSelect, Options: []Option{{"a", "A2"}, {"b", "B1"},
			{"c", "B2"}}}, want{ActionSelect, "b", SourceCV, "", false}},
		{"german level never more", "en", Field{Label: "German level", Type: TypeSelect, Options: []Option{{"a", "Basic"},
			{"c", "Fluent"}}}, want{ActionSelect, "a", SourceCV, "", true}},
		{"hu angol", "hu", Field{Label: "Angol nyelvtudás", Type: TypeSelect, Options: []Option{{"1", "Alapfok"}, {"2", "Középfok"},
			{"3", "Felsőfok"}}}, want{ActionSelect, "3", SourceCV, "", false}},
		{"de englischkenntnisse", "de", Field{Label: "Englischkenntnisse", Type: TypeSelect, Options: []Option{{"1", "Grundkenntnisse"},
			{"2", "Gute Kenntnisse"}, {"3", "Verhandlungssicher"}}}, want{ActionSelect, "2", SourceCV, "", true}},
		{"french level", "en", Field{Label: "French level", Type: TypeSelect, Options: []Option{{"1", "Basic"}}}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		// The CV's texts.
		{"summary", "en", Field{Label: "Summary", Type: TypeTextarea}, want{ActionSet, cvdoc.Sample().Basics.Summary, SourceCV, "", false}},
		{"headline", "en", Field{Label: "Headline"}, want{ActionSet, "Senior Backend Engineer", SourceCV, "", false}},
		// Left for the library, the AI or the owner.
		{"how did you hear", "en", Field{Label: "How did you hear about us?"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		{"cover letter", "en", Field{Label: "Cover letter", Type: TypeTextarea}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		{"consent", "en", Field{Label: "I agree to the privacy policy", Type: TypeCheckbox, Required: true}, want{ActionSkip, "", SourceNone, ReasonConsent, true}},
		{"consent hu", "hu", Field{Label: "Hozzájárulok adataim kezeléséhez", Type: TypeCheckbox}, want{ActionSkip, "", SourceNone, ReasonConsent, true}},
		{"consent de", "de", Field{Label: "Ich habe die Datenschutzerklärung gelesen", Type: TypeCheckbox}, want{ActionSkip, "", SourceNone, ReasonConsent, true}},
		{"signature", "en", Field{Label: "Electronic signature"}, want{ActionSkip, "", SourceNone, ReasonConsent, true}},
		{"password", "en", Field{Label: "Password", Type: TypeOther}, want{ActionSkip, "", SourceNone, ReasonUnsupportedField, false}},
		// Another person's details are never the owner's.
		{"emergency phone", "en", Field{Label: "Emergency contact phone", Type: TypeTel}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		{"reference email", "en", Field{Label: "Reference email", Type: TypeEmail, Required: true}, want{ActionSkip, "", SourceNone, ReasonNoData, true}},
		{"referee section", "en", Field{Label: "Name", SectionHeading: "References"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		{"hu anyja neve", "hu", Field{Label: "Anyja neve"}, want{ActionSkip, "", SourceNone, ReasonNoData, false}},
		// What the field holds already.
		{"already filled", "en", Field{Label: "First name", CurrentValue: "Alex"}, want{ActionSkip, "", SourceNone, ReasonAlreadyFilled, false}},
		{"replaces a value", "en", Field{Label: "First name", CurrentValue: "Al"}, want{ActionSet, "Alex", SourceProfile, ReasonReplacesCurrentValue, true}},
		{"select already chosen", "en", Field{Label: "Country", Type: TypeSelect, CurrentValue: "HU", Options: []Option{{"HU", "Hungary"}}},
			want{ActionSkip, "", SourceNone, ReasonAlreadyFilled, false}},
		{"select placeholder chosen", "en", Field{Label: "Country", Type: TypeSelect, CurrentValue: "", Options: []Option{{"", "Select"}, {"HU", "Hungary"}}},
			want{ActionSelect, "HU", SourceProfile, "", false}},
		{"checkbox already checked", "en", Field{Label: "I am willing to relocate", Type: TypeCheckbox, CurrentValue: "true"},
			want{ActionSkip, "", SourceNone, ReasonAlreadyFilled, false}},
		{"too long", "en", Field{Label: "Full name", MaxLength: 5}, want{ActionSkip, "", SourceNone, ReasonValueTooLong, true}},
		{"no option fits", "en", Field{Label: "Country", Type: TypeSelect, Options: []Option{{"DE", "Germany"}, {"AT", "Austria"}}},
			want{ActionSkip, "", SourceNone, ReasonNoMatchingOption, true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := tt.field
			f.Key = "k"
			if f.Type == "" {
				f.Type = TypeText
			}
			got := fillsByKey([]Field{f}, testFacts(tt.lang))["k"]
			checkFill(t, tt.name, got, tt.want)
		})
	}
}

// A separate calling-code field takes the code off the phone number; separate city fields make
// "Address" the street.
func TestFormContext(t *testing.T) {
	fields := []Field{
		{Key: "code", Label: "Country code", Type: TypeSelect, Options: []Option{{"+36", "+36"}, {"+49", "+49"}}},
		{Key: "phone", Label: "Phone number", Type: TypeTel},
		{Key: "address", Label: "Address", Type: TypeText},
		{Key: "city", Label: "City", Type: TypeText},
	}
	got := fillsByKey(fields, testFacts("en"))
	checkFill(t, "code", got["code"], want{ActionSelect, "+36", SourceProfile, "", false})
	checkFill(t, "phone", got["phone"], want{ActionSet, "1 555 0100", SourceProfile, "", false})
	checkFill(t, "address", got["address"], want{ActionSet, "1 Example Street", SourceProfile, "", false})
}

// A repeated work or education group takes the item of its index, newest first.
func TestWorkAndEducationGroups(t *testing.T) {
	work := "Work experience"
	fields := []Field{
		{Key: "c0", Label: "Company", Name: "work[0][company]", SectionHeading: work, Type: TypeText},
		{Key: "c1", Label: "Company", Name: "work[1][company]", SectionHeading: work, Type: TypeText},
		{Key: "t1", Label: "Title", Name: "work[1][title]", SectionHeading: work, Type: TypeText},
		{Key: "s1", Label: "Start date", Name: "work[1][start]", SectionHeading: work, Type: TypeMonth},
		{Key: "e1", Label: "End date", Name: "work[1][end]", SectionHeading: work, Type: TypeMonth},
		{Key: "e0", Label: "End date", Name: "work[0][end]", SectionHeading: work, Type: TypeMonth},
		{Key: "cur0", Label: "I currently work here", Name: "work[0][current]", SectionHeading: work, Type: TypeCheckbox},
		{Key: "cur1", Label: "I currently work here", Name: "work[1][current]", SectionHeading: work, Type: TypeCheckbox},
		{Key: "c9", Label: "Company", Name: "work[9][company]", SectionHeading: work, Type: TypeText},
		{Key: "from-year", Label: "From", Name: "work-1-from-year", SectionHeading: work, Type: TypeSelect,
			Options: []Option{{"2016", "2016"}, {"2017", "2017"}, {"2018", "2018"}}},
		{Key: "from-month", Label: "From", Name: "work-1-from-month", SectionHeading: work, Type: TypeSelect,
			Options: []Option{{"8", "August"}, {"9", "September"}}},
		{Key: "desc", Label: "Role description", Name: "work[0][description]", SectionHeading: work, Type: TypeTextarea},
	}
	got := fillsByKey(fields, testFacts("en"))
	checkFill(t, "c0", got["c0"], want{ActionSet, "Example Payments Ltd.", SourceCV, "", false})
	checkFill(t, "c1", got["c1"], want{ActionSet, "Sample Logistics Kft.", SourceCV, "", false})
	checkFill(t, "t1", got["t1"], want{ActionSet, "Backend Developer", SourceCV, "", false})
	checkFill(t, "s1", got["s1"], want{ActionSet, "2017-09", SourceCV, "", false})
	checkFill(t, "e1", got["e1"], want{ActionSet, "2021-02", SourceCV, "", false})
	checkFill(t, "e0", got["e0"], want{ActionSkip, "", SourceNone, ReasonNoData, false})
	checkFill(t, "cur0", got["cur0"], want{ActionCheck, "true", SourceCV, "", false})
	checkFill(t, "cur1", got["cur1"], want{ActionCheck, "false", SourceCV, "", false})
	checkFill(t, "c9", got["c9"], want{ActionSkip, "", SourceNone, ReasonNoData, false})
	checkFill(t, "from-year", got["from-year"], want{ActionSelect, "2017", SourceCV, "", false})
	checkFill(t, "from-month", got["from-month"], want{ActionSelect, "9", SourceCV, "", false})
	if d := got["desc"]; d.Action != ActionSet || !strings.HasPrefix(d.Value, "Card payments platform team") || !d.NeedsReview {
		t.Errorf("description %+v", d)
	}
}

// A default profile (nothing saved) knows the contact from the CV, but not the owner's yes/no
// answers: those are unknown, never "no".
func TestDefaultProfileAnswersNoYesNoQuestions(t *testing.T) {
	fx := testFacts("en")
	fx.ProfileSaved = false
	fx.Profile = contracts.ApplicationProfile{RemotePreference: contracts.RemoteAny}
	fields := []Field{
		{Key: "spons", Label: "Do you require visa sponsorship?", Type: TypeRadio, Options: yesNo()},
		{Key: "reloc", Label: "Are you willing to relocate?", Type: TypeRadio, Options: yesNo()},
		{Key: "drive", Label: "Do you have a driver's license?", Type: TypeRadio, Options: yesNo()},
		{Key: "remote", Label: "Work arrangement", Type: TypeRadio, Options: []Option{{"r", "Remote"}, {"h", "Hybrid"}}},
		{Key: "name", Label: "Full name", Type: TypeText},
		{Key: "email", Label: "Email", Type: TypeEmail},
		{Key: "phone", Label: "Phone", Type: TypeTel},
		{Key: "city", Label: "City", Type: TypeText},
		{Key: "first", Label: "First name", Type: TypeText},
		{Key: "web", Label: "Website", Type: TypeURL},
	}
	got := fillsByKey(fields, fx)
	for _, k := range []string{"spons", "reloc", "drive"} {
		checkFill(t, k, got[k], want{ActionSkip, "", SourceNone, ReasonNoData, true})
	}
	checkFill(t, "remote", got["remote"], want{ActionSkip, "", SourceNone, ReasonNoData, false})
	checkFill(t, "name", got["name"], want{ActionSet, "Jordan Sample", SourceCV, "", false})
	checkFill(t, "email", got["email"], want{ActionSet, "jordan.sample@example.com", SourceCV, "", false})
	checkFill(t, "phone", got["phone"], want{ActionSet, "+36 1 555 0123", SourceCV, "", false})
	checkFill(t, "city", got["city"], want{ActionSet, "Budapest", SourceCV, "", false})
	checkFill(t, "first", got["first"], want{ActionSet, "Jordan", SourceCV, "", false})
	checkFill(t, "web", got["web"], want{ActionSet, "https://jordan.example.com", SourceCV, "", false})
}

// The tailored CV's texts win over the main CV's; its dates are the main CV's.
func TestTailoredCVTexts(t *testing.T) {
	fx := testFacts("en")
	tailored := cvdoc.Sample()
	tailored.Basics.Summary = "Payments engineer focused on Go services."
	tailored.Work[0].Position = "Vezető backend fejlesztő"
	fx.Tailored = &tailored
	got := fillsByKey([]Field{
		{Key: "sum", Label: "Summary", Type: TypeTextarea},
		{Key: "title", Label: "Current title", Type: TypeText},
		{Key: "years", Label: "Years of experience", Type: TypeNumber},
	}, fx)
	checkFill(t, "sum", got["sum"], want{ActionSet, "Payments engineer focused on Go services.", SourceTailoredCV, "", false})
	checkFill(t, "title", got["title"], want{ActionSet, "Vezető backend fejlesztő", SourceTailoredCV, "", false})
	checkFill(t, "years", got["years"], want{ActionSet, "10", SourceCV, ReasonDerivedValue, false})
}

func TestTheListingAnswersTheAppliedPosition(t *testing.T) {
	fx := testFacts("en")
	fx.Listing = &contracts.JobListing{Title: "Senior Go Developer", Company: "Example Systems Kft."}
	got := fillsByKey([]Field{{Key: "p", Label: "Position applied for", Type: TypeText}}, fx)
	checkFill(t, "p", got["p"], want{ActionSet, "Senior Go Developer", SourceListing, "", false})
}

// A start date in the past becomes today (the owner can start any time), to look at.
func TestAPastStartDateBecomesToday(t *testing.T) {
	fx := testFacts("en")
	fx.Profile.EarliestStart = "2026-01-05"
	got := fillsByKey([]Field{{Key: "s", Label: "Earliest start date", Type: TypeDate}}, fx)
	checkFill(t, "s", got["s"], want{ActionSet, "2026-11-28", SourceProfile, ReasonDerivedValue, true})
}

// Without a CV and a profile, nothing is filled and nothing is guessed.
func TestNothingToFillFrom(t *testing.T) {
	fx := &Facts{Profile: contracts.ApplicationProfile{RemotePreference: contracts.RemoteAny}, Language: "en", Today: testToday}
	fields := []Field{{Key: "a", Label: "First name"}, {Key: "b", Label: "Years of experience", Type: TypeNumber},
		{Key: "c", Label: "Current company"}, {Key: "d", Label: "Languages"}, {Key: "e", Label: "Expected salary"}}
	for k, f := range fillsByKey(fields, fx) {
		if f.Action != ActionSkip || f.Reason != ReasonNoData {
			t.Errorf("%s: %+v", k, f)
		}
	}
}
