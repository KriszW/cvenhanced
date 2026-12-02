// Package messages is the alerts module's message catalogue: the text the backend must produce
// itself (the Discord messages, general rules §12), in one file per language (<lng>.json here),
// never as literals in code. Another language is one more file.
package messages

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"

	"golang.org/x/text/language"
)

//go:embed *.json
var files embed.FS

// Key names a message.
type Key string

// Every key the code uses; messages_test.go checks each language has exactly these.
const (
	EmbedFooter      Key = "embed.footer"
	FieldCompany     Key = "field.company"
	FieldWorkMode    Key = "field.workMode"
	FieldLocation    Key = "field.location"
	FieldRemoteScope Key = "field.remoteScope"
	FieldTech        Key = "field.tech"
	FieldLanguages   Key = "field.languages"
	FieldSalary      Key = "field.salary"
	FieldPosted      Key = "field.posted"
	FieldSources     Key = "field.sources"
	LocationCity     Key = "location.city"
	LocationInArea   Key = "location.inArea"
	LocationUnclear  Key = "location.unclear"
	LocationUnknown  Key = "location.unknown"
	ScopeWorldwide   Key = "scope.worldwide"
	ScopeUnknown     Key = "scope.unknown"
	ScopeTimezones   Key = "scope.timezones"
	SalaryRange      Key = "salary.range"
	SalaryFrom       Key = "salary.from"
	SalaryUpTo       Key = "salary.upTo"
	PostedExact      Key = "posted.exact"
	PostedEstimated  Key = "posted.estimated"
	TestTitle        Key = "test.title"
	TestDescription  Key = "test.description"
	// The daily digest (A-18 item 5).
	DigestInboxTitle      Key = "digest.inboxTitle"
	DigestTitle           Key = "digest.title"
	DigestTestTitle       Key = "digest.testTitle"
	DigestPeriod          Key = "digest.period"
	DigestTestDescription Key = "digest.testDescription"
	DigestTestEmpty       Key = "digest.testEmpty"
	DigestGroup           Key = "digest.group"
	DigestGroupContinued  Key = "digest.groupContinued"
	DigestLine            Key = "digest.line"
	DigestLineNoCompany   Key = "digest.lineNoCompany"
	DigestMore            Key = "digest.more"
)

// Keys with a code part: workMode.<mode>, period.<period>.
const (
	WorkModePrefix = "workMode."
	PeriodPrefix   = "period."
)

// Keys lists the fixed keys; the code-part keys are listed by WorkModes and Periods.
var Keys = []Key{EmbedFooter, FieldCompany, FieldWorkMode, FieldLocation, FieldRemoteScope, FieldTech, FieldLanguages,
	FieldSalary, FieldPosted, FieldSources, LocationCity, LocationInArea, LocationUnclear, LocationUnknown, ScopeWorldwide,
	ScopeUnknown, ScopeTimezones, SalaryRange, SalaryFrom, SalaryUpTo, PostedExact, PostedEstimated, TestTitle,
	TestDescription, DigestInboxTitle, DigestTitle, DigestTestTitle, DigestPeriod, DigestTestDescription, DigestTestEmpty,
	DigestGroup, DigestGroupContinued, DigestLine, DigestLineNoCompany, DigestMore}

// WorkModes and Periods are the code parts that have a message.
var (
	WorkModes = []string{"remote", "hybrid", "onsite", "unknown"}
	Periods   = []string{"hour", "day", "month", "year"}
)

// Catalogue is one language's messages.
type Catalogue struct {
	Tag  language.Tag
	text map[string]string
}

// Load reads the catalogue of a language (its file must exist).
func Load(tag language.Tag) (Catalogue, error) {
	base, _ := tag.Base()
	raw, err := files.ReadFile(base.String() + ".json")
	if err != nil {
		return Catalogue{}, fmt.Errorf("messages: no catalogue for %s", base)
	}
	c := Catalogue{Tag: tag}
	if err := json.Unmarshal(raw, &c.text); err != nil {
		return Catalogue{}, fmt.Errorf("messages: %s: %w", base, err)
	}
	return c, nil
}

// English is the default catalogue (the user's language in version 1).
func English() Catalogue {
	c, err := Load(language.English)
	if err != nil {
		panic(err)
	}
	return c
}

// Has reports whether the catalogue holds key.
func (c Catalogue) Has(key string) bool {
	_, ok := c.text[key]
	return ok
}

// Len is the number of messages.
func (c Catalogue) Len() int { return len(c.text) }

// Text returns the message with its {placeholders} filled from args (name, value pairs). A missing
// key returns the key itself, so a gap is visible rather than empty.
func (c Catalogue) Text(key Key, args ...string) string {
	return c.text0(string(key), args...)
}

// Code returns the message of a code part (WorkModePrefix + "remote").
func (c Catalogue) Code(prefix, code string, args ...string) string {
	return c.text0(prefix+code, args...)
}

func (c Catalogue) text0(key string, args ...string) string {
	s, ok := c.text[key]
	if !ok {
		return key
	}
	if len(args) == 0 {
		return s
	}
	pairs := make([]string, 0, len(args))
	for i := 0; i+1 < len(args); i += 2 {
		pairs = append(pairs, "{"+args[i]+"}", args[i+1])
	}
	return strings.NewReplacer(pairs...).Replace(s)
}
