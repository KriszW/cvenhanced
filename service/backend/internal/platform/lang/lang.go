// Package lang holds the spoken languages Job Hunter recognises (ISO 639-1 lower-case two-letter
// codes), shared by the listings module (extraction and filtering) and the alerts module (alert
// filter validation and Discord messages).
package lang

import (
	"slices"
	"strings"
)

// Language is one supported spoken language.
type Language struct {
	Code   string // ISO 639-1 lower-case two-letter code ("en", "de", "hu")
	NameEN string // English display name (for Discord embeds and logs)
}

// catalog lists supported languages: the region's most common languages first, then alphabetically
// by English name.
var catalog = []Language{
	{Code: "en", NameEN: "English"},
	{Code: "hu", NameEN: "Hungarian"},
	{Code: "de", NameEN: "German"},
	{Code: "bg", NameEN: "Bulgarian"},
	{Code: "ca", NameEN: "Catalan"},
	{Code: "zh", NameEN: "Chinese"},
	{Code: "hr", NameEN: "Croatian"},
	{Code: "cs", NameEN: "Czech"},
	{Code: "da", NameEN: "Danish"},
	{Code: "nl", NameEN: "Dutch"},
	{Code: "fi", NameEN: "Finnish"},
	{Code: "fr", NameEN: "French"},
	{Code: "el", NameEN: "Greek"},
	{Code: "it", NameEN: "Italian"},
	{Code: "ja", NameEN: "Japanese"},
	{Code: "ko", NameEN: "Korean"},
	{Code: "no", NameEN: "Norwegian"},
	{Code: "pl", NameEN: "Polish"},
	{Code: "pt", NameEN: "Portuguese"},
	{Code: "ro", NameEN: "Romanian"},
	{Code: "ru", NameEN: "Russian"},
	{Code: "sr", NameEN: "Serbian"},
	{Code: "sk", NameEN: "Slovak"},
	{Code: "sl", NameEN: "Slovenian"},
	{Code: "es", NameEN: "Spanish"},
	{Code: "sv", NameEN: "Swedish"},
	{Code: "tr", NameEN: "Turkish"},
	{Code: "uk", NameEN: "Ukrainian"},
}

var byCode = func() map[string]Language {
	m := make(map[string]Language, len(catalog))
	for _, l := range catalog {
		m[l.Code] = l
	}
	return m
}()

// All returns every supported language in catalog order.
func All() []Language {
	return slices.Clone(catalog)
}

// Codes returns every supported ISO 639-1 code in catalog order.
func Codes() []string {
	out := make([]string, len(catalog))
	for i, l := range catalog {
		out[i] = l.Code
	}
	return out
}

// ByCode resolves an ISO 639-1 code (case-insensitive, trimmed).
func ByCode(code string) (Language, bool) {
	l, ok := byCode[strings.ToLower(strings.TrimSpace(code))]
	return l, ok
}

// NameEN returns the English name of code, or code itself when unknown.
func NameEN(code string) string {
	if l, ok := ByCode(code); ok {
		return l.NameEN
	}
	return code
}
