package extract

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// JobPosting is what a schema.org JobPosting (JSON-LD) says, flattened. Empty fields were not
// given.
type JobPosting struct {
	Title          string
	Description    string // HTML as given
	Company        string
	DatePosted     *time.Time
	EmploymentType string // the first value, as given ("FULL_TIME")
	Remote         bool   // jobLocationType TELECOMMUTE
	Cities         []string
	Countries      []string // names or codes, as given
	RemoteText     string   // applicantLocationRequirements, joined
	Salary         *Salary
	Identifier     string
	URL            string
}

var ldScript = regexp.MustCompile(`(?is)<script[^>]+type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script>`)

// FindJSONLD returns the JSON-LD blocks of an HTML page.
func FindJSONLD(page []byte) [][]byte {
	var out [][]byte
	for _, m := range ldScript.FindAllSubmatch(page, -1) {
		out = append(out, m[1])
	}
	return out
}

// ParseJobPosting finds the first JobPosting in a JSON-LD block (a single object, an array, or an
// "@graph") and flattens it. ok is false when there is none.
func ParseJobPosting(block []byte) (JobPosting, bool) {
	var root any
	dec := json.NewDecoder(bytes.NewReader(block))
	dec.UseNumber() // amounts stay exact: never a float (general rules §5)
	if err := dec.Decode(&root); err != nil {
		return JobPosting{}, false
	}
	node := findType(root, "JobPosting")
	if node == nil {
		return JobPosting{}, false
	}
	jp := JobPosting{
		Title:       str(node["title"]),
		Description: str(node["description"]),
		URL:         str(node["url"]),
	}
	if org, ok := node["hiringOrganization"].(map[string]any); ok {
		jp.Company = str(org["name"])
	} else {
		jp.Company = str(node["hiringOrganization"])
	}
	if t, ok := parseTime(str(node["datePosted"])); ok {
		jp.DatePosted = &t
	}
	if types := strs(node["employmentType"]); len(types) > 0 {
		jp.EmploymentType = types[0]
	}
	for _, t := range strs(node["jobLocationType"]) {
		if strings.EqualFold(t, "TELECOMMUTE") {
			jp.Remote = true
		}
	}
	for _, loc := range list(node["jobLocation"]) {
		place, _ := loc.(map[string]any)
		addr, _ := place["address"].(map[string]any)
		if addr == nil {
			continue
		}
		if city := str(addr["addressLocality"]); city != "" {
			jp.Cities = append(jp.Cities, city)
		}
		country := str(addr["addressCountry"])
		if c, ok := addr["addressCountry"].(map[string]any); ok {
			country = str(c["name"])
		}
		if country != "" {
			jp.Countries = append(jp.Countries, country)
		}
	}
	var req []string
	for _, r := range list(node["applicantLocationRequirements"]) {
		switch v := r.(type) {
		case map[string]any:
			if n := str(v["name"]); n != "" {
				req = append(req, n)
			}
		case string:
			req = append(req, v)
		}
	}
	jp.RemoteText = strings.Join(req, ", ")
	if id, ok := node["identifier"].(map[string]any); ok {
		jp.Identifier = str(id["value"])
	}
	jp.Salary = ldSalary(node["baseSalary"])
	return jp, true
}

func ldSalary(v any) *Salary {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	currency := str(m["currency"])
	value, _ := m["value"].(map[string]any)
	if value == nil {
		if n, ok := whole(m["value"]); ok {
			value = map[string]any{"value": json.Number(strconv.FormatInt(n, 10))}
		} else {
			return nil
		}
	}
	if currency == "" {
		currency = str(value["currency"])
	}
	lo, okLo := whole(value["minValue"])
	hi, okHi := whole(value["maxValue"])
	if !okLo && !okHi {
		if n, ok := whole(value["value"]); ok {
			lo, hi = n, n
		}
	}
	period := ""
	switch strings.ToUpper(str(value["unitText"])) {
	case "HOUR":
		period = PerHour
	case "DAY":
		period = PerDay
	case "MONTH":
		period = PerMonth
	case "YEAR":
		period = PerYear
	}
	s, ok := SalaryFromAmounts(lo, hi, currency, period)
	if !ok {
		return nil
	}
	return &s
}

// whole reads a JSON number or numeric string as a whole amount (decimals dropped: amounts in
// postings are whole units).
func whole(v any) (int64, bool) {
	var s string
	switch n := v.(type) {
	case json.Number:
		s = n.String()
	case string:
		s = n
	default:
		return 0, false
	}
	s = strings.SplitN(strings.TrimSpace(s), ".", 2)[0]
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

func findType(v any, typ string) map[string]any {
	switch n := v.(type) {
	case map[string]any:
		for _, t := range strs(n["@type"]) {
			if t == typ {
				return n
			}
		}
		if found := findType(n["@graph"], typ); found != nil {
			return found
		}
	case []any:
		for _, item := range n {
			if found := findType(item, typ); found != nil {
				return found
			}
		}
	}
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func strs(v any) []string {
	switch n := v.(type) {
	case string:
		return []string{n}
	case []any:
		var out []string
		for _, item := range n {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func list(v any) []any {
	switch n := v.(type) {
	case []any:
		return n
	case nil:
		return nil
	}
	return []any{v}
}

// parseTime reads the date-time forms postings use: RFC 3339, with or without a zone, or a date.
// A time without a zone is taken as UTC.
func parseTime(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// ParseTime is parseTime for adapters: the date-time forms job boards send.
func ParseTime(s string) (time.Time, bool) { return parseTime(strings.TrimSpace(s)) }
