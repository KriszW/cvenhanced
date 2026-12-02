package extract

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	moneyCurrency = `(?:US\$|CA\$|A\$|[€$£]|zł|\b(?:USD|EUR|GBP|CHF|HUF|PLN|CZK|Ft|Euro|EURO|euro)\b)`
	moneyAmount   = `(?:\d{1,3}(?:[.,'\x{00a0}\x{202f} ]\d{3})+(?:[.,]\d{1,2})?|\d+(?:[.,]\d{1,2})?)(?:\s?(?:[kK]|M|Mio|mio)\b)?`
	moneySide     = `(?:` + moneyCurrency + `\s?)?` + moneyAmount + `(?:\s?` + moneyCurrency + `)?`
)

var (
	moneyPattern    = regexp.MustCompile(moneySide + `(?:\s*(?:-|–|—|to|bis|and|und|és)\s*` + moneySide + `)?`)
	currencyPattern = regexp.MustCompile(moneyCurrency)
)

// Words near an amount that make it pay (folded; matched inside words, so "Jahresgehalt" counts).
var salaryStems = []string{
	"salar", "compensation", "base pay", "pay range", "pay band", "per annum", "day rate", "daily rate",
	"hourly rate", "gehalt", "vergutung", "verguetung", "verdienst", "entgelt", "tagessatz", "stundensatz",
	"fizetes", "berezes", "brutto", "wynagrodzenie", "stawka",
}

// Short words that make an amount pay, as whole words only.
var salaryWords = []string{"ote", "ber"}

// Words near an amount that make it something else than pay: perks, budgets, company money.
var notSalaryStems = []string{
	"budget", "stipend", "allowance", "reimburs", "cafeteria", "juttatas", "valuation", "revenue", "funding",
	"raised", "billion", "milliard", "series", "investment", "voucher", "discount", "subsid", "zuschuss",
	"pauschale", "relocation", "referral", "signing", "sign on", "praemie", "pramie", "per employee",
}

// SalaryInText finds a salary a description states ("Base salary: $110k–$130k USD", "Gehalt: 1.500
// Euro pro Monat", "HUF 15.5M – HUF 21M compensation range", a line holding only "$110,000 -
// $135,000"): the first amount or range with a currency that a pay word stands near (or that is a
// line of its own), and no perk or company figure (budgets, stipends, valuations). The period
// comes from the words around it, otherwise from the amounts' size.
func SalaryInText(text string) (Salary, bool) {
	for _, m := range moneyPattern.FindAllStringIndex(text, -1) {
		expr := text[m[0]:m[1]]
		if !currencyPattern.MatchString(expr) || !strings.ContainsAny(expr, "0123456789") {
			continue
		}
		before := tail(text[:m[0]], 80)
		after := head(text[m[1]:], 40)
		near := fold(tail(before, 50), " ", head(after, 30))
		if containsAny(string(near), notSalaryStems) {
			continue
		}
		ctx := fold(before, " ", after)
		if !containsAny(string(ctx), salaryStems) && !ctx.has(salaryWords...) && !bareLine(text, m[0], m[1]) {
			continue
		}
		s, ok := ParseSalary(expr)
		if !ok {
			continue
		}
		if p := periodIn(expr + " " + head(after, 30)); p != "" {
			s.Period = p
		} else if p := periodIn(tail(before, 30)); p != "" {
			s.Period = p
		}
		return s, true
	}
	return Salary{}, false
}

// bareLine reports whether the amount is (nearly) all of its line: few letters around it.
func bareLine(text string, from, to int) bool {
	start := strings.LastIndexByte(text[:from], '\n') + 1
	end := len(text)
	if i := strings.IndexByte(text[to:], '\n'); i >= 0 {
		end = to + i
	}
	if end-start > 80 {
		return false
	}
	letters := 0
	for _, r := range text[start:from] + text[to:end] {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters <= 12
}

func containsAny(s string, stems []string) bool {
	for _, st := range stems {
		if strings.Contains(s, st) {
			return true
		}
	}
	return false
}

// tail is the last n bytes of s, moved forward to a character boundary.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// head is the first n bytes of s, moved back to a character boundary.
func head(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
