package cvdoc

import (
	"strings"
	"time"

	"github.com/go-playground/locales"
	"github.com/go-playground/locales/de"
	"github.com/go-playground/locales/en"
	"github.com/go-playground/locales/es"
	"github.com/go-playground/locales/fr"
	"github.com/go-playground/locales/hu"
	"github.com/go-playground/locales/it"
	"github.com/go-playground/locales/nl"
	"github.com/go-playground/locales/pl"
	"github.com/go-playground/locales/pt"
	"golang.org/x/text/language"
)

// Dates on a CV are months ("Mar 2021", "2021. márc.", "März 2021") or days, written the way the
// CV's language writes them. The month names and day formats are CLDR's (go-playground/locales);
// the month-and-year pattern is CLDR's yMMM skeleton of each language. A language not listed is
// written as ISO dates (2021-03), which every reader understands.
type dateLocale struct {
	tr locales.Translator
	// monthYear is CLDR's yMMM pattern: {MMM} the abbreviated month, {y} the year.
	monthYear string
}

var dateLocales = map[string]dateLocale{
	"en": {en.New(), "{MMM} {y}"},
	"hu": {hu.New(), "{y}. {MMM}"},
	"de": {de.New(), "{MMM} {y}"},
	"fr": {fr.New(), "{MMM} {y}"},
	"es": {es.New(), "{MMM} {y}"},
	"it": {it.New(), "{MMM} {y}"},
	"nl": {nl.New(), "{MMM} {y}"},
	"pt": {pt.New(), "{MMM} de {y}"},
	"pl": {pl.New(), "{MMM} {y}"},
}

// DateFormatter writes CV dates in one language.
type DateFormatter struct {
	locale *dateLocale
}

// DatesFor returns the date formatter for a BCP 47 tag (its base language).
func DatesFor(tag string) DateFormatter {
	t, err := language.Parse(tag)
	if err != nil {
		return DateFormatter{}
	}
	base, _ := t.Base()
	if l, ok := dateLocales[base.String()]; ok {
		return DateFormatter{locale: &l}
	}
	return DateFormatter{}
}

// Format writes a valid CV date (YYYY-MM or YYYY-MM-DD); anything else comes back unchanged.
func (f DateFormatter) Format(date string) string {
	if !ValidDate(date) {
		return date
	}
	if f.locale == nil {
		return date
	}
	if len(date) == len("2006-01") {
		t, _ := time.Parse("2006-01", date)
		month := f.locale.tr.MonthAbbreviated(t.Month())
		return strings.NewReplacer("{MMM}", month, "{y}", t.Format("2006")).Replace(f.locale.monthYear)
	}
	t, _ := time.Parse(time.DateOnly, date)
	return f.locale.tr.FmtDateMedium(t)
}

// Range writes a period: "start – end", "start – present" without an end, the end alone
// without a start, and nothing without either.
func (f DateFormatter) Range(start, end, present string) string {
	switch {
	case start == "" && end == "":
		return ""
	case start == "":
		return f.Format(end)
	case end == "":
		return f.Format(start) + " – " + present
	case start == end:
		return f.Format(start)
	}
	return f.Format(start) + " – " + f.Format(end)
}
