package extract

import (
	"regexp"
	"strings"
)

// Salary is a pay range in the currency's minor unit (cents, fillér; general rules §5: never a
// float), with the ISO 4217 currency and the period it is paid for.
type Salary struct {
	Min      *int64 `json:"min,omitempty"`
	Max      *int64 `json:"max,omitempty"`
	Currency string `json:"currency"`
	Period   string `json:"period"`
}

// Pay periods.
const (
	PerHour  = "hour"
	PerDay   = "day"
	PerMonth = "month"
	PerYear  = "year"
)

// zeroDecimal are the currencies without a minor unit (ISO 4217 exponent 0) among those parsed.
var zeroDecimal = map[string]bool{"JPY": true, "KRW": true, "ISK": true, "CLP": true, "VND": true}

// MinorUnits converts a whole amount in the currency's main unit (60000 USD) to its minor unit
// (6000000 cents).
func MinorUnits(amount int64, currency string) int64 {
	if zeroDecimal[currency] {
		return amount
	}
	return amount * 100
}

// SalaryFromAmounts builds a salary from whole amounts in the main unit; a zero or negative
// amount counts as not given. ok is false when neither is given or the currency is empty.
func SalaryFromAmounts(minAmount, maxAmount int64, currency, period string) (Salary, bool) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" || (minAmount <= 0 && maxAmount <= 0) {
		return Salary{}, false
	}
	s := Salary{Currency: currency, Period: period}
	if minAmount > 0 {
		v := MinorUnits(minAmount, currency)
		s.Min = &v
	}
	if maxAmount > 0 {
		v := MinorUnits(maxAmount, currency)
		s.Max = &v
	}
	if s.Min != nil && s.Max != nil && *s.Min > *s.Max {
		s.Min, s.Max = s.Max, s.Min
	}
	if s.Period == "" {
		s.Period = guessPeriod(s, currency)
	}
	return s, true
}

var currencySigns = []struct {
	pattern  *regexp.Regexp
	currency string
}{
	{regexp.MustCompile(`(?i)\b(?:CA\$|C\$|CAD)`), "CAD"},
	{regexp.MustCompile(`(?i)\b(?:A\$|AU\$|AUD)`), "AUD"},
	{regexp.MustCompile(`€|(?i)\beur\b|\beuro?s?\b`), "EUR"},
	{regexp.MustCompile(`£|(?i)\bgbp\b`), "GBP"},
	{regexp.MustCompile(`(?i)\bhuf\b|\bft\b|\bforint`), "HUF"},
	{regexp.MustCompile(`(?i)zł|\bpln\b|\bzl\b`), "PLN"},
	{regexp.MustCompile(`(?i)kč|\bczk\b`), "CZK"},
	{regexp.MustCompile(`(?i)\bchf\b`), "CHF"},
	{regexp.MustCompile(`(?i)\bron\b|\blei\b`), "RON"},
	{regexp.MustCompile(`(?i)\bsek\b`), "SEK"},
	{regexp.MustCompile(`(?i)\bnok\b`), "NOK"},
	{regexp.MustCompile(`(?i)\bdkk\b`), "DKK"},
	{regexp.MustCompile(`₹|(?i)\binr\b`), "INR"},
	{regexp.MustCompile(`(?i)US\$|\$|\busd\b`), "USD"},
}

var periodWords = []struct {
	period string
	words  []string
}{
	{PerHour, []string{"h", "hr", "hour", "hourly", "per hour", "an hour", "ora", "orankent", "oradij", "stunde", "stundenlohn", "std"}},
	{PerDay, []string{"day", "daily", "per day", "a day", "nap", "napi", "tag", "tagessatz", "md", "manday"}},
	{PerMonth, []string{"month", "monthly", "per month", "a month", "mo", "mth", "ho", "havi", "honap", "honapra", "monat", "monatlich", "mtl", "mies", "miesiecznie", "mesiac"}},
	{PerYear, []string{"year", "yearly", "annual", "annually", "per year", "a year", "yr", "pa", "p a", "ev", "evi", "eves", "jahr", "jahrlich", "jahresgehalt", "rok", "rocznie"}},
}

var (
	numberPattern = regexp.MustCompile(`\d(?:[\d\x{00a0}\x{202f}' .,]*\d)?\s*(?:k\b|K\b|e\b|ezer\b|m\b|M\b|mio\b|Mio\b|millió\b|million\b)?`)
	upTo          = regexp.MustCompile(`(?i)\b(?:up to|bis zu|max\.?|maximum|legfeljebb|akár)[\s\p{Sc}]*$`)
	from          = regexp.MustCompile(`(?i)\b(?:from|ab|min\.?|minimum|starting at|tól|től)[\s\p{Sc}]*$`)
)

// ParseSalary reads a salary text ("€60k–80k", "60.000 - 80.000 EUR brutto/Jahr", "800 000 –
// 1 200 000 Ft/hó", "25 000–30 000 PLN net (B2B)", "$120,000 - $150,000"): the first two amounts
// are the range (one amount is both ends, or one end after "up to" / "from"), "k" and "M" (also
// "ezer", "Mio") multiply, "." "," and spaces are read as thousands or decimal separators by
// their position. The period comes from the text's words, otherwise from the amounts' size. ok is
// false without an amount or a currency.
func ParseSalary(text string) (Salary, bool) {
	currency := ""
	for _, c := range currencySigns {
		if c.pattern.MatchString(text) {
			currency = c.currency
			break
		}
	}
	if currency == "" {
		return Salary{}, false
	}
	type amount struct {
		hundredths int64
		mult       int64
		at         int
	}
	var amounts []amount
	for _, m := range numberPattern.FindAllStringIndex(text, -1) {
		if m[0] > 0 && isLetterByte(text[m[0]-1]) {
			continue // "B2B", "H1B"
		}
		raw := strings.TrimSpace(text[m[0]:m[1]])
		mult := int64(1)
		switch {
		case strings.HasSuffix(raw, "ezer"):
			mult, raw = 1000, strings.TrimSuffix(raw, "ezer")
		case strings.HasSuffix(raw, "millió"):
			mult, raw = 1_000_000, strings.TrimSuffix(raw, "millió")
		case strings.HasSuffix(raw, "million"):
			mult, raw = 1_000_000, strings.TrimSuffix(raw, "million")
		case strings.HasSuffix(raw, "Mio"), strings.HasSuffix(raw, "mio"):
			mult, raw = 1_000_000, raw[:len(raw)-3]
		case strings.HasSuffix(raw, "k"), strings.HasSuffix(raw, "K"), strings.HasSuffix(raw, "e"):
			mult, raw = 1000, raw[:len(raw)-1]
		case strings.HasSuffix(raw, "M"), strings.HasSuffix(raw, "m"):
			mult, raw = 1_000_000, raw[:len(raw)-1]
		}
		v, ok := parseAmount(strings.TrimSpace(raw))
		if !ok {
			continue
		}
		amounts = append(amounts, amount{v, mult, m[0]})
		if len(amounts) == 2 {
			break
		}
	}
	if len(amounts) == 0 {
		return Salary{}, false
	}
	// "60-80k": the multiplier of the second amount applies to a small first one.
	if len(amounts) == 2 && amounts[0].mult == 1 && amounts[1].mult > 1 && amounts[0].hundredths < 1000*100 {
		amounts[0].mult = amounts[1].mult
	}
	value := func(a amount) int64 {
		v := a.hundredths * a.mult
		if zeroDecimal[currency] {
			return v / 100
		}
		return v
	}
	s := Salary{Currency: currency}
	if len(amounts) == 1 {
		v := value(amounts[0])
		before := text[:amounts[0].at]
		switch {
		case upTo.MatchString(before):
			s.Max = &v
		case from.MatchString(before):
			s.Min = &v
		default:
			low, high := v, v
			s.Min, s.Max = &low, &high
		}
	} else {
		low, high := value(amounts[0]), value(amounts[1])
		if low > high {
			low, high = high, low
		}
		s.Min, s.Max = &low, &high
	}
	s.Period = periodIn(text)
	if s.Period == "" {
		s.Period = guessPeriod(s, currency)
	}
	return s, true
}

// parseAmount reads "60.000", "60,000", "800 000", "1.234,50", "25.5" as hundredths of the unit.
func parseAmount(s string) (int64, bool) {
	s = strings.NewReplacer("\u00a0", " ", "\u202f", " ", "'", " ").Replace(s)
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return 0, false
	}
	decimal := ""
	if i := strings.LastIndexAny(s, ".,"); i >= 0 && len(s)-i-1 <= 2 {
		// One or two digits after the last separator are decimals; three are a thousands group.
		decimal, s = s[i+1:], s[:i]
	}
	whole := strings.NewReplacer(".", "", ",", "").Replace(s)
	if whole == "" || len(whole) > 12 {
		return 0, false
	}
	var v int64
	for _, r := range whole {
		if r < '0' || r > '9' {
			return 0, false
		}
		v = v*10 + int64(r-'0')
	}
	v *= 100
	switch len(decimal) {
	case 1:
		v += int64(decimal[0]-'0') * 10
	case 2:
		v += int64(decimal[0]-'0')*10 + int64(decimal[1]-'0')
	}
	return v, true
}

func isLetterByte(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

func periodIn(text string) string {
	f := fold(strings.NewReplacer("/", " / ").Replace(text))
	for _, p := range periodWords {
		if f.has(p.words...) {
			return p.period
		}
	}
	return ""
}

// guessPeriod decides the period from the size of the amounts in the main unit: Hungarian
// salaries are monthly up to a few million forints; elsewhere small amounts are hourly, then
// daily, then monthly, and large ones yearly.
func guessPeriod(s Salary, currency string) string {
	var v int64
	switch {
	case s.Min != nil:
		v = *s.Min
	case s.Max != nil:
		v = *s.Max
	}
	if !zeroDecimal[currency] {
		v /= 100
	}
	switch currency {
	case "HUF":
		if v >= 5_000_000 {
			return PerYear
		}
		if v < 20_000 {
			return PerHour
		}
		return PerMonth
	case "PLN", "CZK", "SEK", "NOK", "DKK", "RON", "INR":
		if v < 500 {
			return PerHour
		}
		if v < 60_000 && currency != "INR" {
			return PerMonth
		}
		return PerYear
	}
	switch {
	case v < 300:
		return PerHour
	case v < 2_000:
		return PerDay
	case v < 20_000:
		return PerMonth
	}
	return PerYear
}
