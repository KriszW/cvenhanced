package domain

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Options are matched after folding case and accents: by their label or value, as yes or no,
// as a country, a calling code, a level, a number range or a duration.

var placeholderWords = Ps("select*", "choose*", "please select", "pick one", "valassz*", "valasszon*", "kerjuk valasszon",
	"bitte wahlen*", "bitte auswahlen*", "auswahlen*", "wahlen sie*")

// IsPlaceholder reports whether an option is the "Select…" entry of a list, not a choice.
func IsPlaceholder(o Option) bool { return isPlaceholder(o) }

// isPlaceholder reports whether an option is the "Select…" entry, not a choice.
func isPlaceholder(o Option) bool {
	label := strings.TrimSpace(o.Label)
	words := Tokens(label)
	if strings.HasPrefix(label, "-") || strings.HasPrefix(label, "—") {
		return o.Value == "" || len(words) == 0 || anyMatch(placeholderWords, words)
	}
	if len(words) == 0 {
		return strings.TrimSpace(o.Value) == ""
	}
	return len(words) <= 4 && anyMatch(placeholderWords, words) && (o.Value == "" || len(words) <= 3)
}

var (
	yesWords  = []string{"yes", "y", "igen", "ja", "true", "oui", "si", "1"}
	noWords   = []string{"no", "n", "nem", "nein", "false", "non", "0"}
	negations = []string{"not", "t", "never", "nem", "nincs", "nicht", "kein", "keine", "keinen", "keiner", "no", "without"}
	selfWords = []string{"i", "ich", "en", "yes", "igen", "ja"}
)

// YesNoOf reads an option as yes or no: a yes or no word first ("Yes, I am authorised"), or a
// statement about the owner ("I will require sponsorship", "I do not require sponsorship").
func YesNoOf(o Option) (yes, ok bool) {
	for _, s := range []string{o.Label, o.Value} {
		words := Tokens(s)
		if len(words) == 0 {
			continue
		}
		if slices.Contains(yesWords, words[0]) {
			return true, true
		}
		if slices.Contains(noWords, words[0]) {
			return false, true
		}
	}
	words := Tokens(o.Label)
	if len(words) >= 2 && slices.Contains(selfWords, words[0]) {
		for _, w := range words {
			if slices.Contains(negations, w) {
				return false, true
			}
		}
		return true, true
	}
	if len(words) >= 1 && words[0] == "rendelkezem" {
		return true, true
	}
	return false, false
}

// YesNoWord is "Yes" or "No" in the form's language.
func YesNoWord(yes bool, lang string) string {
	words := map[string][2]string{"hu": {"Igen", "Nem"}, "de": {"Ja", "Nein"}}
	w, ok := words[lang]
	if !ok {
		w = [2]string{"Yes", "No"}
	}
	if yes {
		return w[0]
	}
	return w[1]
}

// textScore scores an option against the texts that name the right answer (the first one
// counts most): the same words score 1, an option whose words contain the text's (or the other
// way round) 0.8.
func textScore(o Option, texts []string) float64 {
	label, value := Normalise(o.Label), Normalise(o.Value)
	best := 0.0
	for i, t := range texts {
		want := Normalise(t)
		if want == "" {
			continue
		}
		weight := 1.0
		if i > 0 {
			weight = 0.95
		}
		score := 0.0
		switch {
		case label == want || value == want:
			score = 1
		case len(want) >= 4 && (containsWords(label, want) || containsWords(value, want)):
			score = 0.8
		case len(label) >= 4 && containsWords(want, label):
			score = 0.8
		}
		best = max(best, score*weight)
	}
	return best
}

// containsWords reports whether the words of part appear in a row in text (both normalised).
func containsWords(text, part string) bool {
	return text != "" && part != "" && strings.Contains(" "+text+" ", " "+part+" ")
}

// numRange is a range of numbers an option stands for; to is +Inf when open.
type numRange struct {
	from, to         float64
	fromOpen, toOpen bool
	// twoEnded: written with both ends ("1-3"), so its upper end may also start the next option.
	twoEnded bool
}

func (r numRange) contains(v float64) bool {
	if v < r.from || (r.fromOpen && v == r.from) {
		return false
	}
	return v < r.to || (!r.toOpen && v == r.to)
}

var (
	lessWords = Ps("less than", "under", "below", "fewer than", "up to", "kevesebb*", "alatt", "unter", "weniger*",
		"=bis", "bis zu", "legfeljebb", "maximum", "max")
	moreWords = Ps("more than", "over", "above", "at least", "or more", "and above", "and more", "plus", "tobb*",
		"felett", "folott", "legalabb", "mehr", "uber", "=ab", "und mehr", "oder mehr", "minimum", "min")
)

// parseNumbers finds the numbers of a text: "40k" is 40000, "1.5M" 1500000, "500 ezer" 500000;
// thousands separators are read as such ("40,000", "40 000", "40.000").
func parseNumbers(text string) []float64 {
	rs := []rune(text)
	var out []float64
	for i := 0; i < len(rs); {
		if !unicode.IsDigit(rs[i]) {
			i++
			continue
		}
		j := i
		var b strings.Builder
	scan:
		for j < len(rs) {
			r := rs[j]
			switch {
			case unicode.IsDigit(r):
				b.WriteRune(r)
			case (r == ',' || r == '.' || r == ' ' || r == '\u00a0' || r == '\'') && groupOf3(rs, j+1):
				// a thousands separator: skip it
			case (r == ',' || r == '.') && j+1 < len(rs) && unicode.IsDigit(rs[j+1]):
				b.WriteRune('.')
			default:
				break scan
			}
			j++
		}
		v, err := strconv.ParseFloat(b.String(), 64)
		i = j
		if err != nil {
			continue
		}
		rest := strings.ToLower(strings.TrimLeft(string(rs[j:]), " "))
		switch {
		case strings.HasPrefix(rest, "k") && !startsWord(rest[1:]):
			v *= 1000
		case strings.HasPrefix(rest, "m") && !startsWord(rest[1:]):
			v *= 1e6
		case strings.HasPrefix(rest, "ezer"):
			v *= 1000
		case strings.HasPrefix(rest, "millió"), strings.HasPrefix(rest, "mio"), strings.HasPrefix(rest, "million"):
			v *= 1e6
		}
		out = append(out, v)
	}
	return out
}

// groupOf3 reports whether exactly three digits start at rs[j].
func groupOf3(rs []rune, j int) bool {
	if j+3 > len(rs) {
		return false
	}
	for k := j; k < j+3; k++ {
		if !unicode.IsDigit(rs[k]) {
			return false
		}
	}
	return j+3 == len(rs) || !unicode.IsDigit(rs[j+3])
}

// startsWord reports whether s starts with a letter (so "5 months" is not "5 M").
func startsWord(s string) bool {
	for _, r := range s {
		return unicode.IsLetter(r)
	}
	return false
}

// parseRange reads an option as a range of numbers: "1-3", "5+", "More than 10", "Less than
// 1 year", "€40k – €50k", "7".
func parseRange(label string) (numRange, bool) {
	nums := parseNumbers(label)
	words := Tokens(label)
	switch {
	case len(nums) >= 2:
		return numRange{from: nums[0], to: nums[1], twoEnded: true}, true
	case len(nums) == 1 && (strings.Contains(label, "+") || anyMatch(moreWords, words) || strings.Contains(label, ">")):
		open := anyMatch(Ps("more than", "over", "above", "tobb mint", "mehr als", "uber"), words) || strings.Contains(label, ">")
		return numRange{from: nums[0], to: math.Inf(1), fromOpen: open}, true
	case len(nums) == 1 && (anyMatch(lessWords, words) || strings.Contains(label, "<")):
		open := !anyMatch(Ps("up to", "=bis", "bis zu", "legfeljebb", "maximum", "max"), words)
		return numRange{from: 0, to: nums[0], toOpen: open}, true
	case len(nums) == 1:
		return numRange{from: nums[0], to: nums[0]}, true
	}
	return numRange{}, false
}

// rangeScore scores an option as a range holding v: 1 when it holds it as [from, to), 0.9 when
// only its closed end does ("1-3" for 3 when "3-5" is there too).
func rangeScore(o Option, v float64) float64 {
	r, ok := parseRange(o.Label)
	if !ok {
		if r, ok = parseRange(o.Value); !ok {
			return 0
		}
	}
	if !r.contains(v) {
		return 0
	}
	if v == r.to && r.twoEnded {
		return 0.9
	}
	return 1
}

var (
	immediateWords = Ps("immediate*", "now", "asap", "right away", "none", "no notice", "azonnal*", "nincs", "sofort*",
		"keine")
	weekWords  = Ps("week*", "wk*", "het", "hete*", "hetes", "woche*")
	monthWords = Ps("month*", "mo", "honap*", "monat*")
	dayWords   = Ps("day*", "nap*", "tag*")
)

// durationDays reads an option as a duration in days: "Immediately" (0), "2 weeks", "1-2
// months", "3 hónap", "1 Monat".
func durationDays(label string) (numRange, bool) {
	words := Tokens(label)
	if anyMatch(immediateWords, words) && len(parseNumbers(label)) == 0 {
		return numRange{}, true
	}
	r, ok := parseRange(label)
	if !ok {
		return numRange{}, false
	}
	unit := 0.0
	switch {
	case anyMatch(monthWords, words):
		unit = 30
	case anyMatch(weekWords, words):
		unit = 7
	case anyMatch(dayWords, words):
		unit = 1
	default:
		return numRange{}, false
	}
	r.from *= unit
	if !math.IsInf(r.to, 1) {
		r.to *= unit
	}
	return r, true
}

// currencyWords name currencies in options ("€", "Ft", "Euro").
var currencyWords = map[string][]string{
	"EUR": {"€", "euro", "eur"}, "HUF": {"ft", "forint", "huf"}, "USD": {"$", "us dollar", "dollar", "usd"},
	"GBP": {"£", "pound", "pound sterling", "gbp"}, "CHF": {"chf", "franken", "swiss franc"}, "PLN": {"zł", "zloty", "pln"},
	"CZK": {"kč", "czk", "koruna"}, "RON": {"ron", "lei", "leu"}, "SEK": {"sek"}, "NOK": {"nok"}, "DKK": {"dkk"},
}

// currencyScore scores an option as the currency (code, symbol or name).
func currencyScore(o Option, code string) float64 {
	for _, s := range []string{o.Value, o.Label} {
		t := strings.ToLower(strings.TrimSpace(s))
		if t == "" {
			continue
		}
		if strings.EqualFold(t, code) {
			return 1
		}
		for _, w := range currencyWords[code] {
			if t == w || containsWords(Normalise(t), Normalise(w)) || strings.HasPrefix(t, w+" ") {
				return 0.9
			}
		}
		if slices.Contains(Tokens(t), strings.ToLower(code)) {
			return 0.9
		}
	}
	return 0
}
