package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// formContext is what the other fields of the form say about one field: a separate calling-code
// field takes the code off the phone number, separate city or postal-code fields make "Address"
// the street.
type formContext struct {
	hasPhoneCode bool
	hasCity      bool
}

// Mapped is the outcome of the deterministic steps for one field: the sensitive check and the
// profile and CV mapping.
type Mapped struct {
	Field Field
	Kind  Kind
	// Fill is the fill so far: a value, or a skip with its reason.
	Fill Fill
	// Final: nothing later (the answer library, the AI) may change the fill: a value was found,
	// or the field is sensitive, a consent, unsupported, a file or about another person.
	Final bool
}

// MapFields runs the sensitive classifier first and then the profile and CV mapping on every
// field of a form, in order.
func MapFields(fields []Field, fx *Facts) []Mapped {
	out := make([]Mapped, len(fields))
	kinds := make([]Kind, len(fields))
	langs := make([]string, len(fields))
	sensitive := make([]bool, len(fields))
	form := formContext{}
	for i, f := range fields {
		if c, ok := ClassifySensitive(f); ok {
			sensitive[i] = true
			fill := Skip(f.Key, ReasonSensitive, true)
			fill.Sensitive, fill.SensitiveCategory = true, c
			out[i] = Mapped{Field: f, Fill: fill, Final: true}
			continue
		}
		kinds[i], langs[i] = classifyKind(f)
		switch kinds[i] {
		case KindPhoneCountryCode:
			form.hasPhoneCode = true
		case KindCity, KindPostalCode, KindPostalCity:
			form.hasCity = true
		}
	}
	lang := fx.Language
	for i, f := range fields {
		if sensitive[i] {
			continue
		}
		out[i] = mapField(f, kinds[i], langs[i], lang, fx, form)
	}
	return out
}

func mapField(f Field, k Kind, langCode, lang string, fx *Facts, form formContext) Mapped {
	m := Mapped{Field: f, Kind: k}
	switch k {
	case KindConsent:
		m.Fill, m.Final = Skip(f.Key, ReasonConsent, true), true
		return m
	case KindUnsupported:
		m.Fill, m.Final = Skip(f.Key, ReasonUnsupportedField, false), true
		return m
	case KindCVFile, KindCoverLetterFile, KindOtherFile, KindGenericFile:
		// The planner decides with the files it has.
		m.Fill, m.Final = Skip(f.Key, ReasonFileNotRecognised, false), true
		return m
	}
	if f.Type == TypeFile {
		m.Kind = KindOtherFile
		m.Fill, m.Final = Skip(f.Key, ReasonFileNotRecognised, false), true
		return m
	}
	var (
		v  value
		ok bool
	)
	if k == KindLanguageLevel {
		v, ok = fx.languageLevel(langCode, f)
	} else if k != KindUnknown {
		v, ok = fx.resolve(k, lang, f, form)
	}
	if !ok {
		reason := v.reason
		if reason == "" {
			reason = ReasonNoData
		}
		m.Fill = Skip(f.Key, reason, v.review || f.Required)
		return m
	}
	m.Fill = render(f, v, lang)
	m.Final = m.Fill.Action != ActionSkip || m.Fill.Reason == ReasonAlreadyFilled || m.Fill.Reason == ReasonValueTooLong
	return m
}

// render writes a value into a field: a text for text fields, the best option for choices, a
// state for a checkbox.
func render(f Field, v value, lang string) Fill {
	fill := Fill{Key: f.Key, Source: v.source, Confidence: v.confidence, NeedsReview: v.review, Reason: v.reason}
	switch {
	case f.Type == TypeCheckbox:
		if v.boolean == nil {
			return Skip(f.Key, ReasonNoMatchingOption, f.Required)
		}
		if current, known := checkboxState(f.CurrentValue); known && current == *v.boolean {
			return Skip(f.Key, ReasonAlreadyFilled, false)
		}
		b := *v.boolean
		fill.Action, fill.Checked = ActionCheck, &b
		return fill
	case f.Type == TypeCheckboxGroup:
		picks := pickMany(f.Options, v)
		if len(picks) == 0 {
			return Skip(f.Key, ReasonNoMatchingOption, true)
		}
		if sameSet(picks, splitLines(f.CurrentValue)) {
			return Skip(f.Key, ReasonAlreadyFilled, false)
		}
		fill.Action, fill.OptionValues = ActionCheck, picks
		return fill
	case f.Choice():
		i, score := bestOption(f.Options, v)
		if i < 0 {
			return Skip(f.Key, ReasonNoMatchingOption, true)
		}
		o := f.Options[i]
		if f.CurrentValue != "" && f.CurrentValue == o.Value {
			return Skip(f.Key, ReasonAlreadyFilled, false)
		}
		value := o.Value
		fill.Action, fill.OptionValue, fill.Value = ActionSelect, &value, o.Label
		fill.Confidence = round2(fill.Confidence * score)
		if score < 0.9 {
			fill.NeedsReview = true
		}
		return replacing(fill, f.CurrentValue != "" && !isPlaceholderValue(f, f.CurrentValue))
	}
	text := textFor(f, v, lang)
	if text == "" {
		return Skip(f.Key, ReasonNoMatchingOption, f.Required)
	}
	if f.MaxLength > 0 && utf8.RuneCountInString(text) > f.MaxLength {
		return Skip(f.Key, ReasonValueTooLong, true)
	}
	current := strings.TrimSpace(f.CurrentValue)
	if current != "" && (Normalise(current) == Normalise(text) || current == text) {
		return Skip(f.Key, ReasonAlreadyFilled, false)
	}
	fill.Action, fill.Value = ActionSet, text
	if f.Type == TypeDate && len(v.date) == len("2006-01") {
		fill.NeedsReview, fill.Reason = true, ReasonDerivedValue
	}
	return replacing(fill, current != "")
}

// replacing marks a fill that would replace what the field holds.
func replacing(fill Fill, holdsSomething bool) Fill {
	if holdsSomething {
		fill.NeedsReview = true
		if fill.Reason == "" {
			fill.Reason = ReasonReplacesCurrentValue
		}
	}
	return fill
}

func isPlaceholderValue(f Field, current string) bool {
	for _, o := range f.Options {
		if o.Value == current {
			return isPlaceholder(o)
		}
	}
	return false
}

// minOptionScore is the least score an option needs to be chosen.
const minOptionScore = 0.6

// bestOption is the option that fits the value best (-1 when none fits well enough).
func bestOption(options []Option, v value) (int, float64) {
	best, bestScore := -1, 0.0
	texts := append([]string{v.text}, v.texts...)
	for i, o := range options {
		if isPlaceholder(o) {
			continue
		}
		s := 0.0
		if v.score != nil {
			s = v.score(o)
		}
		if s == 0 && v.boolean != nil {
			if yes, ok := YesNoOf(o); ok && yes == *v.boolean {
				s = 1
			}
		}
		if s == 0 && v.date != "" {
			s = datePartScore(o, v.date)
		}
		if s == 0 {
			s = textScore(o, texts)
		}
		if s > bestScore {
			best, bestScore = i, s
		}
	}
	if bestScore < minOptionScore {
		return -1, 0
	}
	return best, bestScore
}

// pickMany are the options of a checkbox group to tick.
func pickMany(options []Option, v value) []string {
	var picks []string
	for _, o := range options {
		if isPlaceholder(o) {
			continue
		}
		s := 0.0
		switch {
		case v.multiScore != nil:
			s = v.multiScore(o)
		case len(v.multi) > 0:
			s = textScore(o, v.multi)
		}
		if s >= minOptionScore {
			picks = append(picks, o.Value)
		}
	}
	if len(picks) == 0 && v.multiScore == nil && len(v.multi) == 0 {
		if i, _ := bestOption(options, v); i >= 0 {
			picks = append(picks, options[i].Value)
		}
	}
	return picks
}

// textFor is what to type into a text-like field.
func textFor(f Field, v value, lang string) string {
	switch f.Type {
	case TypeDate:
		switch {
		case len(v.date) == len(time.DateOnly):
			return v.date
		case len(v.date) == len("2006-01"):
			return v.date + "-01"
		}
		return ""
	case TypeMonth:
		if len(v.date) >= len("2006-01") {
			return v.date[:7]
		}
		return ""
	case TypeNumber:
		if v.number != nil {
			return formatNumber(*v.number)
		}
		if d := digitsOf(v.text); d != "" && len(d) == len(strings.TrimSpace(strings.TrimPrefix(v.text, "+"))) {
			return d
		}
		return ""
	}
	switch {
	case v.text != "":
		return v.text
	case v.date != "":
		return formatDateText(v.date, f.Placeholder, lang)
	case v.boolean != nil:
		return YesNoWord(*v.boolean, lang)
	case v.number != nil:
		return formatNumber(*v.number)
	}
	return ""
}

// formatDateText writes a CV date into a text field: in the format its placeholder shows
// ("MM/YYYY", "DD.MM.YYYY", "YYYY-MM-DD", "YYYY"), else as the form's language writes dates.
func formatDateText(date, placeholder, lang string) string {
	year, month, day := date[:4], "", ""
	if len(date) >= 7 {
		month = date[5:7]
	}
	if len(date) >= 10 {
		day = date[8:10]
	}
	p := strings.ToLower(strings.ReplaceAll(placeholder, " ", ""))
	for _, r := range [][2]string{{"jjjj", "yyyy"}, {"éééé", "yyyy"}, {"tt", "dd"}, {"nn", "dd"}, {"hh", "mm"}} {
		p = strings.ReplaceAll(p, r[0], r[1])
	}
	dayOr := func() string {
		if day == "" {
			return "01"
		}
		return day
	}
	switch {
	case strings.Contains(p, "mm/dd/yyyy"):
		return month + "/" + dayOr() + "/" + year
	case strings.Contains(p, "dd/mm/yyyy"):
		return dayOr() + "/" + month + "/" + year
	case strings.Contains(p, "dd.mm.yyyy"):
		return dayOr() + "." + month + "." + year
	case strings.Contains(p, "yyyy-mm-dd"):
		return year + "-" + month + "-" + dayOr()
	case strings.Contains(p, "yyyy.mm.dd"):
		return year + "." + month + "." + dayOr() + "."
	case strings.Contains(p, "mm/yyyy"):
		return month + "/" + year
	case strings.Contains(p, "mm.yyyy"):
		return month + "." + year
	case strings.Contains(p, "yyyy-mm"):
		return year + "-" + month
	case p == "yyyy":
		return year
	}
	return cvdoc.DatesFor(lang).Format(date)
}

func checkboxState(current string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(current)) {
	case "true", "on", "checked", "1", "yes":
		return true, true
	case "false", "off", "0", "no":
		return false, true
	}
	return false, false
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]bool{}
	for _, x := range a {
		seen[x] = true
	}
	for _, y := range b {
		if !seen[y] {
			return false
		}
	}
	return true
}

func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

// FillFromText writes a text answer (from the answer library) into a field: typed into a text
// field, matched to an option, or read as yes or no for a checkbox. False when it does not fit.
func FillFromText(f Field, text string, src Source, confidence float64, review bool, lang string) (Fill, bool) {
	v := value{text: text, source: src, confidence: confidence, review: review}
	if f.Type == TypeCheckbox || f.Choice() {
		if yes, ok := YesNoOf(Option{Label: text}); ok {
			v.boolean = &yes
		}
	}
	if f.Type == TypeCheckboxGroup {
		v.multi = splitLines(strings.ReplaceAll(text, ",", "\n"))
	}
	fill := render(f, v, lang)
	if fill.Action == ActionSkip {
		return fill, false
	}
	return fill, true
}
