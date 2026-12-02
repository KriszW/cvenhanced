package domain

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// Facts are what a plan fills from: the application profile, the CVs and the listing.
type Facts struct {
	Profile contracts.ApplicationProfile
	// ProfileSaved is false while the profile is the default built from the CV: its yes/no
	// answers (sponsorship, relocation, licence) are then unknown, not "no".
	ProfileSaved bool
	// MainCV is the saved main CV (nil while only the sample exists); Tailored the listing's ready
	// tailored CV (nil when there is none).
	MainCV   *cvdoc.Document
	Tailored *cvdoc.Document
	Listing  *contracts.JobListing
	// Language is the base language the form is written in ("en", "hu", "de", …).
	Language string
	Today    time.Time
}

// cv is the CV texts come from: the tailored one when there is one, else the main one.
func (fx *Facts) cv() (*cvdoc.Document, Source) {
	if fx.Tailored != nil {
		return fx.Tailored, SourceTailoredCV
	}
	if fx.MainCV != nil {
		return fx.MainCV, SourceCV
	}
	return nil, SourceNone
}

// datesCV is the CV dates come from (the main CV's, which a tailored CV keeps).
func (fx *Facts) datesCV() (*cvdoc.Document, Source) {
	if fx.MainCV != nil {
		return fx.MainCV, SourceCV
	}
	return fx.cv()
}

// value is what the profile or the CV gives for a field, before it is written into the field.
type value struct {
	// text is what to type into a text field.
	text string
	// texts name the right option (the first counts most); text is tried first.
	texts []string
	// boolean is a yes/no answer.
	boolean *bool
	// date is a CV date (YYYY-MM or YYYY-MM-DD).
	date string
	// number is a numeric answer (years, an amount in major units, days).
	number *float64
	// multi are several answers (spoken languages, work arrangements) for a checkbox group.
	multi []string
	// score scores an option (instead of the texts).
	score func(Option) float64
	// multiScore scores an option of a checkbox group: tick it when > 0.
	multiScore func(Option) float64
	source     Source
	confidence float64
	review     bool
	reason     Reason
}

func textValue(s string, src Source) (value, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return value{}, false
	}
	return value{text: s, source: src, confidence: 0.9}, true
}

func boolValue(b bool, src Source, confidence float64) value {
	return value{boolean: &b, source: src, confidence: confidence}
}

// address is the owner's postal address: the profile's when it has one, else the CV's.
func (fx *Facts) address() (contracts.PostalAddress, Source) {
	a := fx.Profile.Contact.Address
	if a != (contracts.PostalAddress{}) {
		return a, SourceProfile
	}
	if fx.MainCV != nil {
		l := fx.MainCV.Basics.Location
		return contracts.PostalAddress{Street: l.Address, PostalCode: l.PostalCode, City: l.City, Region: l.Region,
			CountryCode: l.CountryCode}, SourceCV
	}
	return a, SourceProfile
}

// names are the owner's given and family name: the profile's, else the CV's name split at its
// last space (family name first in a Hungarian CV).
func (fx *Facts) names() (given, family string, src Source) {
	c := fx.Profile.Contact
	if c.GivenName != "" || c.FamilyName != "" {
		return c.GivenName, c.FamilyName, SourceProfile
	}
	if fx.MainCV == nil {
		return "", "", SourceNone
	}
	name := strings.TrimSpace(fx.MainCV.Basics.Name)
	i := strings.LastIndexByte(name, ' ')
	if i < 0 {
		return name, "", SourceCV
	}
	if baseLanguage(fx.MainCV.Layout.Language) == "hu" {
		j := strings.IndexByte(name, ' ')
		return strings.TrimSpace(name[j+1:]), name[:j], SourceCV
	}
	return strings.TrimSpace(name[:i]), name[i+1:], SourceCV
}

func (fx *Facts) email() (string, Source) {
	if e := fx.Profile.Contact.Email; e != "" {
		return e, SourceProfile
	}
	if fx.MainCV != nil {
		return fx.MainCV.Basics.Email, SourceCV
	}
	return "", SourceNone
}

func (fx *Facts) phone() (Phone, Source) {
	addr, _ := fx.address()
	if p := fx.Profile.Contact.Phone; p != "" {
		return ParsePhone(p, addr.CountryCode), SourceProfile
	}
	if fx.MainCV != nil && fx.MainCV.Basics.Phone != "" {
		return ParsePhone(fx.MainCV.Basics.Phone, addr.CountryCode), SourceCV
	}
	return Phone{}, SourceNone
}

// link finds a link by its network's name: the profile's field, else a CV profile whose network
// or address names it.
func (fx *Facts) link(profileValue, network string) (string, Source) {
	if profileValue != "" {
		return profileValue, SourceProfile
	}
	if fx.MainCV != nil {
		for _, p := range fx.MainCV.Basics.Profiles {
			if strings.Contains(Fold(p.Network), network) || strings.Contains(strings.ToLower(p.URL), network+".") {
				return p.URL, SourceCV
			}
		}
	}
	return "", SourceNone
}

var genericOtherLink = Ps("other website", "other link", "other url", "additional link*", "=blog")

// otherLink is a link the profile or the CV lists under the network the label names, or the
// first other one for "Other website".
func (fx *Facts) otherLink(f Field) (string, Source) {
	words := Tokens(f.Question())
	for _, l := range fx.Profile.Links.Other {
		if name := Normalise(l.Label); name != "" && containsWords(strings.Join(words, " "), name) {
			return l.URL, SourceProfile
		}
	}
	if fx.MainCV != nil {
		for _, p := range fx.MainCV.Basics.Profiles {
			if name := Normalise(p.Network); name != "" && containsWords(strings.Join(words, " "), name) {
				return p.URL, SourceCV
			}
		}
	}
	if !anyMatch(genericOtherLink, words) {
		return "", SourceNone
	}
	if len(fx.Profile.Links.Other) > 0 {
		return fx.Profile.Links.Other[0].URL, SourceProfile
	}
	if fx.MainCV != nil {
		for _, p := range fx.MainCV.Basics.Profiles {
			n := Fold(p.Network)
			if !strings.Contains(n, "linkedin") && !strings.Contains(n, "github") {
				return p.URL, SourceCV
			}
		}
	}
	return "", SourceNone
}

var (
	groupIndexPattern = regexp.MustCompile(`\[(\d+)\]|[_\-.](\d+)(?:[_\-.\]]|$)`)
	// headingNumber is the number a repeated section's heading ends with ("Work Experience 2"),
	// counted from one.
	headingNumber = regexp.MustCompile(`\s(\d{1,2})\s*$`)
)

// groupIndex is the position of a repeated group a field belongs to, newest first from 0: the
// number its section's heading ends with ("Work Experience 2": 1), else the index in its name or
// id ("work[1][title]": 1).
func groupIndex(f Field) int {
	if m := headingNumber.FindStringSubmatch(f.SectionHeading); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 1 {
			return n - 1
		}
	}
	for _, s := range []string{f.Name, f.IDAttr} {
		if m := groupIndexPattern.FindStringSubmatch(s); m != nil {
			raw := m[1]
			if raw == "" {
				raw = m[2]
			}
			if n, err := strconv.Atoi(raw); err == nil && n < 50 {
				return n
			}
		}
	}
	return 0
}

// experienceWords are the words of a question about the owner's whole experience; any other
// word ("…with Go") makes it a question about one skill, which the CV's dates cannot answer.
var experienceWords = []string{"how", "many", "years", "year", "yrs", "of", "experience", "experienced", "do", "you",
	"have", "total", "professional", "work", "working", "relevant", "overall", "industry", "in", "the", "a", "an", "your",
	"full", "time", "please", "enter", "number", "hany", "ev", "eves", "evnyi", "tapasztalat", "tapasztalata",
	"tapasztalatod", "tapasztalattal", "tapasztalatod", "rendelkezel", "rendelkezik", "szakmai", "osszes", "munka",
	"munkatapasztalat", "wie", "viele", "jahre", "jahren", "berufserfahrung", "erfahrung", "haben", "sie", "besitzen",
	"insgesamt", "gesamt", "relevante", "anzahl", "der", "an"}

func generalExperienceQuestion(f Field) bool {
	for _, w := range Tokens(f.Question()) {
		if !slices.Contains(experienceWords, w) && !strings.HasPrefix(w, "tapasztalat") && !strings.HasPrefix(w, "berufserfahrung") {
			return false
		}
	}
	return true
}

var (
	monthPeriod = Ps("month*", "monthly", "per month", "havi*", "havonta", "monatlich*", "monat*", "brutto havi*")
	yearPeriod  = Ps("year*", "annual*", "yearly", "per annum", "p a", "eves", "evi", "jahrlich*", "jahres*", "jahr")
	hourPeriod  = Ps("hour*", "hourly", "orabe*", "oradij*", "stundenlohn*", "stundlich*", "stunde*")
	netWords    = Ps("net", "netto*", "after tax")
)

// salaryPeriodOf is the pay period a salary question names ("" when none).
func salaryPeriodOf(words []string) contracts.SalaryPeriod {
	switch {
	case anyMatch(hourPeriod, words):
		return contracts.SalaryHour
	case anyMatch(monthPeriod, words):
		return contracts.SalaryMonth
	case anyMatch(yearPeriod, words):
		return contracts.SalaryYear
	}
	return ""
}

// minorDigits are ISO 4217's minor-unit digits (2 unless listed), as the web app's money input.
var minorDigits = map[string]int{
	"BIF": 0, "CLP": 0, "DJF": 0, "GNF": 0, "ISK": 0, "JPY": 0, "KMF": 0, "KRW": 0, "PYG": 0, "RWF": 0, "UGX": 0,
	"UYI": 0, "VND": 0, "VUV": 0, "XAF": 0, "XOF": 0, "XPF": 0, "BHD": 3, "IQD": 3, "JOD": 3, "KWD": 3, "LYD": 3,
	"OMR": 3, "TND": 3, "CLF": 4, "UYW": 4,
}

// MajorAmount is an amount of minor units in major units (2 400 000 000 fillér: 24 000 000 HUF).
func MajorAmount(minor int64, currency string) float64 {
	digits, ok := minorDigits[currency]
	if !ok {
		digits = 2
	}
	return float64(minor) / math.Pow10(digits)
}

// groupDigits writes a whole number with the language's thousands separator.
func groupDigits(n int64, lang string) string {
	s := strconv.FormatInt(n, 10)
	sep := ","
	switch lang {
	case "hu":
		sep = " "
	case "de":
		sep = "."
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(r)
	}
	return b.String()
}

func formatNumber(v float64) string {
	if v == math.Trunc(v) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', 2, 64)
}

var periodWords = map[string]map[contracts.SalaryPeriod]string{
	"en": {contracts.SalaryYear: "per year", contracts.SalaryMonth: "per month", contracts.SalaryHour: "per hour"},
	"hu": {contracts.SalaryYear: "/ év", contracts.SalaryMonth: "/ hó", contracts.SalaryHour: "/ óra"},
	"de": {contracts.SalaryYear: "pro Jahr", contracts.SalaryMonth: "pro Monat", contracts.SalaryHour: "pro Stunde"},
}

func wordsFor[T any](m map[string]T, lang string) T {
	if v, ok := m[lang]; ok {
		return v
	}
	return m["en"]
}

// salary is the expected salary as the question asks it: in its period (a yearly amount is
// divided by twelve for a monthly question, and the other way round), never for a net or hourly
// question the profile does not answer, nor in another currency than the one the question names.
func (fx *Facts) salary(f Field) (value, bool) {
	s := fx.Profile.Salary
	if s == nil {
		return value{}, false
	}
	words := Tokens(f.Question() + " " + f.HelpText)
	if anyMatch(netWords, words) {
		return value{reason: ReasonNoData, review: true}, false
	}
	for code := range currencyWords {
		if code != s.Amount.Currency && slices.Contains(words, strings.ToLower(code)) {
			return value{reason: ReasonNoData, review: true}, false
		}
	}
	amount := MajorAmount(s.Amount.AmountMinor, s.Amount.Currency)
	period := s.Period
	v := value{source: SourceProfile, confidence: 0.9}
	if asked := salaryPeriodOf(words); asked != "" && asked != period {
		switch {
		case asked == contracts.SalaryMonth && period == contracts.SalaryYear:
			amount = math.Round(amount / 12)
		case asked == contracts.SalaryYear && period == contracts.SalaryMonth:
			amount *= 12
		default:
			return value{reason: ReasonNoData, review: true}, false
		}
		period, v.review, v.reason, v.confidence = asked, true, ReasonDerivedValue, 0.75
	}
	v.number = &amount
	text := groupDigits(int64(math.Round(amount)), fx.Language) + " " + s.Amount.Currency
	if salaryPeriodOf(words) == "" {
		text += " " + wordsFor(periodWords, fx.Language)[period]
	}
	v.text = text
	v.score = func(o Option) float64 { return rangeScore(o, amount) }
	return v, true
}

var (
	weekUnit  = Ps("week*", "het*", "hete*", "woche*")
	monthUnit = Ps("month*", "honap*", "monat*")
)

var noticeWords = map[string][3]string{
	"en": {"Immediately", "%d days", "%d day"},
	"hu": {"Azonnal", "%d nap", "%d nap"},
	"de": {"Sofort", "%d Tage", "%d Tag"},
}

func (fx *Facts) notice(f Field) (value, bool) {
	p := fx.Profile
	if p.NoticePeriodDays == nil && p.NoticePeriodText == "" {
		return value{}, false
	}
	v := value{source: SourceProfile, confidence: 0.9, text: p.NoticePeriodText}
	if p.NoticePeriodDays == nil {
		return v, true
	}
	days := float64(*p.NoticePeriodDays)
	words := wordsFor(noticeWords, fx.Language)
	if v.text == "" {
		switch days {
		case 0:
			v.text = words[0]
		case 1:
			v.text = fmt.Sprintf(words[2], 1)
		default:
			v.text = fmt.Sprintf(words[1], int(days))
		}
	}
	n := days
	label := Tokens(f.Question())
	switch {
	case anyMatch(weekUnit, label):
		n = math.Ceil(days / 7)
	case anyMatch(monthUnit, label):
		n = math.Ceil(days / 30)
	}
	if n != days {
		v.reason = ReasonDerivedValue
	}
	v.number = &n
	v.score = func(o Option) float64 {
		r, ok := durationDays(o.Label)
		if !ok {
			return 0
		}
		if r.contains(days) {
			return 1
		}
		return 0
	}
	return v, true
}

func (fx *Facts) earliestStart() (value, bool) {
	start := fx.Profile.EarliestStart
	if start == "" {
		return value{}, false
	}
	v := value{date: start, source: SourceProfile, confidence: 0.9}
	today := fx.Today.UTC().Format(time.DateOnly)
	if start < today {
		v.date, v.review, v.reason = today, true, ReasonDerivedValue
	}
	return v, true
}

// authorisationTarget is the country (or the EU) a work-authorisation question is about: the one
// it names, else where the listing is.
func (fx *Facts) authorisationTarget(f Field) string {
	if c := CountriesIn(f.Question() + " " + f.HelpText); len(c) > 0 {
		return c[0]
	}
	if fx.Listing != nil {
		if c := CountriesIn(fx.Listing.Location); len(c) > 0 {
			return c[0]
		}
	}
	return ""
}

// authorised says whether the owner may work in target: covered by one of the profile's regions
// (certain or not), false when none covers it, unknown when the profile names none.
func (fx *Facts) authorised(target string) (covered, certain, known bool) {
	regions := fx.Profile.WorkAuthorisation.AuthorisedRegions
	if len(regions) == 0 || target == "" {
		return false, false, false
	}
	for _, r := range regions {
		if code := CountryCode(r); code != "" {
			if c, sure := RegionCovers(code, target); c {
				return true, sure, true
			}
		}
	}
	return false, true, true
}

var modeWords = map[contracts.RemotePreference][]Pattern{
	contracts.RemoteOnsite: Ps("on site", "onsite", "office*", "in person", "irodai*", "irodaban", "helyszini*", "vor ort",
		"buro*", "prasenz*"),
	contracts.RemoteHybrid: Ps("hybrid*", "hibrid*"),
	contracts.RemoteRemote: Ps("remote*", "home office", "work from home", "wfh", "tavmunka*", "otthoni*", "mobiles arbeiten",
		"fully remote"),
	contracts.RemoteAny: Ps("any", "flexible", "no preference", "open to all", "either", "mindegy", "barmelyik",
		"rugalmas*", "egal", "flexibel", "keine praferenz"), //nolint:misspell // German: flexible
}

// modeOf is the work arrangement a text names.
func modeOf(text string) (contracts.RemotePreference, bool) {
	words := Tokens(text)
	for _, m := range []contracts.RemotePreference{contracts.RemoteHybrid, contracts.RemoteRemote, contracts.RemoteOnsite, contracts.RemoteAny} {
		if anyMatch(modeWords[m], words) {
			return m, true
		}
	}
	return "", false
}

var modeText = map[string]map[contracts.RemotePreference]string{
	"en": {contracts.RemoteOnsite: "On-site", contracts.RemoteHybrid: "Hybrid", contracts.RemoteRemote: "Remote",
		contracts.RemoteAny: "Flexible"},
	"hu": {contracts.RemoteOnsite: "Irodai", contracts.RemoteHybrid: "Hibrid", contracts.RemoteRemote: "Távmunka",
		contracts.RemoteAny: "Rugalmas"},
	"de": {contracts.RemoteOnsite: "Vor Ort", contracts.RemoteHybrid: "Hybrid", contracts.RemoteRemote: "Remote",
		contracts.RemoteAny: "Flexibel"}, //nolint:misspell // German: flexible
}

func (fx *Facts) remote(f Field) (value, bool) {
	if !fx.ProfileSaved {
		return value{}, false
	}
	pref := fx.Profile.RemotePreference
	v := value{source: SourceProfile, confidence: 0.85, text: wordsFor(modeText, fx.Language)[pref]}
	v.score = func(o Option) float64 {
		if m, ok := modeOf(o.Label); ok && m == pref {
			return 1
		}
		return 0
	}
	v.multiScore = func(o Option) float64 {
		m, ok := modeOf(o.Label)
		if ok && (m == pref || pref == contracts.RemoteAny) {
			return 1
		}
		return 0
	}
	// A yes/no question about one arrangement ("Are you open to working on-site?"), asked with a
	// checkbox or Yes/No options.
	if asked, ok := modeOf(f.Question()); ok && asked != contracts.RemoteAny && (f.Type == TypeCheckbox || yesNoOptions(f.Options)) {
		yes := pref == asked || pref == contracts.RemoteAny || (pref == contracts.RemoteHybrid && asked == contracts.RemoteOnsite)
		v.boolean = &yes
		v.review = pref != asked && pref != contracts.RemoteAny
	}
	return v, true
}

// yesNoOptions reports whether options answer yes or no (one of each, at least).
func yesNoOptions(options []Option) bool {
	yes, no := false, false
	for _, o := range options {
		if isPlaceholder(o) {
			continue
		}
		if b, ok := YesNoOf(o); ok {
			yes, no = yes || b, no || !b
		}
	}
	return yes && no
}

// languagesList is the CV's spoken languages as one line: "English (C1), Hungarian (native)".
func languagesList(items []cvdoc.LanguageItem, lang string) string {
	parts := make([]string, 0, len(items))
	for _, l := range items {
		if l.Language == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", l.Language, fluencyWord(l.Fluency, lang)))
	}
	return strings.Join(parts, ", ")
}

// levelScore scores a level option for a CV level: the same level 1, else the highest level the
// option claims at or below the CV's (never more than the CV says), 0.7.
func levelScore(options []Option, rank int) func(Option) float64 {
	best := 0
	for _, o := range options {
		if r, ok := LanguageLevelOf(o.Label); ok && r <= rank && r > best {
			best = r
		}
	}
	return func(o Option) float64 {
		r, ok := LanguageLevelOf(o.Label)
		switch {
		case !ok:
			return 0
		case r == rank:
			return 1
		case r == best:
			return 0.7
		}
		return 0
	}
}

var monthNames = map[int][]string{
	1: {"january", "januar"}, 2: {"february", "februar"}, 3: {"march", "marcius", "marz"}, 4: {"april", "aprilis"},
	5: {"may", "majus", "mai"}, 6: {"june", "junius", "juni"}, 7: {"july", "julius", "juli"}, 8: {"august", "augusztus"},
	9: {"september", "szeptember"}, 10: {"october", "oktober"}, 11: {"november"}, 12: {"december", "dezember"},
}

// datePartScore scores an option of a year or month select for a CV date: the year ("2021"),
// or the month by number ("03", "3") or name ("March", "márc.", "Mär").
func datePartScore(o Option, date string) float64 {
	if len(date) < 7 {
		return 0
	}
	year, month := date[:4], date[5:7]
	m, _ := strconv.Atoi(month)
	for _, s := range []string{o.Value, o.Label} {
		t := strings.TrimSpace(s)
		switch {
		case t == "":
		case t == year:
			return 1
		case t == month || t == strconv.Itoa(m):
			return 1
		case t == date[:7]:
			return 1
		}
		name := Normalise(t)
		for _, full := range monthNames[m] {
			if name == full || (len(name) >= 3 && len(name) <= 4 && strings.HasPrefix(full, name)) {
				return 1
			}
		}
	}
	return 0
}

// resolve finds the value of a field of a kind; false when the profile and the CV have none (the
// value may still carry the reason and whether the owner should look).
func (fx *Facts) resolve(k Kind, lang string, f Field, form formContext) (value, bool) {
	doc, docSrc := fx.cv()
	switch k {
	case KindGivenName, KindPreferredName:
		given, _, src := fx.names()
		v, ok := textValue(given, src)
		if k == KindPreferredName {
			v.review, v.confidence = true, 0.6
		}
		return v, ok
	case KindFamilyName:
		_, family, src := fx.names()
		return textValue(family, src)
	case KindFullName:
		given, family, src := fx.names()
		name := strings.TrimSpace(given + " " + family)
		if lang == "hu" {
			name = strings.TrimSpace(family + " " + given)
		}
		if src == SourceCV && fx.MainCV != nil {
			name = fx.MainCV.Basics.Name
		}
		return textValue(name, src)
	case KindEmail:
		return textValue(fx.email())
	case KindPhone, KindPhoneNational:
		p, src := fx.phone()
		if p.Full == "" {
			return value{}, false
		}
		text := p.Full
		if (k == KindPhoneNational || form.hasPhoneCode) && p.CallingCode != "" {
			text = p.National
		}
		return textValue(text, src)
	case KindPhoneCountryCode:
		p, src := fx.phone()
		if p.CallingCode == "" {
			return value{}, false
		}
		addr, _ := fx.address()
		v, _ := textValue("+"+p.CallingCode, src)
		v.score = func(o Option) float64 { return callingCodeScore(o, p.CallingCode, addr.CountryCode) }
		return v, true
	case KindStreet:
		a, src := fx.address()
		return textValue(a.Street, src)
	case KindPostalCode:
		a, src := fx.address()
		return textValue(a.PostalCode, src)
	case KindCity:
		a, src := fx.address()
		return textValue(a.City, src)
	case KindPostalCity:
		a, src := fx.address()
		return textValue(strings.TrimSpace(a.PostalCode+" "+a.City), src)
	case KindRegion:
		a, src := fx.address()
		return textValue(a.Region, src)
	case KindCountry:
		a, src := fx.address()
		if a.CountryCode == "" {
			return value{}, false
		}
		code := a.CountryCode
		v, _ := textValue(CountryName(code, lang), src)
		v.score = func(o Option) float64 { return countryScore(o, code) }
		return v, true
	case KindAddress:
		a, src := fx.address()
		if form.hasCity {
			return textValue(a.Street, src)
		}
		var parts []string
		for _, p := range []string{a.Street, strings.TrimSpace(a.PostalCode + " " + a.City), a.Region} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		if a.CountryCode != "" {
			parts = append(parts, CountryName(a.CountryCode, lang))
		}
		return textValue(strings.Join(parts, ", "), src)
	case KindLocation:
		a, src := fx.address()
		var parts []string
		if a.City != "" {
			parts = append(parts, a.City)
		}
		if a.CountryCode != "" {
			parts = append(parts, CountryName(a.CountryCode, lang))
		}
		return textValue(strings.Join(parts, ", "), src)
	case KindLinkedIn:
		return textValue(fx.link(fx.Profile.Links.LinkedIn, "linkedin"))
	case KindGitHub:
		return textValue(fx.link(fx.Profile.Links.GitHub, "github"))
	case KindWebsite:
		if fx.Profile.Links.Portfolio != "" {
			return textValue(fx.Profile.Links.Portfolio, SourceProfile)
		}
		if fx.MainCV != nil {
			return textValue(fx.MainCV.Basics.Website, SourceCV)
		}
		return value{}, false
	case KindOtherLink:
		return textValue(fx.otherLink(f))
	case KindCurrentCompany, KindCurrentTitle, KindWorkStart, KindWorkEnd, KindWorkDescription, KindWorkLocation,
		KindCurrentlyWorkHere:
		return fx.work(k, f, doc, docSrc)
	case KindAppliedPosition:
		if fx.Listing == nil {
			return value{}, false
		}
		return textValue(fx.Listing.Title, SourceListing)
	case KindYearsExperience:
		if !generalExperienceQuestion(f) {
			return value{reason: ReasonNoData, review: true}, false
		}
		d, src := fx.datesCV()
		if d == nil {
			return value{}, false
		}
		years, ok := YearsOfExperience(d.Work, fx.Today)
		if !ok {
			return value{}, false
		}
		n := float64(years)
		return value{text: strconv.Itoa(years), number: &n, score: func(o Option) float64 { return rangeScore(o, n) },
			source: src, confidence: 0.85, reason: ReasonDerivedValue}, true
	case KindSchool, KindDegree, KindFieldOfStudy, KindGraduation, KindEducationStart:
		return fx.education(k, f, doc, docSrc)
	case KindEducationLevel:
		if doc == nil {
			return value{}, false
		}
		best, bestRank := "", 0
		for _, e := range doc.Education {
			if r, ok := EducationLevelOf(e.StudyType); ok && r > bestRank {
				best, bestRank = e.StudyType, r
			}
		}
		if bestRank == 0 {
			return value{}, false
		}
		v, _ := textValue(best, docSrc)
		v.confidence = 0.8
		v.score = func(o Option) float64 {
			if r, ok := EducationLevelOf(o.Label); ok && r == bestRank {
				return 1
			}
			return 0
		}
		return v, true
	case KindSummary:
		if doc == nil {
			return value{}, false
		}
		return textValue(doc.Basics.Summary, docSrc)
	case KindHeadline:
		if doc == nil {
			return value{}, false
		}
		return textValue(doc.Basics.Headline, docSrc)
	case KindWorkAuthorised:
		covered, certain, known := fx.authorised(fx.authorisationTarget(f))
		if !known {
			return value{review: true}, false
		}
		v := boolValue(covered, SourceProfile, 0.9)
		if !certain || !covered {
			v.review, v.confidence = true, 0.65
		}
		return v, true
	case KindSponsorship:
		if !fx.ProfileSaved {
			return value{review: true}, false
		}
		needs := fx.Profile.WorkAuthorisation.NeedsSponsorship
		v := boolValue(needs, SourceProfile, 0.85)
		target := fx.authorisationTarget(f)
		if covered, certain, known := fx.authorised(target); known && covered && certain {
			v = boolValue(false, SourceProfile, 0.9)
		} else if target == "" || needs {
			v.review = true
		}
		return v, true
	case KindVisaStatus:
		return textValue(fx.Profile.WorkAuthorisation.VisaStatus, SourceProfile)
	case KindSalaryExpectation:
		return fx.salary(f)
	case KindSalaryCurrency:
		s := fx.Profile.Salary
		if s == nil {
			return value{}, false
		}
		code := s.Amount.Currency
		v, _ := textValue(code, SourceProfile)
		v.score = func(o Option) float64 { return currencyScore(o, code) }
		return v, true
	case KindNoticePeriod:
		return fx.notice(f)
	case KindEarliestStart:
		return fx.earliestStart()
	case KindRelocation:
		if !fx.ProfileSaved {
			return value{review: true}, false
		}
		return boolValue(fx.Profile.Relocation.Willing, SourceProfile, 0.85), true
	case KindRemote:
		return fx.remote(f)
	case KindDrivingLicence:
		if !fx.ProfileSaved {
			return value{review: true}, false
		}
		d := fx.Profile.DrivingLicence
		v := boolValue(d.Has, SourceProfile, 0.9)
		v.text = YesNoWord(d.Has, lang)
		if d.Has && len(d.Categories) > 0 {
			v.text += " (" + strings.Join(d.Categories, ", ") + ")"
		}
		return v, true
	case KindDrivingCategories:
		if !fx.ProfileSaved || !fx.Profile.DrivingLicence.Has {
			return value{}, false
		}
		cats := fx.Profile.DrivingLicence.Categories
		v, ok := textValue(strings.Join(cats, ", "), SourceProfile)
		v.multi = cats
		v.multiScore = func(o Option) float64 {
			for _, c := range cats {
				if strings.EqualFold(strings.TrimSpace(o.Label), c) || strings.EqualFold(strings.TrimSpace(o.Value), c) {
					return 1
				}
			}
			return 0
		}
		return v, ok
	case KindLanguages:
		if doc == nil || len(doc.Languages) == 0 {
			return value{}, false
		}
		codes := map[string]bool{}
		for _, l := range doc.Languages {
			if c, ok := LanguageCode(l.Language); ok {
				codes[c] = true
			}
		}
		v, ok := textValue(languagesList(doc.Languages, lang), docSrc)
		v.multiScore = func(o Option) float64 {
			if c, ok := LanguageCode(o.Label); ok && codes[c] {
				return 1
			}
			return 0
		}
		return v, ok
	}
	return value{}, false
}

// languageLevel is the CV's level of one spoken language.
func (fx *Facts) languageLevel(code string, f Field) (value, bool) {
	doc, src := fx.cv()
	if doc == nil {
		return value{}, false
	}
	for _, l := range doc.Languages {
		if c, ok := LanguageCode(l.Language); ok && c == code {
			rank := fluencyRank(l.Fluency)
			v, _ := textValue(fluencyWord(l.Fluency, fx.Language), src)
			v.score = levelScore(f.Options, rank)
			return v, true
		}
	}
	return value{reason: ReasonNoData}, false
}

var currentWords = Ps("current*", "present*", "jelenlegi*", "aktuell*", "derzeitig*", "jetzig*")

func (fx *Facts) work(k Kind, f Field, doc *cvdoc.Document, src Source) (value, bool) {
	if doc == nil {
		return value{}, false
	}
	jobs := WorkByRecency(doc.Work)
	n := 0
	if sectionOf(f) == sectionWork {
		n = groupIndex(f)
	}
	if n >= len(jobs) {
		return value{}, false
	}
	job := jobs[n]
	var v value
	var ok bool
	switch k {
	case KindCurrentCompany:
		v, ok = textValue(job.Company, src)
	case KindCurrentTitle:
		v, ok = textValue(job.Position, src)
	case KindWorkStart:
		v, ok = value{date: job.StartDate, source: src, confidence: 0.9}, job.StartDate != ""
	case KindWorkEnd:
		v, ok = value{date: job.EndDate, source: src, confidence: 0.9}, job.EndDate != ""
	case KindWorkLocation:
		v, ok = textValue(job.Location, src)
	case KindWorkDescription:
		parts := []string{}
		if job.Summary != "" {
			parts = append(parts, job.Summary)
		}
		for _, h := range job.Highlights {
			parts = append(parts, "- "+h)
		}
		v, ok = textValue(strings.Join(parts, "\n"), src)
		v.review = true
	case KindCurrentlyWorkHere:
		v, ok = boolValue(job.EndDate == "", src, 0.9), true
	}
	if ok && n == 0 && job.EndDate != "" && (k == KindCurrentCompany || k == KindCurrentTitle) &&
		anyMatch(currentWords, Tokens(f.Question())) {
		// The latest job has ended: it is the most recent, not a current one.
		v.review, v.confidence = true, 0.6
	}
	return v, ok
}

func (fx *Facts) education(k Kind, f Field, doc *cvdoc.Document, src Source) (value, bool) {
	if doc == nil {
		return value{}, false
	}
	items := EducationByRecency(doc.Education)
	n := 0
	if sectionOf(f) == sectionEducation {
		n = groupIndex(f)
	}
	if n >= len(items) {
		return value{}, false
	}
	e := items[n]
	switch k {
	case KindSchool:
		return textValue(e.Institution, src)
	case KindDegree:
		v, ok := textValue(e.StudyType, src)
		if r, known := EducationLevelOf(e.StudyType); known {
			v.score = func(o Option) float64 {
				if t := textScore(o, []string{e.StudyType}); t > 0 {
					return t
				}
				if or, ok := EducationLevelOf(o.Label); ok && or == r {
					return 0.85
				}
				return 0
			}
		}
		return v, ok
	case KindFieldOfStudy:
		return textValue(e.Area, src)
	case KindGraduation:
		return value{date: e.EndDate, source: src, confidence: 0.9}, e.EndDate != ""
	case KindEducationStart:
		return value{date: e.StartDate, source: src, confidence: 0.9}, e.StartDate != ""
	}
	return value{}, false
}

// baseLanguage is the base language of a BCP 47 tag in lower case ("en-GB": "en").
func baseLanguage(tag string) string {
	base, _, _ := strings.Cut(strings.TrimSpace(tag), "-")
	return strings.ToLower(base)
}

// BaseLanguage is baseLanguage for the planner.
func BaseLanguage(tag string) string { return baseLanguage(tag) }
