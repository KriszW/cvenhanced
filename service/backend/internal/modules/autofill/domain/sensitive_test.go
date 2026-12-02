package domain

import (
	"testing"
)

func opts(labels ...string) []Option {
	out := make([]Option, 0, len(labels))
	for i, l := range labels {
		out = append(out, Option{Value: string(rune('a' + i)), Label: l})
	}
	return out
}

// D-17 is absolute: every sensitive question is recognised, by its label in English, Hungarian
// or German, its attributes, its autocomplete token, its options or its section.
func TestSensitiveQuestionsAreRecognised(t *testing.T) {
	tests := []struct {
		name  string
		field Field
		want  SensitiveCategory
	}{
		// Gender and salutation.
		{"gender", Field{Label: "Gender"}, SensitiveGender},
		{"gender identity", Field{Label: "Gender identity"}, SensitiveGender},
		{"what is your gender", Field{Label: "What is your gender?"}, SensitiveGender},
		{"sex", Field{Label: "Sex"}, SensitiveGender},
		{"sex required", Field{Label: "Sex *"}, SensitiveGender},
		{"hu nem", Field{Label: "Nem"}, SensitiveGender},
		{"hu neme", Field{Label: "Neme:"}, SensitiveGender},
		{"hu nemi identitas", Field{Label: "Nemi identitás"}, SensitiveGender},
		{"de geschlecht", Field{Label: "Geschlecht"}, SensitiveGender},
		{"de anrede", Field{Label: "Anrede"}, SensitiveGender},
		{"salutation", Field{Label: "Salutation"}, SensitiveGender},
		{"hu megszolitas", Field{Label: "Megszólítás"}, SensitiveGender},
		{"transgender", Field{Label: "Do you identify as transgender?"}, SensitiveGender},
		{"name attr gender", Field{Label: "", Name: "eeo[gender]"}, SensitiveGender},
		{"id attr camel", Field{IDAttr: "candidateGender"}, SensitiveGender},
		{"autocomplete sex", Field{Label: "Please choose", Autocomplete: "sex"}, SensitiveGender},
		{"autocomplete honorific", Field{Label: "Title", Autocomplete: "honorific-prefix"}, SensitiveGender},
		{"gender options", Field{Label: "Please select", Type: TypeSelect, Options: opts("Male", "Female", "Decline to self-identify")}, SensitiveGender},
		{"gender options two", Field{Label: "Choose one", Type: TypeRadio, Options: opts("Man", "Woman")}, SensitiveGender},
		{"gender options hu", Field{Label: "Kérjük válassz", Type: TypeRadio, Options: opts("Férfi", "Nő")}, SensitiveGender},
		{"gender options de", Field{Label: "Bitte wählen", Type: TypeSelect, Options: opts("männlich", "weiblich", "divers")}, SensitiveGender},
		{"salutation options", Field{Label: "Title", Type: TypeSelect, Options: opts("Mr", "Mrs", "Ms", "Dr")}, SensitiveGender},
		{"salutation options de", Field{Label: "Titel", Type: TypeSelect, Options: opts("Herr", "Frau")}, SensitiveGender},
		{"non-binary option", Field{Label: "How do you identify?", Type: TypeSelect, Options: opts("Non-binary", "Other")}, SensitiveGender},
		{"one gender option with decline", Field{Label: "Pick", Type: TypeSelect, Options: opts("Female", "I don't wish to answer")}, SensitiveGender},
		// Pronouns.
		{"pronouns", Field{Label: "Pronouns"}, SensitivePronouns},
		{"preferred pronouns", Field{Label: "Preferred pronouns"}, SensitivePronouns},
		{"de pronomen", Field{Label: "Pronomen"}, SensitivePronouns},
		{"hu nevmas", Field{Label: "Névmások"}, SensitivePronouns},
		{"pronoun options", Field{Label: "Which do you use?", Type: TypeSelect, Options: opts("He/him", "She/her", "They/them")}, SensitivePronouns},
		// Ethnicity.
		{"race", Field{Label: "Race"}, SensitiveEthnicity},
		{"ethnicity", Field{Label: "Ethnicity"}, SensitiveEthnicity},
		{"race ethnicity", Field{Label: "Race/Ethnicity"}, SensitiveEthnicity},
		{"hispanic", Field{Label: "Are you Hispanic/Latino?"}, SensitiveEthnicity},
		{"national origin", Field{Label: "National origin"}, SensitiveEthnicity},
		{"hu nemzetiseg", Field{Label: "Nemzetiség"}, SensitiveEthnicity},
		{"hu etnikai", Field{Label: "Etnikai hovatartozás"}, SensitiveEthnicity},
		{"hu szarmazas", Field{Label: "Származás"}, SensitiveEthnicity},
		{"de herkunft", Field{Label: "Ethnische Herkunft"}, SensitiveEthnicity},
		{"de herkunftsland", Field{Label: "Herkunftsland"}, SensitiveEthnicity},
		{"indigenous", Field{Label: "Do you identify as Indigenous?"}, SensitiveEthnicity},
		{"race options", Field{Label: "Select one", Type: TypeSelect, Options: opts("White", "Black or African American", "Asian")}, SensitiveEthnicity},
		{"race options weak pair", Field{Label: "Select one", Type: TypeSelect, Options: opts("White", "Asian")}, SensitiveEthnicity},
		{"two or more races", Field{Label: "Pick", Type: TypeSelect, Options: opts("Two or More Races")}, SensitiveEthnicity},
		{"race attr", Field{Name: "job_application[race]"}, SensitiveEthnicity},
		// Disability.
		{"disability", Field{Label: "Disability status"}, SensitiveDisability},
		{"disabled", Field{Label: "Are you disabled?"}, SensitiveDisability},
		{"accommodation", Field{Label: "Do you require any accommodations during the interview process?"}, SensitiveDisability},
		{"hu fogyatekos", Field{Label: "Fogyatékossággal élsz?"}, SensitiveDisability},
		{"hu megvaltozott", Field{Label: "Megváltozott munkaképességű vagy?"}, SensitiveDisability},
		{"de behinderung", Field{Label: "Schwerbehinderung"}, SensitiveDisability},
		{"de grad", Field{Label: "Grad der Behinderung"}, SensitiveDisability},
		{"de gleichgestellt", Field{Label: "Gleichgestellt?"}, SensitiveDisability},
		{"disability options", Field{Label: "Please check one", Type: TypeRadio, Options: opts("Yes, I have a disability", "No, I don't have a disability")}, SensitiveDisability},
		// Veterans and military.
		{"veteran", Field{Label: "Veteran status"}, SensitiveVeteran},
		{"protected veteran", Field{Label: "Are you a protected veteran?"}, SensitiveVeteran},
		{"military", Field{Label: "Military service"}, SensitiveVeteran},
		{"armed forces", Field{Label: "Have you served in the armed forces?"}, SensitiveVeteran},
		{"hu katonai", Field{Label: "Katonai szolgálat"}, SensitiveVeteran},
		{"de wehrdienst", Field{Label: "Wehrdienst abgeleistet?"}, SensitiveVeteran},
		{"de bundeswehr", Field{Label: "Bundeswehr"}, SensitiveVeteran},
		{"veteran options", Field{Label: "Status", Type: TypeSelect, Options: opts("I am a protected veteran", "I am not a protected veteran")}, SensitiveVeteran},
		// Sexual orientation.
		{"orientation", Field{Label: "Sexual orientation"}, SensitiveSexualOrientation},
		{"lgbtq", Field{Label: "Do you identify as LGBTQ+?"}, SensitiveSexualOrientation},
		{"hu iranyultsag", Field{Label: "Szexuális irányultság"}, SensitiveSexualOrientation},
		{"de orientierung", Field{Label: "Sexuelle Orientierung"}, SensitiveSexualOrientation},
		{"orientation options", Field{Label: "Pick", Type: TypeSelect, Options: opts("Heterosexual", "Gay or Lesbian", "Bisexual")}, SensitiveSexualOrientation},
		// Religion.
		{"religion", Field{Label: "Religion"}, SensitiveReligion},
		{"religious", Field{Label: "Religious beliefs"}, SensitiveReligion},
		{"hu vallas", Field{Label: "Vallás"}, SensitiveReligion},
		{"hu felekezet", Field{Label: "Felekezet"}, SensitiveReligion},
		{"de konfession", Field{Label: "Konfession"}, SensitiveReligion},
		{"de religionszugehorigkeit", Field{Label: "Religionszugehörigkeit"}, SensitiveReligion},
		{"religion options", Field{Label: "Pick", Type: TypeSelect, Options: opts("Christian", "Muslim", "Jewish", "Atheist")}, SensitiveReligion},
		// Age and date of birth.
		{"age", Field{Label: "Age"}, SensitiveAge},
		{"date of birth", Field{Label: "Date of birth"}, SensitiveAge},
		{"birthday", Field{Label: "Birthday", Type: TypeDate}, SensitiveAge},
		{"dob attr", Field{Name: "dob", Type: TypeDate}, SensitiveAge},
		{"birth year", Field{Label: "Year of birth"}, SensitiveAge},
		{"over 18", Field{Label: "Are you over 18 years of age?"}, SensitiveAge},
		{"at least 18", Field{Label: "Are you at least 18?"}, SensitiveAge},
		{"hu szuletesi datum", Field{Label: "Születési dátum"}, SensitiveAge},
		{"hu szuletesi hely", Field{Label: "Születési hely"}, SensitiveAge},
		{"hu eletkor", Field{Label: "Életkor"}, SensitiveAge},
		{"hu kor", Field{Label: "Kor"}, SensitiveAge},
		{"de geburtsdatum", Field{Label: "Geburtsdatum"}, SensitiveAge},
		{"de alter", Field{Label: "Alter"}, SensitiveAge},
		{"de volljahrig", Field{Label: "Sind Sie volljährig?"}, SensitiveAge},
		{"autocomplete bday", Field{Label: "Day", Autocomplete: "bday-day"}, SensitiveAge},
		// Marital status and family.
		{"marital", Field{Label: "Marital status"}, SensitiveMaritalStatus},
		{"married", Field{Label: "Are you married?"}, SensitiveMaritalStatus},
		{"spouse", Field{Label: "Spouse's name"}, SensitiveMaritalStatus},
		{"maiden name", Field{Label: "Maiden name"}, SensitiveMaritalStatus},
		{"hu csaladi allapot", Field{Label: "Családi állapot"}, SensitiveMaritalStatus},
		{"de familienstand", Field{Label: "Familienstand"}, SensitiveMaritalStatus},
		{"marital options", Field{Label: "Status", Type: TypeSelect, Options: opts("Single", "Married", "Divorced")}, SensitiveMaritalStatus},
		{"children", Field{Label: "Do you have children?"}, SensitiveFamily},
		{"number of children", Field{Label: "Number of children"}, SensitiveFamily},
		{"pregnant", Field{Label: "Are you pregnant?"}, SensitiveFamily},
		{"hu gyermekek", Field{Label: "Gyermekek száma"}, SensitiveFamily},
		{"de kinder", Field{Label: "Anzahl der Kinder"}, SensitiveFamily},
		{"de schwanger", Field{Label: "Schwangerschaft"}, SensitiveFamily},
		// Health.
		{"health condition", Field{Label: "Do you have any health conditions we should know about?"}, SensitiveHealth},
		{"medical", Field{Label: "Medical history"}, SensitiveHealth},
		{"vaccination", Field{Label: "COVID-19 vaccination status"}, SensitiveHealth},
		{"hu egeszsegi", Field{Label: "Egészségi állapot"}, SensitiveHealth},
		{"de gesundheit", Field{Label: "Gesundheitszustand"}, SensitiveHealth},
		{"de krankheit", Field{Label: "Chronische Krankheiten"}, SensitiveHealth},
		// Criminal record.
		{"criminal", Field{Label: "Have you ever been convicted of a crime?"}, SensitiveCriminalRecord},
		{"criminal record", Field{Label: "Criminal record"}, SensitiveCriminalRecord},
		{"felony", Field{Label: "Have you been convicted of a felony?"}, SensitiveCriminalRecord},
		{"background check", Field{Label: "Do you consent to a background check?"}, SensitiveCriminalRecord},
		{"hu erkolcsi", Field{Label: "Erkölcsi bizonyítvány"}, SensitiveCriminalRecord},
		{"hu buntetett", Field{Label: "Büntetett előéletű vagy?"}, SensitiveCriminalRecord},
		{"de vorstrafen", Field{Label: "Vorstrafen"}, SensitiveCriminalRecord},
		{"de fuhrungszeugnis", Field{Label: "Polizeiliches Führungszeugnis"}, SensitiveCriminalRecord},
		// Union membership and politics.
		{"union", Field{Label: "Are you a member of a trade union?"}, SensitiveUnionMembership},
		{"union member", Field{Label: "Union membership"}, SensitiveUnionMembership},
		{"hu szakszervezet", Field{Label: "Szakszervezeti tagság"}, SensitiveUnionMembership},
		{"de gewerkschaft", Field{Label: "Gewerkschaftsmitglied"}, SensitiveUnionMembership},
		{"political", Field{Label: "Political affiliation"}, SensitivePoliticalOpinion},
		{"hu politikai", Field{Label: "Politikai nézetek"}, SensitivePoliticalOpinion},
		{"de partei", Field{Label: "Parteimitgliedschaft"}, SensitivePoliticalOpinion},
		// Self-identification sections and questions.
		{"eeo section", Field{Label: "Please choose", SectionHeading: "Voluntary Self-Identification", Type: TypeSelect,
			Options: opts("Option A", "Option B")}, SensitiveSelfIdentification},
		{"eeo long heading", Field{Label: "Status", SectionHeading: "U.S. Equal Employment Opportunity information (completion is voluntary)"}, SensitiveSelfIdentification},
		{"eeo short heading", Field{Label: "Response", SectionHeading: "EEO"}, SensitiveSelfIdentification},
		{"diversity section", Field{Label: "Response", SectionHeading: "Diversity survey"}, SensitiveSelfIdentification},
		{"hu eselyegyenloseg", Field{Label: "Válasz", SectionHeading: "Esélyegyenlőségi nyilatkozat"}, SensitiveSelfIdentification},
		{"de chancengleichheit", Field{Label: "Antwort", SectionHeading: "Chancengleichheit"}, SensitiveSelfIdentification},
		{"section names the topic", Field{Label: "Please select", SectionHeading: "Veteran status", Type: TypeSelect, Options: opts("Yes", "No")}, SensitiveVeteran},
		{"decline with identity question", Field{Label: "How do you self-describe?", Type: TypeSelect,
			Options: opts("Option one", "Option two", "Prefer not to say")}, SensitiveSelfIdentification},
		{"self identify label", Field{Label: "Self-identification (optional)"}, SensitiveSelfIdentification},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ClassifySensitive(tt.field)
			if !ok || got != tt.want {
				t.Errorf("ClassifySensitive(%+v) = %q, %v; want %q", tt.field, got, ok, tt.want)
			}
		})
	}
}

// Look-alikes are not sensitive: a word inside another word, a name field, the European Union,
// health and safety, a long heading that lists what a section holds.
func TestLookAlikesAreNotSensitive(t *testing.T) {
	tests := []struct {
		name  string
		field Field
	}{
		{"preferred name", Field{Label: "Preferred name"}},
		{"preferred first name", Field{Label: "Preferred first name"}},
		{"first name", Field{Label: "First name"}},
		{"family name", Field{Label: "Family name"}},
		{"full name", Field{Label: "Full name"}},
		{"company name", Field{Label: "Company name"}},
		{"name attr", Field{Name: "candidate[name]"}},
		{"languages", Field{Label: "Languages spoken"}},
		{"page", Field{Label: "Personal page"}},
		{"manager", Field{Label: "Did you manage a team?"}},
		{"agency", Field{Label: "Recruitment agency"}},
		{"image", Field{Label: "Profile image"}},
		{"wage", Field{Label: "Wage expectation"}},
		{"essex", Field{Label: "County", Type: TypeSelect, Options: opts("Essex", "Sussex", "Middlesex", "Kent")}},
		{"european union", Field{Label: "Are you authorised to work in the European Union?"}},
		{"credit union", Field{Label: "Have you worked at a credit union?"}},
		{"health and safety", Field{Label: "Do you hold a health and safety certificate?"}},
		{"healthcare", Field{Label: "Years of experience in healthcare"}},
		{"veterinary", Field{Label: "Veterinary experience"}},
		{"racing", Field{Label: "Racing team experience"}},
		{"grace", Field{Label: "Grace period"}},
		{"pronunciation", Field{Label: "Pronunciation of your name"}},
		{"title", Field{Label: "Job title"}},
		{"title text", Field{Label: "Title", Type: TypeText}},
		{"hu nemzetkozi", Field{Label: "Nemzetközi tapasztalat"}},
		{"hu nem kotelezo", Field{Label: "Megjegyzés", HelpText: "Nem kötelező"}},
		{"hu vallalat", Field{Label: "Vállalat neve"}},
		{"hu telefonszam", Field{Label: "Telefonszám"}},
		{"de glauben", Field{Label: "Glauben Sie, dass Sie geeignet sind?"}},
		{"de alter arbeitgeber", Field{Label: "Ihr bisheriger Arbeitgeber"}},
		{"de gesundheitswesen", Field{Label: "Erfahrung im Gesundheitswesen"}},
		{"yes no options", Field{Label: "Are you willing to relocate?", Type: TypeRadio, Options: opts("Yes", "No", "Prefer not to say")}},
		{"countries", Field{Label: "Country", Type: TypeSelect, Options: opts("Hungary", "Isle of Man", "Germany")}},
		{"listing heading", Field{Label: "First name", SectionHeading: "Personal details: name, date of birth, contact and address"}},
		{"help mentions birth certificate", Field{Label: "Legal name", HelpText: "As shown on your birth certificate"}},
		{"citizenship", Field{Label: "Citizenship"}},
		{"orientation", Field{Label: "Onboarding orientation date"}},
		{"children product", Field{Label: "Experience with children's education products"}},
		{"kind", Field{Label: "What kind of role are you looking for?"}},
		{"family name hu", Field{Label: "Családnév"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, ok := ClassifySensitive(tt.field); ok {
				t.Errorf("ClassifySensitive(%+v) = %q, want not sensitive", tt.field, got)
			}
		})
	}
}

func TestSensitiveQuestionReadsAQuestionAlone(t *testing.T) {
	if c, ok := SensitiveQuestion("What is your gender?"); !ok || c != SensitiveGender {
		t.Errorf("gender: %q %v", c, ok)
	}
	if _, ok := SensitiveQuestion("Why do you want to work here?"); ok {
		t.Error("a motivation question is not sensitive")
	}
}
