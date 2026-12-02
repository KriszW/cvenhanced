package domain

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// RawCapture is a capture as it arrived (the ListingCapture of the contract); nil = left out.
type RawCapture struct {
	URL              string
	CanonicalURL     *string
	Source           string
	Detection        string
	Title            *string
	Company          *string
	Location         *string
	EmploymentType   *string
	WorkplaceType    *string
	SalaryText       *string
	DescriptionText  string
	Requirements     []string
	NiceToHave       []string
	Responsibilities []string
	Benefits         []string
	ExtraInfo        []ExtraInfo
	Language         *string
	PostedAt         *string
	ApplyURL         *string
	Confidence       float64
	CapturedAt       string
}

// Capture is a checked and cleaned capture.
type Capture struct {
	URL          string
	CanonicalURL string
	Source       string
	Detection    string
	Content
	Confidence float64
	CapturedAt time.Time
}

// Problem is one reason an input is refused: the field as a JSON pointer ("/url") and why.
type Problem struct {
	Field  string
	Reason string
}

// Problems is a refused input. It never holds a value that was sent.
type Problems []Problem

func (p Problems) Error() string {
	parts := make([]string, 0, len(p))
	for _, x := range p {
		parts = append(parts, x.Field+": "+x.Reason)
	}
	return "invalid input: " + strings.Join(parts, "; ")
}

// TextTooLong refuses a description or page text over MaxDescription.
type TextTooLong struct {
	// Field is the JSON pointer of the text ("/description_text").
	Field string
}

func (e *TextTooLong) Error() string {
	return fmt.Sprintf("%s is longer than %d characters", e.Field, MaxDescription)
}

// checker collects problems while cleaning.
type checker struct {
	prefix   string
	problems Problems
}

func (c *checker) fail(field, reason string) {
	c.problems = append(c.problems, Problem{Field: c.prefix + "/" + field, Reason: reason})
}

func (c *checker) url(field string, value string, required bool) string {
	switch {
	case value == "" && !required:
		return ""
	case Len(value) > MaxURL:
		c.fail(field, fmt.Sprintf("is longer than %d characters", MaxURL))
	case !IsHTTPURL(value):
		c.fail(field, "is not an http or https address")
	default:
		return trimJS(value)
	}
	return ""
}

func (c *checker) optionalURL(field string, value *string) string {
	if value == nil {
		return ""
	}
	if *value == "" {
		c.fail(field, "is not an http or https address")
		return ""
	}
	return c.url(field, *value, false)
}

func (c *checker) oneOf(field, value string, allowed []string) string {
	if !slices.Contains(allowed, value) {
		c.fail(field, "is not one of "+strings.Join(allowed, ", "))
		return ""
	}
	return value
}

func (c *checker) language(field, value string) string {
	tag := CleanLine(value, MaxLanguage)
	if tag != "" && !ValidLanguage(tag) {
		c.fail(field, "is not a language tag")
		return ""
	}
	return tag
}

func (c *checker) list(field string, items []string) []string {
	if len(items) > MaxItems {
		c.fail(field, fmt.Sprintf("has more than %d items", MaxItems))
		return nil
	}
	return CleanItems(items)
}

func (c *checker) extraInfo(field string, items []ExtraInfo) []ExtraInfo {
	if len(items) > MaxExtraInfo {
		c.fail(field, fmt.Sprintf("has more than %d items", MaxExtraInfo))
		return nil
	}
	return CleanExtraInfo(items)
}

// CleanItems cleans each item to one line of at most MaxItem characters and drops empty ones.
func CleanItems(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text := CleanLine(item, MaxItem); text != "" {
			out = append(out, text)
		}
	}
	return out
}

// CleanExtraInfo cleans labels and values and drops pairs with an empty side.
func CleanExtraInfo(items []ExtraInfo) []ExtraInfo {
	out := make([]ExtraInfo, 0, len(items))
	for _, item := range items {
		label, value := CleanLine(item.Label, MaxLabel), CleanLine(item.Value, MaxItem)
		if label != "" && value != "" {
			out = append(out, ExtraInfo{Label: label, Value: value})
		}
	}
	return out
}

func line(value *string) string {
	if value == nil {
		return ""
	}
	return CleanLine(*value, MaxField)
}

// Description cleans a description and refuses one that is still over MaxDescription.
func Description(field, value string) (string, error) {
	text := UncappedText(value)
	if Len(text) > MaxDescription {
		return "", &TextTooLong{Field: field}
	}
	return text, nil
}

// ParseCapture checks and cleans a capture as parseListingCapture does: strings are trimmed and
// whitespace collapsed, empty optional fields and empty items dropped; a wrong address, source,
// detection, workplace, language, date, confidence or list size is a problem. prefix is the JSON
// pointer of the capture in its request ("" for the whole body). The error is Problems or
// *TextTooLong.
func ParseCapture(raw RawCapture, prefix string) (Capture, error) {
	c := &checker{prefix: prefix}
	out := Capture{
		URL:          c.url("url", raw.URL, true),
		CanonicalURL: c.optionalURL("canonical_url", raw.CanonicalURL),
		Source:       c.oneOf("source", raw.Source, CaptureSources),
		Detection:    c.oneOf("detection", raw.Detection, CaptureDetections),
	}
	out.Title, out.Company, out.Location = line(raw.Title), line(raw.Company), line(raw.Location)
	out.EmploymentType, out.SalaryText = line(raw.EmploymentType), line(raw.SalaryText)
	if raw.WorkplaceType != nil {
		out.WorkplaceType = c.oneOf("workplace_type", *raw.WorkplaceType, Workplaces)
	}
	out.Requirements = c.list("requirements", raw.Requirements)
	out.NiceToHave = c.list("nice_to_have", raw.NiceToHave)
	out.Responsibilities = c.list("responsibilities", raw.Responsibilities)
	out.Benefits = c.list("benefits", raw.Benefits)
	out.ExtraInfo = c.extraInfo("extra_info", raw.ExtraInfo)
	if raw.Language != nil {
		out.Language = c.language("language", *raw.Language)
	}
	if raw.PostedAt != nil {
		if t, ok := ParseDate(*raw.PostedAt); ok {
			out.PostedAt = &t
		} else {
			c.fail("posted_at", "is not an RFC 3339 date")
		}
	}
	out.ApplyURL = c.optionalURL("apply_url", raw.ApplyURL)
	if math.IsNaN(raw.Confidence) || raw.Confidence < 0 || raw.Confidence > 1 {
		c.fail("confidence", "is not between 0 and 1")
	}
	out.Confidence = raw.Confidence
	if t, ok := ParseDate(raw.CapturedAt); ok {
		out.CapturedAt = t
	} else {
		c.fail("captured_at", "is not an RFC 3339 date")
	}
	if len(c.problems) > 0 {
		return Capture{}, c.problems
	}
	text, err := Description(prefix+"/description_text", raw.DescriptionText)
	if err != nil {
		return Capture{}, err
	}
	out.DescriptionText = text
	return out, nil
}

// RawManual is a listing the owner adds in the web app (ManualListing); nil = left out.
type RawManual struct {
	Title            string
	Company          string
	DescriptionText  string
	URL              *string
	Location         *string
	EmploymentType   *string
	WorkplaceType    *string
	SalaryText       *string
	Language         *string
	ApplyURL         *string
	Requirements     []string
	NiceToHave       []string
	Responsibilities []string
	Benefits         []string
	ExtraInfo        []ExtraInfo
}

// Manual is a checked manual listing.
type Manual struct {
	URL string
	Content
}

// ParseManual checks and cleans a manual listing: title, company and text must not be blank.
func ParseManual(raw RawManual) (Manual, error) {
	c := &checker{}
	out := Manual{URL: c.optionalURL("url", raw.URL)}
	out.Title, out.Company = CleanLine(raw.Title, MaxField), CleanLine(raw.Company, MaxField)
	if out.Title == "" {
		c.fail("title", "must not be blank")
	}
	if out.Company == "" {
		c.fail("company", "must not be blank")
	}
	out.Location, out.EmploymentType, out.SalaryText = line(raw.Location), line(raw.EmploymentType), line(raw.SalaryText)
	if raw.WorkplaceType != nil {
		out.WorkplaceType = c.oneOf("workplace_type", *raw.WorkplaceType, Workplaces)
	}
	if raw.Language != nil {
		out.Language = c.language("language", *raw.Language)
	}
	out.ApplyURL = c.optionalURL("apply_url", raw.ApplyURL)
	out.Requirements = c.list("requirements", raw.Requirements)
	out.NiceToHave = c.list("nice_to_have", raw.NiceToHave)
	out.Responsibilities = c.list("responsibilities", raw.Responsibilities)
	out.Benefits = c.list("benefits", raw.Benefits)
	out.ExtraInfo = c.extraInfo("extra_info", raw.ExtraInfo)
	text, err := Description("/description_text", raw.DescriptionText)
	if err != nil {
		return Manual{}, err
	}
	if text == "" {
		c.fail("description_text", "must not be blank")
	}
	out.DescriptionText = text
	if len(c.problems) > 0 {
		return Manual{}, c.problems
	}
	return out, nil
}
