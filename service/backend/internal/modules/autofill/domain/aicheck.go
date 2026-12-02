package domain

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// DraftCheck verifies an AI draft sentence by sentence: a draft may only use facts of the CV, the
// profile and the listing (D-09 in spirit, D-16), checked as the tailoring slice checks cover
// letters. A sentence goes when it has a number none of them has (digits, "40k", number words in
// English, Hungarian and German; the years of experience the CV's dates give count), an e-mail
// address, a web address or a phone number none of them has, or names a tool or technology the
// listing asks for that the CV does not mention (a gap). What is left is the answer; nothing left
// is a rejected draft.
type DraftCheck struct {
	numbers map[string]bool
	// corpus is every source text, folded, for addresses; digits their digits.
	corpus string
	digits string
	gaps   []string
}

// NewDraftCheck builds the check from what the draft was written from.
func NewDraftCheck(cv *cvdoc.Document, listing *contracts.JobListing, profile contracts.ApplicationProfile, today time.Time) *DraftCheck {
	var texts []string
	if cv != nil {
		texts = append(texts, documentTexts(*cv)...)
	}
	cvWords := map[string]bool{}
	for _, t := range texts {
		for _, w := range Tokens(t) {
			cvWords[w] = true
		}
	}
	if listing != nil {
		texts = append(texts, listing.Title, listing.Company, listing.Location, listing.SalaryText, listing.DescriptionText)
		texts = append(texts, listing.Requirements...)
		texts = append(texts, listing.NiceToHave...)
		texts = append(texts, listing.Responsibilities...)
		texts = append(texts, listing.Benefits...)
		for _, f := range listing.ExtraInfo {
			texts = append(texts, f.Value)
		}
	}
	if data, err := json.Marshal(profile); err == nil {
		texts = append(texts, jsonStrings(data)...)
	}
	c := &DraftCheck{numbers: map[string]bool{}}
	var corpus, digits strings.Builder
	for _, t := range texts {
		for _, n := range numbersOf(t) {
			c.numbers[n] = true
		}
		corpus.WriteString(Fold(t))
		corpus.WriteString("\n")
		digits.WriteString(digitsOf(t))
		digits.WriteString("|")
	}
	if cv != nil {
		if years, ok := YearsOfExperience(cv.Work, today); ok {
			c.numbers[formatNumber(float64(years))] = true
		}
	}
	if s := profile.Salary; s != nil {
		c.numbers[formatNumber(MajorAmount(s.Amount.AmountMinor, s.Amount.Currency))] = true
	}
	c.corpus, c.digits = corpus.String(), digits.String()
	if listing != nil {
		c.gaps = gapTerms(append(slices.Clone(listing.Requirements), listing.NiceToHave...), cvWords)
	}
	return c
}

// documentTexts are a CV's texts, without ids and layout.
func documentTexts(d cvdoc.Document) []string {
	d.Layout = cvdoc.Layout{}
	d.Labels = nil
	d.Basics.PhotoID = nil
	data, err := json.Marshal(d)
	if err != nil {
		return nil
	}
	return jsonStrings(data)
}

// jsonStrings are the string values of a JSON document, ids left out.
func jsonStrings(data []byte) []string {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil
	}
	var out []string
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch x := v.(type) {
		case string:
			if key != "id" {
				out = append(out, x)
			}
		case []any:
			for _, e := range x {
				walk(key, e)
			}
		case map[string]any:
			for k, e := range x {
				walk(k, e)
			}
		case float64:
			out = append(out, formatNumber(x))
		}
	}
	walk("", v)
	return out
}

var draftNumberWords = map[string]string{
	"two": "2", "three": "3", "four": "4", "five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9", "ten": "10",
	"eleven": "11", "twelve": "12", "fifteen": "15", "twenty": "20", "thirty": "30", "forty": "40", "fifty": "50",
	"hundred": "100", "thousand": "1000", "million": "1000000", "dozen": "12", "twice": "2",
	"ket": "2", "ketto": "2", "harom": "3", "negy": "4", "ot": "5", "hat": "6", "nyolc": "8", "kilenc": "9", "tiz": "10",
	"husz": "20", "szaz": "100", "ezer": "1000", "millio": "1000000",
	"zwei": "2", "drei": "3", "vier": "4", "funf": "5", "sechs": "6", "sieben": "7", "neun": "9", "zehn": "10",
	"zwolf": "12", "zwanzig": "20", "hundert": "100", "tausend": "1000",
}

// numbersOf are a text's numbers, written canonically ("40,000" and "40k" are 40000).
func numbersOf(text string) []string {
	var out []string
	for _, n := range parseNumbers(text) {
		out = append(out, formatNumber(n))
	}
	for _, w := range Tokens(text) {
		if v, ok := draftNumberWords[w]; ok {
			out = append(out, v)
		}
	}
	return out
}

var (
	emailPattern = regexp.MustCompile(`[^\s@<>()]+@[^\s@<>()]+\.[A-Za-z]{2,}`)
	urlPattern   = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>()]+`)
	phonePattern = regexp.MustCompile(`\+?\d[\d\s\-/().]{6,}\d`)
)

// knownTerms are technology names a listing asks for that are plain words.
var knownTerms = []string{"golang", "rust", "python", "java", "kotlin", "scala", "ruby", "php", "swift", "typescript",
	"javascript", "kubernetes", "docker", "terraform", "ansible", "aws", "azure", "gcp", "react", "angular", "vue",
	"django", "flask", "spring", "kafka", "spark", "hadoop", "redis", "mongodb", "postgresql", "mysql", "graphql", "grpc",
	"linux", "jenkins", "gitlab", "elasticsearch", "airflow", "snowflake", "tableau", "figma", "salesforce", "sap",
	"rabbitmq", "nginx", "openshift", "helm", "prometheus", "grafana", "datadog", "dynamodb", "cassandra", "oracle"}

// gapTerms are the tool and technology names of the listing's requirements that the CV does not
// mention: written like names (PostgreSQL, AWS, C++, Node.js, EC2) or known technology words.
func gapTerms(requirements []string, cvWords map[string]bool) []string {
	var out []string
	for _, r := range requirements {
		for _, raw := range strings.FieldsFunc(r, func(c rune) bool {
			return unicode.IsSpace(c) || strings.ContainsRune(",;:()[]/!?\"'", c)
		}) {
			word := strings.TrimRight(raw, ".")
			if !termLike(word) {
				continue
			}
			key := strings.Join(Tokens(word), " ")
			if key == "" || cvWords[key] || slices.Contains(out, key) {
				continue
			}
			if strings.Contains(key, " ") {
				// "Node.js" folds to two words: a gap only when the CV has neither.
				all := true
				for _, part := range strings.Fields(key) {
					if !cvWords[part] {
						all = false
					}
				}
				if all {
					continue
				}
			}
			out = append(out, key)
		}
	}
	return out
}

func termLike(word string) bool {
	if utf8.RuneCountInString(word) < 2 {
		return false
	}
	letters, upper, inner, digit, symbol := 0, 0, false, false, false
	for i, r := range []rune(word) {
		switch {
		case unicode.IsUpper(r):
			letters++
			upper++
			if i > 0 {
				inner = true
			}
		case unicode.IsLetter(r):
			letters++
		case unicode.IsDigit(r):
			digit = true
		case r == '+' || r == '#' || r == '.':
			symbol = true
		}
	}
	switch {
	case letters == 0:
		return false
	case upper == letters && letters >= 2, inner, digit && letters > 0, symbol && letters > 0:
		return true
	case word == "Go":
		return true
	}
	return slices.Contains(knownTerms, Fold(word))
}

// Check keeps the sentences of a draft the sources back; it returns the text kept and how many
// sentences went. A line whose sentences all went goes with them; blank lines stay.
func (c *DraftCheck) Check(text string) (string, int) {
	var lines []string
	removed := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			lines = append(lines, "")
			continue
		}
		marked := sentenceEnd.ReplaceAllString(line, "$1\x00")
		var kept []string
		for _, s := range strings.Split(marked, "\x00") {
			if s = strings.TrimSpace(s); s == "" {
				continue
			}
			if c.backed(s) {
				kept = append(kept, s)
			} else {
				removed++
			}
		}
		if len(kept) > 0 {
			lines = append(lines, strings.Join(kept, " "))
		}
	}
	out := strings.TrimSpace(multipleBlankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
	return out, removed
}

var multipleBlankLines = regexp.MustCompile(`\n{3,}`)

// sentenceEnd ends a sentence: its mark and the space after it.
var sentenceEnd = regexp.MustCompile(`([.!?])\s+`)

func (c *DraftCheck) backed(sentence string) bool {
	for _, e := range emailPattern.FindAllString(sentence, -1) {
		if !strings.Contains(c.corpus, Fold(e)) {
			return false
		}
	}
	for _, u := range urlPattern.FindAllString(sentence, -1) {
		u = strings.TrimRight(u, ".,;")
		bare := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(Fold(u), "https://"), "http://"), "www.")
		if !strings.Contains(c.corpus, bare) {
			return false
		}
	}
	rest := urlPattern.ReplaceAllString(emailPattern.ReplaceAllString(sentence, " "), " ")
	for _, p := range phonePattern.FindAllString(rest, -1) {
		if yearRange.MatchString(strings.TrimSpace(p)) {
			continue // "2019 - 2021" is two years (checked as numbers below), not a phone number
		}
		if d := digitsOf(p); len(d) >= 7 && !strings.Contains(c.digits, d) {
			return false
		}
	}
	for _, n := range numbersOf(rest) {
		if !c.numbers[n] {
			return false
		}
	}
	words := Tokens(sentence)
	joined := " " + strings.Join(words, " ") + " "
	for _, g := range c.gaps {
		if g == "go" {
			if goWord.MatchString(sentence) {
				return false
			}
			continue
		}
		if strings.Contains(joined, " "+g+" ") {
			return false
		}
	}
	return true
}

var goWord = regexp.MustCompile(`\bGo\b`)

var yearRange = regexp.MustCompile(`^(19|20)\d\d\s*[-–/]\s*(19|20)\d\d\)?\.?$`)

// Shorten cuts a text to at most max characters at the end of a sentence, else of a word; false
// when nothing fits.
func Shorten(text string, maxChars int) (string, bool) {
	if maxChars <= 0 || utf8.RuneCountInString(text) <= maxChars {
		return text, true
	}
	r := []rune(text)[:maxChars]
	cut := string(r)
	if i := strings.LastIndexAny(cut, ".!?"); i > 0 {
		return strings.TrimSpace(cut[:i+1]), true
	}
	if i := strings.LastIndexAny(cut, " \n"); i > 0 {
		return strings.TrimSpace(cut[:i]), true
	}
	return "", false
}
