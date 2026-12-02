package domain

import (
	"slices"
	"strings"
	"unicode"
)

// A phone number is kept as the owner wrote it ("+36 1 555 0100"). Forms that ask for the
// country calling code separately get it from the number's "+" (or "00") prefix, read by the ITU
// numbering plan (1 and 7 are one digit, a fixed list of two-digit codes, the rest three digits),
// and the national number without it.

var twoDigitCallingCodes = []string{"20", "27", "30", "31", "32", "33", "34", "36", "39", "40", "41", "43", "44", "45",
	"46", "47", "48", "49", "51", "52", "53", "54", "55", "56", "57", "58", "60", "61", "62", "63", "64", "65", "66", "81",
	"82", "84", "86", "90", "91", "92", "93", "94", "95", "98"}

// callingCodes of common countries (a number without a "+" takes its owner's country's code).
var callingCodes = map[string]string{
	"HU": "36", "DE": "49", "AT": "43", "CH": "41", "GB": "44", "US": "1", "CA": "1", "FR": "33", "IT": "39", "ES": "34",
	"NL": "31", "BE": "32", "LU": "352", "PL": "48", "CZ": "420", "SK": "421", "RO": "40", "HR": "385", "SI": "386",
	"RS": "381", "UA": "380", "IE": "353", "PT": "351", "SE": "46", "NO": "47", "DK": "45", "FI": "358", "GR": "30",
	"BG": "359", "EE": "372", "LV": "371", "LT": "370", "IN": "91", "AU": "61", "NZ": "64", "JP": "81", "CN": "86",
	"BR": "55", "MX": "52", "IL": "972", "TR": "90", "AE": "971", "SG": "65", "ZA": "27", "IS": "354", "MT": "356",
	"CY": "357", "LI": "423",
}

// Phone is a phone number split for forms.
type Phone struct {
	// CallingCode is the country calling code without "+" ("" when unknown).
	CallingCode string
	// National is the rest of the number as written (spaces kept).
	National string
	// Full is the number as the owner wrote it.
	Full string
}

// ParsePhone splits a phone number; country is the owner's country (ISO code), used when the
// number has no international prefix.
func ParsePhone(s, country string) Phone {
	full := strings.TrimSpace(s)
	p := Phone{Full: full}
	rest := full
	switch {
	case strings.HasPrefix(rest, "+"):
		rest = rest[1:]
	case strings.HasPrefix(rest, "00"):
		rest = rest[2:]
	default:
		p.National = full
		p.CallingCode = callingCodes[country]
		return p
	}
	rest = strings.TrimLeft(rest, " ")
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	switch {
	case digits == 0:
		p.National = full
		return p
	case digits <= 3 && digits < len(rest):
		// "+36 1 555 0100": the group before the first separator is the code.
		p.CallingCode = rest[:digits]
	default:
		p.CallingCode = ituPrefix(rest[:digits])
	}
	p.National = strings.TrimLeft(strings.TrimPrefix(rest, p.CallingCode), " -/.")
	return p
}

func ituPrefix(digits string) string {
	switch {
	case digits[0] == '1' || digits[0] == '7':
		return digits[:1]
	case len(digits) >= 2 && slices.Contains(twoDigitCallingCodes, digits[:2]):
		return digits[:2]
	case len(digits) >= 3:
		return digits[:3]
	}
	return digits
}

// callingCodeScore scores an option as the calling code: "+36", "Hungary (+36)", "36", or the
// ISO code of a country with that code (the owner's country first).
func callingCodeScore(o Option, code, ownCountry string) float64 {
	if code == "" {
		return 0
	}
	for _, s := range []string{o.Value, o.Label} {
		if d, ok := plusDigits(s); ok && d == code {
			return 1
		}
		if strings.TrimSpace(s) == code {
			return 0.9
		}
	}
	if c := CountryCode(o.Value); c != "" && callingCodes[c] == code {
		if c == ownCountry {
			return 0.95
		}
		return 0.7
	}
	return 0
}

// plusDigits finds "+<digits>" in s.
func plusDigits(s string) (string, bool) {
	i := strings.IndexByte(s, '+')
	if i < 0 {
		return "", false
	}
	end := i + 1
	for end < len(s) && unicode.IsDigit(rune(s[end])) {
		end++
	}
	if end == i+1 {
		return "", false
	}
	return s[i+1 : end], true
}

// digitsOf keeps only the digits of s.
func digitsOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
