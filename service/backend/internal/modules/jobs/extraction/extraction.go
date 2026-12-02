// Package extraction reads a job listing from a page's text with the AI gateway (task
// "jobs.extract"), for the extractListing query and the refineListing command. Nothing the AI
// answers is taken on trust: every list item and extra fact must appear in the text (compared
// ignoring case, accents, punctuation and spacing), a title, company, location or salary that the
// text does not contain is dropped, and everything is cleaned and capped as a capture is. What was
// dropped is counted, never hidden.
package extraction

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"unicode"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/textsearch"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
)

// Task names the AI call in metrics, spans, logs and the fake's fixture file (jobs.extract.json).
const Task = "jobs.extract"

// Schema is the answer's JSON Schema, in the portable subset (ai.CheckSchema). Limits are only
// hints here: the answer is cleaned and capped afterwards, so a long answer never fails the call.
var Schema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["is_job_listing", "confidence", "title", "company", "location", "employment_type",
    "workplace_type", "salary_text", "requirements", "nice_to_have", "responsibilities", "benefits",
    "extra_info", "language"],
  "properties": {
    "is_job_listing": {"type": "boolean", "description": "Whether the text is one job listing."},
    "confidence": {"type": "number", "description": "How sure you are that the text is one job listing, from 0 to 1."},
    "title": {"type": ["string", "null"], "description": "The job title exactly as the text writes it."},
    "company": {"type": ["string", "null"], "description": "The hiring company exactly as the text writes it."},
    "location": {"type": ["string", "null"], "description": "Where the job is, exactly as the text writes it."},
    "employment_type": {"type": ["string", "null"], "description": "full_time, part_time, contractor, temporary, intern, volunteer, per_diem or other; null when the text does not say."},
    "workplace_type": {"type": "string", "enum": ["", "onsite", "hybrid", "remote"], "description": "Where the work is done; empty string when the text does not say."},
    "salary_text": {"type": ["string", "null"], "description": "The salary exactly as the text writes it; null when it gives none."},
    "requirements": {"type": "array", "items": {"type": "string"}, "description": "Must-have requirements, each copied word for word from the text, at most 100."},
    "nice_to_have": {"type": "array", "items": {"type": "string"}, "description": "Preferred or optional qualifications, copied word for word, at most 100."},
    "responsibilities": {"type": "array", "items": {"type": "string"}, "description": "What the job does day to day, copied word for word, at most 100."},
    "benefits": {"type": "array", "items": {"type": "string"}, "description": "What the employer offers, copied word for word, at most 100."},
    "extra_info": {"type": "array", "description": "Other facts (application deadline, team, contract length, contact, start date), at most 50; the value copied word for word.",
      "items": {"type": "object", "additionalProperties": false, "required": ["label", "value"],
        "properties": {"label": {"type": "string"}, "value": {"type": "string"}}}},
    "language": {"type": ["string", "null"], "description": "The BCP 47 tag of the language the listing is written in, e.g. en or hu."}
  }
}`)

// Instructions is the system prompt.
const Instructions = `You read job listings for CVEnhanced, a CV tailoring tool. The user message holds the text of
one web page (and what an earlier detector found). Return the job listing it contains as JSON.

Rules:
- Never invent anything. Copy every requirement, nice-to-have, responsibility, benefit and extra
  fact word for word from the page text, one item per bullet point or sentence. Items that are not
  in the text will be thrown away.
- Requirements are what a candidate must have; nice_to_have is what is preferred, a plus or an
  advantage; responsibilities are what the job does; benefits are what the employer offers.
- extra_info holds other useful facts with a short English label (for example "Application
  deadline", "Team", "Contract length", "Start date", "Contact").
- Use null (or an empty list) for anything the text does not state.
- language is the language the listing is written in, not the language of this message.
- If the text is not a job listing, set is_job_listing to false and confidence low.`

// Input is what to read.
type Input struct {
	URL       string
	PageTitle string
	// PageText is the cleaned page text (at most domain.MaxDescription characters).
	PageText string
	HTMLLang string
	// Partial is what the extension detected already (may be nil).
	Partial *domain.Content
}

// Dropped counts what the check against the text left out.
type Dropped struct {
	Requirements     int
	NiceToHave       int
	Responsibilities int
	Benefits         int
	ExtraInfo        int
	// Fields names the one-line fields the text does not contain.
	Fields []string
}

// Total is every dropped item and fact.
func (d Dropped) Total() int {
	return d.Requirements + d.NiceToHave + d.Responsibilities + d.Benefits + d.ExtraInfo
}

// Result is the checked reading of the page.
type Result struct {
	// Content holds what the AI found that the text contains; empty where it found nothing.
	Content      domain.Content
	IsJobListing bool
	Confidence   float64
	Dropped      Dropped
}

type answer struct {
	IsJobListing     bool               `json:"is_job_listing"`
	Confidence       float64            `json:"confidence"`
	Title            *string            `json:"title"`
	Company          *string            `json:"company"`
	Location         *string            `json:"location"`
	EmploymentType   *string            `json:"employment_type"`
	WorkplaceType    *string            `json:"workplace_type"`
	SalaryText       *string            `json:"salary_text"`
	Requirements     []string           `json:"requirements"`
	NiceToHave       []string           `json:"nice_to_have"`
	Responsibilities []string           `json:"responsibilities"`
	Benefits         []string           `json:"benefits"`
	ExtraInfo        []domain.ExtraInfo `json:"extra_info"`
	Language         *string            `json:"language"`
}

// Extract asks the AI and checks its answer against the text. AI failures are the gateway's
// catalogue errors, returned as they are.
func Extract(ctx context.Context, client ai.Client, in Input) (Result, error) {
	out, _, err := ai.GenerateJSON[answer](ctx, client, ai.Request{
		Task:   Task,
		System: Instructions,
		Input:  message(in),
		Schema: Schema,
	})
	if err != nil {
		return Result{}, err
	}
	return check(out, in), nil
}

// message is the user message: the page's facts, the detector's findings and the text.
func message(in Input) string {
	var b strings.Builder
	if in.URL != "" {
		b.WriteString("Page address: " + in.URL + "\n")
	}
	if in.PageTitle != "" {
		b.WriteString("Page title: " + in.PageTitle + "\n")
	}
	if in.HTMLLang != "" {
		b.WriteString("Page language attribute: " + in.HTMLLang + "\n")
	}
	if p := in.Partial; p != nil {
		found := map[string]string{"title": p.Title, "company": p.Company, "location": p.Location}
		for _, key := range []string{"title", "company", "location"} {
			if found[key] != "" {
				b.WriteString("Detected " + key + ": " + found[key] + "\n")
			}
		}
	}
	b.WriteString("\nPage text:\n<<<\n")
	b.WriteString(in.PageText)
	b.WriteString("\n>>>\n")
	return b.String()
}

// check cleans the answer and keeps only what the page's title and text contain.
func check(a answer, in Input) Result {
	text := newHaystack(in.PageText)
	withTitle := newHaystack(in.PageTitle + "\n" + in.PageText)
	res := Result{IsJobListing: a.IsJobListing, Confidence: clamp(a.Confidence)}
	c := &res.Content

	oneLine := func(field string, value *string, dst *string) {
		if value == nil {
			return
		}
		v := domain.CleanLine(*value, domain.MaxField)
		switch {
		case v == "":
		case withTitle.contains(v):
			*dst = v
		default:
			res.Dropped.Fields = append(res.Dropped.Fields, field)
		}
	}
	oneLine(domain.FieldTitle, a.Title, &c.Title)
	oneLine(domain.FieldCompany, a.Company, &c.Company)
	oneLine(domain.FieldLocation, a.Location, &c.Location)
	oneLine(domain.FieldSalaryText, a.SalaryText, &c.SalaryText)
	if a.EmploymentType != nil {
		c.EmploymentType = strings.ToLower(domain.CleanLine(*a.EmploymentType, domain.MaxField))
	}
	if a.WorkplaceType != nil {
		switch w := *a.WorkplaceType; w {
		case "onsite", "hybrid", "remote":
			c.WorkplaceType = w
		}
	}
	if a.Language != nil {
		if tag := domain.CleanLine(*a.Language, domain.MaxLanguage); domain.ValidLanguage(tag) {
			c.Language = tag
		}
	}
	c.Requirements, res.Dropped.Requirements = keepFound(a.Requirements, text)
	c.NiceToHave, res.Dropped.NiceToHave = keepFound(a.NiceToHave, text)
	c.Responsibilities, res.Dropped.Responsibilities = keepFound(a.Responsibilities, text)
	c.Benefits, res.Dropped.Benefits = keepFound(a.Benefits, text)
	for _, item := range domain.CleanExtraInfo(a.ExtraInfo) {
		switch {
		case len(c.ExtraInfo) >= domain.MaxExtraInfo:
		case text.contains(item.Value):
			c.ExtraInfo = domain.UnionExtraInfo(c.ExtraInfo, []domain.ExtraInfo{item})
		default:
			res.Dropped.ExtraInfo++
		}
	}
	return res
}

// keepFound cleans items, drops empty ones and repeats, and keeps those the text contains (at
// most MaxItems); it returns them and how many were not in the text.
func keepFound(items []string, text haystack) ([]string, int) {
	out := []string{}
	seen := map[string]bool{}
	dropped := 0
	for _, item := range domain.CleanItems(items) {
		key := normalise(item)
		if seen[key] {
			continue
		}
		seen[key] = true
		if !text.contains(item) {
			dropped++
			continue
		}
		if len(out) < domain.MaxItems {
			out = append(out, item)
		}
	}
	return out, dropped
}

func clamp(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return math.Round(math.Min(1, math.Max(0, v))*100) / 100
}

// haystack is a text normalised once for repeated "does it contain" checks.
type haystack struct{ normalised string }

func newHaystack(text string) haystack { return haystack{normalised: " " + normalise(text) + " "} }

// contains reports whether the text holds needle as a whole run of words, ignoring case, accents,
// punctuation and spacing.
func (h haystack) contains(needle string) bool {
	n := normalise(needle)
	return n != "" && strings.Contains(h.normalised, " "+n+" ")
}

// normalise folds case and accents (textsearch.Fold) and turns every run of characters that are
// not letters or digits into one space, so "• 5+ years of Go." and "5+ Years of GO" compare equal.
func normalise(s string) string {
	folded := textsearch.Fold(s)
	var b strings.Builder
	space := false
	for _, r := range folded {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
			continue
		}
		space = true
	}
	return b.String()
}
