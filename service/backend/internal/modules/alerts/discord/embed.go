package discord

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/lang"
	"golang.org/x/text/language"
	textmessage "golang.org/x/text/message"
	"golang.org/x/text/number"
)

// Discord's embed limits (characters).
const (
	MaxTitle      = 256
	MaxFieldName  = 256
	MaxFieldValue = 1024
	MaxFields     = 25
	MaxFooter     = 2048
	MaxEmbedTotal = 6000
)

// Payload is the JSON body of one webhook message.
type Payload struct {
	Embeds          []Embed         `json:"embeds"`
	AllowedMentions AllowedMentions `json:"allowed_mentions"`
}

// AllowedMentions with an empty Parse list: a listing's text never pings anyone.
type AllowedMentions struct {
	Parse []string `json:"parse"`
}

// Embed is one rich embed.
type Embed struct {
	Title       string  `json:"title,omitempty"`
	URL         string  `json:"url,omitempty"`
	Description string  `json:"description,omitempty"`
	Fields      []Field `json:"fields,omitempty"`
	Footer      *Footer `json:"footer,omitempty"`
}

// Field is one name and value of an embed.
type Field struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitempty"`
}

// Footer is the embed's footer.
type Footer struct {
	Text string `json:"text"`
}

// ListingMessage is the one message of a matched listing (D-12): its title linking to its first
// source, company, work mode, location or remote scope, tech stack, salary when known, posting
// time, and every source with its link, within Discord's limits.
func ListingMessage(c messages.Catalogue, s notice.Snapshot) Payload {
	e := Embed{Title: s.Title, Footer: &Footer{Text: c.Text(messages.EmbedFooter)}}
	if len(s.Sources) > 0 && webURL(s.Sources[0].URL) {
		e.URL = s.Sources[0].URL
	}
	add := func(name messages.Key, value string, inline bool) {
		if strings.TrimSpace(value) != "" {
			e.Fields = append(e.Fields, Field{Name: c.Text(name), Value: value, Inline: inline})
		}
	}
	add(messages.FieldCompany, s.Company, true)
	add(messages.FieldWorkMode, c.Code(messages.WorkModePrefix, workMode(s.WorkMode)), true)
	if s.WorkMode == "remote" {
		add(messages.FieldRemoteScope, scopeText(c, s.RemoteScope), true)
	} else {
		add(messages.FieldLocation, locationText(c, s), true)
	}
	add(messages.FieldTech, strings.Join(s.Tech, ", "), false)
	if len(s.RequiredLanguages) > 0 {
		names := make([]string, 0, len(s.RequiredLanguages))
		for _, code := range s.RequiredLanguages {
			names = append(names, lang.NameEN(code))
		}
		add(messages.FieldLanguages, strings.Join(names, ", "), true)
	}
	if s.Salary != nil {
		add(messages.FieldSalary, salaryText(c, *s.Salary), true)
	}
	if !s.PostedAt.IsZero() {
		add(messages.FieldPosted, postedText(c, s.PostedAt, s.PostedAtEstimated), true)
	}
	add(messages.FieldSources, sourcesText(s.Sources), false)
	return Payload{Embeds: []Embed{fit(e)}, AllowedMentions: AllowedMentions{Parse: []string{}}}
}

// TestMessage is the message POST /api/v1/alerts/test-message sends.
func TestMessage(c messages.Catalogue) Payload {
	e := Embed{Title: c.Text(messages.TestTitle), Description: c.Text(messages.TestDescription),
		Footer: &Footer{Text: c.Text(messages.EmbedFooter)}}
	return Payload{Embeds: []Embed{fit(e)}, AllowedMentions: AllowedMentions{Parse: []string{}}}
}

func workMode(m string) string {
	switch m {
	case "remote", "hybrid", "onsite":
		return m
	}
	return "unknown"
}

func countryName(code string) string {
	if c, ok := geo.CountryByCode(code); ok && c.NameEN != "" {
		return c.NameEN
	}
	return code
}

func locationText(c messages.Catalogue, s notice.Snapshot) string {
	var places []string
	for _, city := range s.Cities {
		if city.Country == "" {
			places = append(places, city.Name)
			continue
		}
		places = append(places, c.Text(messages.LocationCity, "city", city.Name, "country", countryName(city.Country)))
	}
	if len(places) == 0 {
		for _, code := range s.Countries {
			places = append(places, countryName(code))
		}
	}
	if len(places) == 0 {
		return c.Text(messages.LocationUnknown)
	}
	joined := strings.Join(places, "; ")
	switch {
	case s.LocationUnclear:
		return c.Text(messages.LocationUnclear, "places", joined)
	case s.Area != "":
		return c.Text(messages.LocationInArea, "places", joined, "area", s.Area)
	}
	return joined
}

func scopeText(c messages.Catalogue, s geo.Scope) string {
	if strings.TrimSpace(s.Text) != "" {
		return s.Text
	}
	switch s.Kind {
	case geo.ScopeWorldwide:
		return c.Text(messages.ScopeWorldwide)
	case geo.ScopeRegions, geo.ScopeCountries:
		var names []string
		names = append(names, s.Regions...)
		for _, code := range s.Countries {
			names = append(names, countryName(code))
		}
		if len(names) > 0 {
			return strings.Join(names, ", ")
		}
	case geo.ScopeTimezones:
		if s.Timezone != nil {
			return c.Text(messages.ScopeTimezones, "from", offset(s.Timezone.FromMinutes), "to", offset(s.Timezone.ToMinutes))
		}
	}
	return c.Text(messages.ScopeUnknown)
}

func offset(minutes int) string {
	sign := "+"
	if minutes < 0 {
		sign, minutes = "-", -minutes
	}
	return fmt.Sprintf("%s%02d:%02d", sign, minutes/60, minutes%60)
}

// minorDigits are the currencies whose minor unit is not a hundredth (ISO 4217).
var minorDigits = map[string]int{
	"JPY": 0, "KRW": 0, "ISK": 0, "CLP": 0, "VND": 0, "UGX": 0, "PYG": 0, "XAF": 0, "XOF": 0,
	"BHD": 3, "KWD": 3, "OMR": 3, "JOD": 3, "TND": 3, "LYD": 3, "IQD": 3,
}

// amount formats a minor-unit integer in the catalogue's locale (grouping, decimal mark).
func amount(tag language.Tag, minor int64, currency string) string {
	digits, ok := minorDigits[currency]
	if !ok {
		digits = 2
	}
	scale := int64(1)
	for range digits {
		scale *= 10
	}
	p := textmessage.NewPrinter(tag)
	if minor%scale == 0 {
		return p.Sprint(number.Decimal(minor / scale))
	}
	// A fraction only for display; the stored value stays an integer.
	return p.Sprint(number.Decimal(float64(minor)/float64(scale), number.Scale(digits)))
}

func salaryText(c messages.Catalogue, s notice.Salary) string {
	period := c.Code(messages.PeriodPrefix, s.Period)
	switch {
	case s.Min != nil && s.Max != nil && *s.Min != *s.Max:
		return c.Text(messages.SalaryRange, "min", amount(c.Tag, *s.Min, s.Currency), "max", amount(c.Tag, *s.Max, s.Currency),
			"currency", s.Currency, "period", period)
	case s.Min != nil:
		return c.Text(messages.SalaryFrom, "min", amount(c.Tag, *s.Min, s.Currency), "currency", s.Currency, "period", period)
	case s.Max != nil:
		return c.Text(messages.SalaryUpTo, "max", amount(c.Tag, *s.Max, s.Currency), "currency", s.Currency, "period", period)
	}
	return ""
}

// postedText uses Discord's timestamp markup, which every reader's client shows in their own time
// zone and locale.
func postedText(c messages.Catalogue, at time.Time, estimated bool) string {
	t := fmt.Sprintf("<t:%d:f> (<t:%d:R>)", at.Unix(), at.Unix())
	if estimated {
		return c.Text(messages.PostedEstimated, "time", t)
	}
	return c.Text(messages.PostedExact, "time", t)
}

// sourcesText links every source by name; whole links are dropped rather than cut when the list
// is too long for one field.
func sourcesText(sources []notice.Source) string {
	var b strings.Builder
	for _, s := range sources {
		item := escape(s.Name)
		if webURL(s.URL) {
			item = "[" + item + "](" + s.URL + ")"
		}
		sep := ""
		if b.Len() > 0 {
			sep = "\n"
		}
		if utf8.RuneCountInString(b.String())+utf8.RuneCountInString(sep+item) > MaxFieldValue {
			break
		}
		b.WriteString(sep + item)
	}
	return b.String()
}

func escape(s string) string {
	return strings.NewReplacer("[", "(", "]", ")").Replace(s)
}

func webURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && !strings.ContainsAny(raw, " )")
}

// fit cuts the embed to Discord's limits: title, field names and values, the number of fields,
// and the total over all of them.
func fit(e Embed) Embed {
	e.Title = cut(e.Title, MaxTitle)
	e.Description = cut(e.Description, 4096)
	if len(e.Fields) > MaxFields {
		e.Fields = e.Fields[:MaxFields]
	}
	for i := range e.Fields {
		e.Fields[i].Name = cut(e.Fields[i].Name, MaxFieldName)
		e.Fields[i].Value = cut(e.Fields[i].Value, MaxFieldValue)
	}
	if e.Footer != nil {
		e.Footer.Text = cut(e.Footer.Text, MaxFooter)
	}
	// Over the total: shorten the longest value until it fits.
	for over := Total(e) - MaxEmbedTotal; over > 0; over = Total(e) - MaxEmbedTotal {
		longest := -1
		for i, f := range e.Fields {
			if longest < 0 || utf8.RuneCountInString(f.Value) > utf8.RuneCountInString(e.Fields[longest].Value) {
				longest = i
			}
		}
		if longest < 0 {
			e.Description = cut(e.Description, max(utf8.RuneCountInString(e.Description)-over, 1))
			break
		}
		n := utf8.RuneCountInString(e.Fields[longest].Value)
		if n <= 1 {
			break
		}
		e.Fields[longest].Value = cut(e.Fields[longest].Value, max(n-over, 1))
	}
	return e
}

// Total is the number of characters Discord counts towards an embed's 6000.
func Total(e Embed) int {
	n := utf8.RuneCountInString(e.Title) + utf8.RuneCountInString(e.Description)
	for _, f := range e.Fields {
		n += utf8.RuneCountInString(f.Name) + utf8.RuneCountInString(f.Value)
	}
	if e.Footer != nil {
		n += utf8.RuneCountInString(e.Footer.Text)
	}
	return n
}

// cut shortens s to at most n characters, ending with an ellipsis when it was cut.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}
