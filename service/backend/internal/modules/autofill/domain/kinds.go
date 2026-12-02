package domain

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Kind is what a field asks for, as far as the profile and the CV can answer it.
type Kind string

// The kinds. KindUnknown fields go to the answer library and then to the AI.
const (
	KindUnknown           Kind = ""
	KindGivenName         Kind = "given_name"
	KindFamilyName        Kind = "family_name"
	KindMiddleName        Kind = "middle_name"
	KindPreferredName     Kind = "preferred_name"
	KindFullName          Kind = "full_name"
	KindEmail             Kind = "email"
	KindPhone             Kind = "phone"
	KindPhoneCountryCode  Kind = "phone_country_code"
	KindPhoneNational     Kind = "phone_national"
	KindStreet            Kind = "street"
	KindAddressLine2      Kind = "address_line2"
	KindAddress           Kind = "address"
	KindCity              Kind = "city"
	KindPostalCode        Kind = "postal_code"
	KindPostalCity        Kind = "postal_city"
	KindRegion            Kind = "region"
	KindCountry           Kind = "country"
	KindLocation          Kind = "location"
	KindLinkedIn          Kind = "linkedin"
	KindGitHub            Kind = "github"
	KindWebsite           Kind = "website"
	KindOtherLink         Kind = "other_link"
	KindCurrentCompany    Kind = "current_company"
	KindCurrentTitle      Kind = "current_title"
	KindAppliedPosition   Kind = "applied_position"
	KindYearsExperience   Kind = "years_experience"
	KindWorkStart         Kind = "work_start"
	KindWorkEnd           Kind = "work_end"
	KindWorkDescription   Kind = "work_description"
	KindWorkLocation      Kind = "work_location"
	KindCurrentlyWorkHere Kind = "currently_work_here"
	KindSchool            Kind = "school"
	KindDegree            Kind = "degree"
	KindEducationLevel    Kind = "education_level"
	KindFieldOfStudy      Kind = "field_of_study"
	KindGraduation        Kind = "graduation"
	KindEducationStart    Kind = "education_start"
	KindSummary           Kind = "summary"
	KindHeadline          Kind = "headline"
	KindWorkAuthorised    Kind = "work_authorised"
	KindSponsorship       Kind = "sponsorship"
	KindVisaStatus        Kind = "visa_status"
	KindCitizenship       Kind = "citizenship"
	KindSalaryExpectation Kind = "salary_expectation"
	KindCurrentSalary     Kind = "current_salary"
	KindSalaryCurrency    Kind = "salary_currency"
	KindNoticePeriod      Kind = "notice_period"
	KindEarliestStart     Kind = "earliest_start"
	KindRelocation        Kind = "relocation"
	KindRemote            Kind = "remote"
	KindDrivingLicence    Kind = "driving_licence"
	KindDrivingCategories Kind = "driving_categories"
	KindLanguages         Kind = "languages"
	KindLanguageLevel     Kind = "language_level"
	KindHowDidYouHear     Kind = "how_did_you_hear"
	KindCoverLetterText   Kind = "cover_letter_text"
	KindResumeText        Kind = "resume_text"
	KindConsent           Kind = "consent"
	KindUnsupported       Kind = "unsupported"
	KindOtherPerson       Kind = "other_person"
	KindCVFile            Kind = "cv_file"
	KindCoverLetterFile   Kind = "cover_letter_file"
	KindOtherFile         Kind = "other_file"
	KindGenericFile       Kind = "generic_file"
)

// AIMayAnswer reports whether the AI may draft a field of this kind when the profile and the CV
// have no value: only open questions. Facts about the owner (contact, links, dates, salary, …)
// are never guessed.
func (k Kind) AIMayAnswer() bool {
	switch k {
	case KindUnknown, KindCoverLetterText, KindSummary:
		return true
	}
	return false
}

// LibraryMayAnswer reports whether a saved answer may fill a field of this kind when the profile
// and the CV have no value.
func (k Kind) LibraryMayAnswer() bool {
	switch k {
	case KindConsent, KindUnsupported, KindCVFile, KindCoverLetterFile, KindOtherFile, KindGenericFile,
		KindAddressLine2, KindMiddleName, KindResumeText:
		return false
	}
	return true
}

// personal reports whether the kind is the owner's own personal data (never filled into a field
// about another person: a referee, an emergency contact).
func (k Kind) personal() bool {
	switch k {
	case KindGivenName, KindFamilyName, KindMiddleName, KindPreferredName, KindFullName, KindEmail, KindPhone,
		KindPhoneCountryCode, KindPhoneNational, KindStreet, KindAddressLine2, KindAddress, KindCity, KindPostalCode,
		KindPostalCity, KindRegion, KindCountry, KindLocation, KindLinkedIn, KindGitHub, KindWebsite, KindOtherLink:
		return true
	}
	return false
}

type sectionKind int

const (
	sectionAny sectionKind = iota
	sectionWork
	sectionEducation
)

var (
	workSection = Ps("work experience", "employment*", "=experience", "experience*", "work history", "career history",
		"munkatapasztalat*", "szakmai tapasztalat*", "korabbi munkahely*", "berufserfahrung*", "werdegang",
		"arbeitserfahrung*", "berufliche erfahrung*")
	educationSection = Ps("education*", "academic*", "oktatas*", "tanulmany*", "vegzettseg*", "kepzes*", "iskola*",
		"ausbildung*", "bildung*", "studium", "schulbildung", "hochschul*")
	// otherPerson are the words of a field about someone else.
	otherPerson = Ps("emergency*", "reference*", "referee*", "referrer*", "referred by", "referring", "recruiter*",
		"hiring manager", "manager s", "supervisor*", "parent*", "mother*", "father*", "guardian*", "next of kin",
		"anyja*", "apja*", "szulo*", "gondviselo*", "ertesitendo*", "ajanlo*", "referenci*", "notfall*", "referenz*",
		"vorgesetzt*", "eltern*", "kontaktperson*")
)

// sectionOf is what the field's section is about: its heading, else its name attribute
// ("education[0][school]").
func sectionOf(f Field) sectionKind {
	for _, words := range [][]string{Tokens(f.SectionHeading), AttrTokens(f.Name), AttrTokens(f.IDAttr)} {
		switch {
		case len(words) == 0:
		case anyMatch(educationSection, words):
			return sectionEducation
		case anyMatch(workSection, words):
			return sectionWork
		}
	}
	return sectionAny
}

// aboutOtherPerson reports whether the field asks about someone other than the owner.
func aboutOtherPerson(f Field) bool {
	for _, words := range [][]string{Tokens(f.Label), Tokens(f.AriaLabel), AttrTokens(f.Name), AttrTokens(f.IDAttr),
		Tokens(f.SectionHeading)} {
		if anyMatch(otherPerson, words) {
			return true
		}
	}
	return false
}

type kindRule struct {
	kind Kind
	// label patterns are matched against the label, the accessible name and the placeholder;
	// attr patterns against the name and id attributes (cut into words).
	label, attr  []Pattern
	autocomplete []string
	// question: the rule also matches long labels and questions ("Are you willing to relocate?");
	// other rules only match short labels (a field name, not a question).
	question bool
	section  sectionKind
	// notSection: the rule does not apply in a work or education section (there "Start date" is
	// the job's).
	notSection bool
	// types the rule applies to (nil: every type but file).
	types []FieldType
}

// maxDataLabelWords is the longest label a data field ("First name") has; longer ones are
// questions.
const maxDataLabelWords = 6

var (
	fileTypes = []FieldType{TypeFile}
	// textual fields take typed text.
	textual = []FieldType{TypeText, TypeEmail, TypeTel, TypeURL, TypeNumber, TypeDate, TypeMonth, TypeOther, TypeCombobox,
		TypeTextarea}
	// textualOrChoice also take a choice among options.
	textualOrChoice = append(slices.Clone(textual), TypeSelect, TypeRadio)
)

var kindRules = []kindRule{
	// Not for autofill at all.
	{kind: KindUnsupported, label: Ps("password*", "captcha*", "recaptcha", "jelszo*", "passwort*", "kennwort*"),
		attr: Ps("password*", "captcha*", "recaptcha*"), question: true, types: []FieldType{TypeText, TypeOther}},
	{kind: KindConsent, label: Ps("i agree", "i consent", "consent*", "privacy policy", "privacy notice", "privacy statement",
		"terms and conditions", "terms of use", "terms of service", "gdpr", "data protection", "i certify", "i confirm",
		"i acknowledge", "acknowledge*", "i understand", "i accept", "electronic signature", "e signature", "signature",
		"adatkezel*", "adatvedelm*", "hozzajarul*", "elfogad*", "nyilatkoz*", "tudomasul*", "datenschutz*", "einwillig*",
		"zustimm*", "ich bestatige", "ich stimme", "=agb", "einverstanden", "unterschrift"),
		attr: Ps("consent*", "gdpr", "privacy*", "terms", "agree*", "acknowledg*", "datenschutz*"), question: true},
	// Files.
	{kind: KindCoverLetterFile, label: Ps("cover letter", "covering letter", "motivation letter", "motivational letter",
		"letter of motivation", "motivacios level*", "kisero level*", "kiserolevel*", "anschreiben", "motivationsschreiben",
		"bewerbungsschreiben"), attr: Ps("cover letter", "coverletter*", "motivation*", "anschreiben"), question: true,
		types: fileTypes},
	{kind: KindCVFile, label: Ps("resume*", "cv", "curriculum vitae", "onelatrajz*", "lebenslauf*"),
		attr: Ps("resume*", "cv", "curriculum vitae", "lebenslauf*"), question: true, types: fileTypes},
	{kind: KindOtherFile, label: Ps("photo*", "picture*", "image*", "headshot", "transcript*", "certificate*", "diploma*",
		"portfolio", "work sample*", "writing sample*", "reference letter*", "recommendation*", "fenykep*", "kep",
		"bizonyitvany*", "oklevel*", "foto*", "lichtbild*", "zeugnis*", "zertifikat*", "arbeitsprobe*"),
		attr: Ps("photo*", "avatar*", "image*", "transcript*", "certificate*", "portfolio*"), question: true, types: fileTypes},
	{kind: KindGenericFile, label: Ps("attach*", "upload*", "document*", "file*", "melleklet*", "dokumentum*", "feltolt*",
		"dokument*", "anhang*", "anlage*", "unterlagen", "datei*"), attr: Ps("attach*", "upload*", "document*", "file*"),
		question: true, types: fileTypes},

	// Names.
	{kind: KindPreferredName, label: Ps("preferred name", "preferred first name", "nickname", "known as", "becenev*",
		"rufname"), attr: Ps("preferred name", "nickname"), types: textual},
	{kind: KindMiddleName, label: Ps("middle name", "middle initial", "middle names", "masodik keresztnev*",
		"zweiter vorname", "weitere vornamen"), attr: Ps("middle name", "middle initial"), autocomplete: []string{"additional-name"},
		types: textual},
	{kind: KindGivenName, label: Ps("first name", "given name*", "forename*", "firstname", "keresztnev*", "utonev*",
		"vorname*"), attr: Ps("first name", "firstname", "given name", "fname", "forename"), autocomplete: []string{"given-name"},
		types: textual},
	{kind: KindFamilyName, label: Ps("last name", "family name", "surname*", "lastname", "vezeteknev*", "csaladnev*",
		"nachname*", "familienname*", "zuname*"), attr: Ps("last name", "lastname", "family name", "surname", "lname"),
		autocomplete: []string{"family-name"}, types: textual},
	{kind: KindFullName, label: Ps("full name", "=name", "=your name", "legal name", "full legal name", "=applicant name",
		"=candidate name", "teljes nev*", "=nev", "=neve", "=neved", "=a neved", "vollstandiger name", "=ihr name",
		"vor und nachname", "vorname und nachname", "first and last name"), attr: Ps("=name", "full name", "fullname",
		"candidate name", "applicant name"), autocomplete: []string{"name"}, types: textual},

	// Contact.
	{kind: KindEmail, label: Ps("email*", "e mail*", "mail address", "emailcim*", "e mail cim*", "e mail adresse"),
		attr: Ps("email*", "e mail", "mail"), autocomplete: []string{"email"}, types: textual},
	{kind: KindPhoneCountryCode, label: Ps("country code", "dial code", "dialling code", "dialing code", "calling code",
		"phone country", "phone prefix", "phone code", "country phone code", "elohivo*", "orszagkod*", "orszaghivo*",
		"landervorwahl*", "landesvorwahl*", "=vorwahl"), attr: Ps("country code", "dial code", "phone country", "calling code",
		"phone prefix", "phone code"), autocomplete: []string{"tel-country-code"}, types: textualOrChoice},
	{kind: KindPhoneNational, autocomplete: []string{"tel-national"}, types: textual},
	{kind: KindPhone, label: Ps("phone*", "telephone*", "=mobile", "mobile number", "mobile phone", "=cell", "cell phone",
		"cellphone", "contact number", "=telefon", "telefonszam*", "telefonnummer*", "=mobil", "mobilszam*",
		"mobiltelefon*", "mobilnummer*", "=handy", "handynummer", "rufnummer*"), attr: Ps("phone*", "telephone*",
		"mobile*", "tel", "cell*", "telefon*", "mobil*"), autocomplete: []string{"tel"}, types: textual},

	// Address (of the owner; in a work or education section it would be the job's or the school's).
	{kind: KindAddressLine2, label: Ps("address line 2", "address 2", "=address2", "apartment*", "=suite", "=apt",
		"adresszusatz*", "emelet ajto"), attr: Ps("address line 2", "address 2", "address2", "line2"),
		autocomplete: []string{"address-line2", "address-line3"}, types: textual, notSection: true},
	{kind: KindStreet, label: Ps("street*", "address line 1", "address 1", "=address1", "street and number",
		"house number", "utca*", "hazszam*", "strasse*", "hausnummer*"), attr: Ps("street*", "address line 1",
		"address1", "line1"), autocomplete: []string{"address-line1", "street-address"}, types: textual, notSection: true},
	{kind: KindPostalCity, label: Ps("plz ort", "plz wohnort", "postleitzahl ort", "postal code city", "zip city",
		"iranyitoszam telepules", "iranyitoszam varos"), types: textual, notSection: true},
	{kind: KindPostalCode, label: Ps("postal code", "postcode", "post code", "=zip", "zip code", "zipcode", "zip postal*",
		"iranyitoszam*", "=irsz", "=plz", "postleitzahl*"), attr: Ps("postal code", "postcode", "zip*", "plz"),
		autocomplete: []string{"postal-code"}, types: textual, notSection: true},
	{kind: KindCity, label: Ps("city", "town", "=city town", "varos*", "telepules*", "helyseg*", "=stadt", "=ort",
		"=wohnort", "=ort stadt"), attr: Ps("city", "town", "stadt", "ort"), autocomplete: []string{"address-level2"},
		types: textualOrChoice, notSection: true},
	{kind: KindRegion, label: Ps("=state", "=state province", "=state region", "province", "=region", "county",
		"state province region", "megye*", "bundesland*", "=kanton"), attr: Ps("=state", "province", "region", "county"),
		autocomplete: []string{"address-level1"}, types: textualOrChoice, notSection: true},
	{kind: KindCountry, label: Ps("country", "country of residence", "country region", "=orszag", "lakhely orszag*",
		"=land", "=wohnland", "=staat"), attr: Ps("country*", "land"), autocomplete: []string{"country", "country-name"},
		types: textualOrChoice, notSection: true},
	{kind: KindAddress, label: Ps("=address", "home address", "mailing address", "postal address", "residential address",
		"current address", "=cim", "lakcim*", "levelezesi cim*", "=adresse", "=anschrift", "=wohnadresse",
		"postanschrift"), attr: Ps("=address", "home address", "mailing address", "adresse"), types: textual, notSection: true},
	{kind: KindLocation, label: Ps("=location", "current location", "where are you based", "where do you live",
		"where are you located", "city and country", "lakohely*", "tartozkodasi hely*", "=wohnort land",
		"aktueller wohnort", "=standort"), attr: Ps("=location", "current location"), question: true,
		types: textual, notSection: true},

	// Links.
	{kind: KindLinkedIn, label: Ps("linkedin*", "linked in"), attr: Ps("linkedin*"), question: true, types: textual},
	{kind: KindGitHub, label: Ps("github*", "git hub"), attr: Ps("github*"), question: true, types: textual},
	{kind: KindOtherLink, label: Ps("twitter*", "stack overflow", "stackoverflow", "dribbble", "behance", "gitlab",
		"bitbucket", "kaggle", "=medium", "=blog", "other website", "other link", "other url", "additional link*"),
		attr: Ps("twitter*", "gitlab", "dribbble", "behance", "other website", "other link"), types: textual},
	{kind: KindWebsite, label: Ps("website*", "web site", "portfolio*", "personal site", "homepage", "home page",
		"=url", "personal url", "weboldal*", "honlap*", "webseite*", "internetseite*", "webprasenz*"),
		attr: Ps("website*", "portfolio*", "homepage", "=url", "web"), autocomplete: []string{"url"}, types: textual},

	// The current or latest job, and the one applied for.
	{kind: KindAppliedPosition, label: Ps("position applied for", "role applied for", "job applied for", "applying for",
		"position you are applying", "megpalyazott*", "palyazott pozicio*", "beworbene stelle", "beworbene position",
		"=gewunschte stelle"), question: true, types: textualOrChoice},
	{kind: KindCurrentCompany, label: Ps("current company", "current employer", "present employer",
		"most recent employer", "latest employer", "=employer", "=company", "=company name", "=employer name",
		"jelenlegi munkaltato*", "jelenlegi ceg*", "=munkaltato", "=munkahely", "=cegnev", "=ceg", "aktueller arbeitgeber",
		"derzeitiger arbeitgeber", "=arbeitgeber", "=firma", "=unternehmen"), attr: Ps("current company",
		"current employer", "employer", "company"), autocomplete: []string{"organization"}, types: textual},
	{kind: KindCurrentTitle, label: Ps("current title", "current job title", "job title", "current position",
		"current role", "most recent title", "most recent job title", "jelenlegi pozicio*", "jelenlegi munkakor*",
		"=beosztas", "berufsbezeichnung", "jobtitel", "aktuelle position", "derzeitige position"),
		attr: Ps("current title", "job title"), autocomplete: []string{"organization-title"}, types: textual},
	{kind: KindCurrentTitle, label: Ps("=title", "=position", "=role", "=munkakor", "=pozicio"), section: sectionWork,
		types: textual},
	{kind: KindYearsExperience, label: Ps("years+experience", "years+experienced", "how many years", "experience in years",
		"ev+tapasztalat*", "eves+tapasztalat*", "hany ev*", "jahre+erfahrung*", "jahre+berufserfahrung*",
		"berufserfahrung in jahren"), attr: Ps("years experience", "years of experience", "experience years"), question: true},
	{kind: KindWorkStart, label: Ps("=from", "start date", "=start", "start month", "start year", "=kezdes",
		"kezdes datuma", "=von", "=beginn", "startdatum"), section: sectionWork},
	{kind: KindWorkEnd, label: Ps("=to", "end date", "=end", "end month", "end year", "=befejezes", "befejezes datuma",
		"=bis", "=ende", "enddatum"), section: sectionWork},
	{kind: KindWorkDescription, label: Ps("description", "role description", "responsibilities", "=summary", "leiras*",
		"feladat*", "beschreibung*", "aufgaben*", "tatigkeit*"), section: sectionWork, question: true, types: textual},
	{kind: KindWorkLocation, label: Ps("=location", "=helyszin", "=ort", "=standort"), section: sectionWork, types: textual},
	{kind: KindCurrentlyWorkHere, label: Ps("currently work here", "current job", "current position", "current role",
		"=present", "still working", "jelenleg is itt dolgozom", "jelenleg is", "jelenlegi munkahely*", "arbeite derzeit",
		"derzeitige stelle", "bis heute", "aktuelle stelle"), section: sectionWork, question: true,
		types: []FieldType{TypeCheckbox}},

	// Education.
	{kind: KindEducationLevel, label: Ps("highest level of education", "education level", "level of education",
		"highest degree", "highest education", "highest qualification", "legmagasabb iskolai vegzettseg*",
		"iskolai vegzettseg*", "legmagasabb vegzettseg*", "hochster abschluss", "bildungsabschluss",
		"hochster bildungsabschluss", "schulabschluss"), question: true, types: textualOrChoice},
	{kind: KindSchool, label: Ps("school*", "university", "college", "institution", "educational institution",
		"egyetem*", "iskola*", "intezmeny*", "foiskola*", "oktatasi intezmeny*", "hochschule*", "universitat*",
		"bildungseinrichtung*", "=schule"), attr: Ps("school*", "university", "college", "institution"),
		types: textualOrChoice},
	{kind: KindDegree, label: Ps("=degree", "degree type", "type of degree", "=qualification", "=diploma", "=vegzettseg",
		"=fokozat", "=kepesites", "=abschluss", "=studienabschluss", "abschlussart"), attr: Ps("degree*"),
		types: textualOrChoice},
	{kind: KindFieldOfStudy, label: Ps("field of study", "=major", "=discipline", "area of study", "=specialization",
		"=specialisation", "=szak", "szakirany*", "=studienfach", "=studiengang", "=fachrichtung"),
		attr: Ps("field of study", "major", "discipline"), types: textualOrChoice},
	{kind: KindGraduation, label: Ps("graduation*", "year of graduation", "=end date", "=to", "=end", "vegzes eve*",
		"vegzes datuma", "abschlussjahr", "abschlussdatum", "=bis"), section: sectionEducation},
	{kind: KindEducationStart, label: Ps("=start date", "=from", "=start", "=von", "=beginn", "kezdes*"),
		section: sectionEducation},

	// The CV's own texts.
	{kind: KindSummary, label: Ps("=summary", "professional summary", "profile summary", "career summary",
		"=professional profile", "=osszefoglalo", "szakmai osszefoglalo*", "=zusammenfassung", "=kurzprofil",
		"=profil"), types: textual, notSection: true},
	{kind: KindHeadline, label: Ps("=headline", "professional headline", "=szakmai cim"), types: textual},

	// Work authorisation.
	{kind: KindSponsorship, label: Ps("sponsor*", "szponzor*", "sponsoring*", "visumsponsor*", "require* sponsor*",
		"need* sponsor*", "visa sponsor*", "sponsorship for*"), attr: Ps("sponsor*"), question: true},
	{kind: KindWorkAuthorised, label: Ps("authorized to work", "authorised to work", "legally authorized",
		"legally authorised", "eligible to work", "right to work", "work permit", "work authorization",
		"work authorisation", "permitted to work", "allowed to work", "munkavallalasi engedel*", "dolgozni jogosult*",
		"munkavallalasra jogosult*", "arbeitserlaubnis*", "arbeitsgenehmigung*", "arbeitsberechtigung*",
		"berechtigt+arbeiten"), attr: Ps("work authori*", "authorized", "authorised", "work permit"), question: true},
	{kind: KindVisaStatus, label: Ps("visa status", "visa type", "immigration status", "type of visa",
		"=visa", "vizum*", "aufenthaltstitel*", "aufenthaltsstatus*", "=visum"), question: true},
	{kind: KindCitizenship, label: Ps("citizenship*", "=nationality", "allampolgarsag*", "staatsangehorigkeit*",
		"staatsburgerschaft*"), attr: Ps("citizenship", "nationality"), types: textualOrChoice},

	// Salary.
	{kind: KindCurrentSalary, label: Ps("current salary", "current compensation", "current base salary",
		"present salary", "salary history", "jelenlegi fizetes*", "jelenlegi ber*", "aktuelles gehalt*",
		"derzeitiges gehalt*", "jetziges gehalt*"), question: true},
	{kind: KindSalaryCurrency, label: Ps("=currency", "salary currency", "=penznem", "=valuta", "=wahrung"),
		types: textualOrChoice},
	{kind: KindSalaryExpectation, label: Ps("salary expectation*", "expected salary", "desired salary",
		"salary requirement*", "compensation expectation*", "expected compensation", "desired compensation",
		"salary+expect*", "salary+desired", "pay expectation*", "expected pay", "=salary", "beriveny*", "berigeny*",
		"fizetesi igeny*", "elvart fizetes*", "elvart ber*", "ber+elvaras*", "fizetes+elvaras*", "gehaltsvorstellung*",
		"gehaltswunsch*", "wunschgehalt*", "gehaltserwartung*", "=gehalt"), attr: Ps("salary*", "compensation*"),
		question: true},

	// Availability.
	{kind: KindNoticePeriod, label: Ps("notice period", "=notice", "period of notice", "felmondasi ido*",
		"kundigungsfrist*"), attr: Ps("notice period", "notice"), question: true},
	{kind: KindEarliestStart, label: Ps("earliest start*", "start date", "available start", "availability date",
		"available from", "date available", "when can you start", "when could you start", "when are you available",
		"=availability", "kezdesi idopont*", "kezdes idopontja", "munkaba allas*", "mikor tudsz kezdeni",
		"mikor tud kezdeni", "eintrittsdatum", "eintrittstermin", "fruhestmoglich*", "fruhester eintritt*",
		"verfugbar ab", "starttermin", "=verfugbarkeit"), attr: Ps("start date", "earliest start", "availability"),
		question: true, notSection: true},
	{kind: KindRelocation, label: Ps("relocat*", "willing to move", "open to moving", "koltoz*", "relokac*",
		"umzug*", "umziehen", "umzugsbereit*"), attr: Ps("relocat*"), question: true},
	{kind: KindRemote, label: Ps("remote*", "work arrangement*", "work model", "working model", "hybrid*", "on site",
		"onsite", "in office", "from the office", "home office", "tavmunka*", "munkavegzes modja", "munkarend*",
		"arbeitsmodell*", "mobiles arbeiten"), attr: Ps("remote*", "work arrangement", "work model"), question: true},
	{kind: KindDrivingCategories, label: Ps("licence categor*", "license categor*", "driving licence class*",
		"driver s license class*", "jogositvany kategori*", "jogositvany+kategori*", "fuhrerscheinklasse*",
		"fuhrerschein klasse*"), types: textual},
	{kind: KindDrivingLicence, label: Ps("driving licen*", "driver s licen*", "drivers licen*", "driver licen*",
		"jogositvany*", "vezetoi engedely*", "fuhrerschein*"), attr: Ps("driving licen*", "drivers licen*",
		"driver licen*"), question: true},

	// Languages.
	{kind: KindLanguages, label: Ps("=languages", "languages spoken", "spoken languages", "language skills",
		"languages you speak", "which languages", "nyelvtudas*", "nyelvismeret*", "idegen nyelv*", "beszelt nyelv*",
		"sprachkenntnisse*", "=sprachen", "fremdsprachen*"), attr: Ps("languages"), question: true},

	// Asked of the owner only.
	{kind: KindHowDidYouHear, label: Ps("how did you hear", "how did you find", "where did you hear", "where did you find",
		"how did you learn about", "referral source", "=source", "honnan hallott*", "honnan ertesult*",
		"honnan szerzett*", "honnan talalt*", "aufmerksam geworden", "wie haben sie von", "wie sind sie auf"),
		attr: Ps("hear about", "how did you hear", "source", "referral source"), question: true},
	{kind: KindCoverLetterText, label: Ps("cover letter", "covering letter", "motivation letter", "motivational letter",
		"letter of motivation", "motivacios level*", "kisero level*", "kiserolevel*", "anschreiben", "motivationsschreiben"),
		attr: Ps("cover letter", "coverletter*", "motivation letter"), question: true,
		types: []FieldType{TypeTextarea, TypeText}},
	{kind: KindResumeText, label: Ps("paste your resume", "paste your cv", "resume text", "cv text", "=resume", "=cv"),
		attr: Ps("resume text"), question: true, types: []FieldType{TypeTextarea}},
}

// languageLevelWords mark a question about how well the owner speaks a language.
var languageLevelWords = Ps("level", "proficiency", "skill*", "fluency", "how well", "knowledge", "szint*",
	"nyelvtudas*", "nyelvismeret*", "ismeret*", "kenntnis*", "niveau", "sprachniveau")

// classifyKind says what a field asks for; KindUnknown when no rule matches. The language code of
// a language-level question comes back too.
func classifyKind(f Field) (Kind, string) {
	section := sectionOf(f)
	other := aboutOtherPerson(f)
	label := [][]string{Tokens(f.Label), Tokens(f.AriaLabel)}
	placeholder := Tokens(f.Placeholder)
	attrs := [][]string{AttrTokens(f.Name), AttrTokens(f.IDAttr)}
	long := longQuestion(f)
	auto := strings.Fields(strings.ToLower(f.Autocomplete))

	best, bestScore, bestWeight := KindUnknown, 0.0, 0
	consider := func(k Kind, score float64, weight int) {
		if score > bestScore || (score == bestScore && weight > bestWeight) {
			best, bestScore, bestWeight = k, score, weight
		}
	}
	for _, r := range kindRules {
		if !typeAllowed(r, f.Type) || (r.section != sectionAny && r.section != section) ||
			(r.notSection && section != sectionAny) || (other && r.kind.personal()) {
			continue
		}
		for _, a := range r.autocomplete {
			for _, tok := range auto {
				if tok == a {
					consider(r.kind, 1, 100)
				}
			}
		}
		if long && !r.question {
			continue
		}
		for _, words := range label {
			if p, ok := bestMatch(r.label, words); ok {
				consider(r.kind, scoreOf(p, 1), p.weight)
			}
		}
		if p, ok := bestMatch(r.label, placeholder); ok && !hasText(label) {
			consider(r.kind, scoreOf(p, 0.85), p.weight)
		}
		for _, words := range attrs {
			if p, ok := bestMatch(r.attr, words); ok {
				consider(r.kind, scoreOf(p, 0.8), p.weight)
			}
		}
	}
	if best == KindUnknown || best == KindLanguages {
		if lang, ok := languageLevelQuestion(f); ok {
			return KindLanguageLevel, lang
		}
	}
	if best == KindUnknown && !other {
		switch f.Type {
		case TypeEmail:
			return KindEmail, ""
		case TypeTel:
			return KindPhone, ""
		}
	}
	if best == KindUnknown && other {
		return KindOtherPerson, ""
	}
	return best, ""
}

func typeAllowed(r kindRule, t FieldType) bool {
	if r.types == nil {
		return t != TypeFile
	}
	for _, allowed := range r.types {
		if allowed == t {
			return true
		}
	}
	return false
}

func scoreOf(p Pattern, factor float64) float64 {
	switch p.kind {
	case whole:
		return 0.95 * factor
	case allOf:
		return 0.8 * factor
	}
	return 0.85 * factor
}

func hasText(texts [][]string) bool {
	for _, t := range texts {
		if len(t) > 0 {
			return true
		}
	}
	return false
}

// longQuestion reports whether the field's label is a question rather than a field name.
func longQuestion(f Field) bool {
	q := strings.TrimSpace(f.Question())
	return len(Tokens(q)) > maxDataLabelWords || utf8.RuneCountInString(q) > 80
}

// languageLevelQuestion recognises "English level", "Angol nyelvtudás", "Englischkenntnisse":
// a language's name with a word about level, or a language's name with level options.
func languageLevelQuestion(f Field) (string, bool) {
	words := Tokens(f.Question())
	lang, ok := languageIn(words)
	if !ok {
		return "", false
	}
	if anyMatch(languageLevelWords, words) || len(words) <= 2 {
		return lang, true
	}
	for _, o := range f.Options {
		if _, ok := LanguageLevelOf(o.Label); ok {
			return lang, true
		}
	}
	return "", false
}
