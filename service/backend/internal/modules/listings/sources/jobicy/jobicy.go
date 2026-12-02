// Package jobicy is the adapter of Jobicy (https://jobicy.com), read through its free public jobs
// API (https://jobicy.com/jobs-rss-feed, D-24): remote jobs of the last 7 days, newest first,
// 100 a page with cursor paging. One run reads the engineering category and pages back to the
// 72-hour cut-off (one or two pages on 2026-11-28). The skills filter (tag) is not used: it would
// only narrow a category the run reads whole in a request or two, and the alert filter matches
// roles as well as skills. Its terms: credit Jobicy as the source with a link to the job's
// Jobicy page, keep applications going through that page, stay under 30 requests a second and
// follow Retry-After on 429.
package jobicy

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Key is the source's stable id.
const Key = "jobicy"

// DefaultURL is the jobs endpoint.
const DefaultURL = "https://jobicy.com/api/jobs"

// Category is the industry slug read.
const Category = "engineering"

// MaxPages caps the pages of one run (100 jobs each).
const MaxPages = 3

// Adapter reads Jobicy.
type Adapter struct {
	url string
}

// New returns the adapter on the real API.
func New() sources.Adapter { return Adapter{url: DefaultURL} }

// NewWithURL returns the adapter on another endpoint (tests).
func NewWithURL(url string) sources.Adapter { return Adapter{url: url} }

// Info describes the source.
func (Adapter) Info() sources.Info {
	return sources.Info{
		Key:     Key,
		Name:    "Jobicy",
		HomeURL: "https://jobicy.com",
		// The API allows 30 requests a second; jobs appear about three hours after publication.
		DefaultInterval: 30 * time.Minute,
		MinInterval:     30 * time.Minute,
		Attribution:     "Jobs from Jobicy's free public jobs API: Jobicy is credited as the source and every job links back to its Jobicy page (Jobicy API fair use).",
		Robots:          sources.DocumentedAPI,
	}
}

type page struct {
	Success    *bool             `json:"success"`
	Jobs       []json.RawMessage `json:"jobs"`
	NextCursor *string           `json:"nextCursor"`
}

type job struct {
	ID             json.Number     `json:"id"`
	URL            string          `json:"url"`
	JobTitle       string          `json:"jobTitle"`
	CompanyName    string          `json:"companyName"`
	JobIndustry    json.RawMessage `json:"jobIndustry"`
	JobType        json.RawMessage `json:"jobType"`
	JobGeo         string          `json:"jobGeo"`
	JobLevel       string          `json:"jobLevel"`
	JobDescription string          `json:"jobDescription"`
	PubDate        string          `json:"pubDate"`
	SalaryMin      *float64        `json:"salaryMin"`
	SalaryMax      *float64        `json:"salaryMax"`
	SalaryCurrency string          `json:"salaryCurrency"`
	SalaryPeriod   string          `json:"salaryPeriod"`
}

// Fetch pages the engineering category back to the cut-off, and stops early at the last page or
// at a page whose jobs were all seen before.
func (a Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	var out sources.Result
	cursor := ""
	for n := 1; n <= MaxPages; n++ {
		v := url.Values{"count": {"100"}, "industry": {Category}}
		if cursor != "" {
			v.Set("cursor", cursor)
		}
		res, err := req.HTTP.Get(ctx, a.url+"?"+v.Encode(), sources.WithHeader("Accept", "application/json"))
		if err != nil {
			return out, err
		}
		var p page
		if err := json.Unmarshal(res.Body, &p); err != nil {
			return out, sources.Failed("parse", err)
		}
		if p.Success == nil || !*p.Success || p.Jobs == nil {
			return out, sources.Failed("parse", errors.New("no successful jobs answer"))
		}
		var oldest time.Time
		allSeen := len(p.Jobs) > 0
		for _, item := range p.Jobs {
			var j job
			dec := json.NewDecoder(strings.NewReader(string(item)))
			dec.UseNumber()
			if err := dec.Decode(&j); err != nil {
				out.Failures = append(out.Failures, sources.ParseFailure{Reason: "not a job object"})
				continue
			}
			posting, reason := toPosting(j)
			if reason != "" {
				out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: posting.ExternalID, Reason: reason})
				continue
			}
			if posting.PostedAt != nil && (oldest.IsZero() || posting.PostedAt.Before(oldest)) {
				oldest = *posting.PostedAt
			}
			if req.Seen == nil || !req.Seen(posting.ExternalID) {
				allSeen = false
			}
			out.Postings = append(out.Postings, posting)
		}
		if p.NextCursor == nil || *p.NextCursor == "" || len(p.Jobs) == 0 || allSeen ||
			(!oldest.IsZero() && oldest.Before(req.Cutoff)) {
			break
		}
		cursor = *p.NextCursor
	}
	return out, nil
}

func toPosting(j job) (sources.RawPosting, string) {
	p := sources.RawPosting{
		ExternalID:      j.ID.String(),
		URL:             strings.TrimSpace(j.URL),
		Title:           strings.TrimSpace(j.JobTitle),
		Company:         strings.TrimSpace(j.CompanyName),
		WorkMode:        extract.Remote,
		RemoteText:      strings.Join(strings.Fields(j.JobGeo), " "),
		Description:     j.JobDescription,
		DescriptionHTML: true,
		Seniority:       seniority(j.JobLevel),
	}
	for _, t := range strs(j.JobType) {
		if e := extract.ParseEmploymentType(t); e != extract.EmploymentUnknown {
			p.EmploymentType = e
			break
		}
	}
	if _, err := strconv.ParseInt(p.ExternalID, 10, 64); err != nil || p.Title == "" || !strings.HasPrefix(p.URL, "http") {
		return p, "missing id, title or url"
	}
	if t, ok := extract.ParseTime(j.PubDate); ok {
		p.PostedAt = &t
	}
	if s, ok := salary(j); ok {
		p.Salary = &s
	}
	return p, ""
}

// strs reads a field that is a list of strings or one string.
func strs(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	return nil
}

// seniority reads the API's levels ("Entry-Level, Junior", "Midweight", "Senior", "Manager",
// "Director"); "Any" says nothing, so the title decides.
func seniority(level string) extract.Seniority {
	l := strings.ToLower(level)
	switch {
	case strings.Contains(l, "junior"), strings.Contains(l, "entry"):
		return extract.Junior
	case strings.Contains(l, "mid"):
		return extract.Mid
	case strings.Contains(l, "senior"):
		return extract.Senior
	case strings.Contains(l, "director"), strings.Contains(l, "manager"), strings.Contains(l, "lead"), strings.Contains(l, "executive"):
		return extract.Lead
	}
	return extract.SeniorityUnknown
}

// salary reads the structured range in the currency's minor unit.
func salary(j job) (extract.Salary, bool) {
	period := map[string]string{"hourly": extract.PerHour, "daily": extract.PerDay, "monthly": extract.PerMonth,
		"yearly": extract.PerYear, "annual": extract.PerYear}[strings.ToLower(strings.TrimSpace(j.SalaryPeriod))]
	currency := strings.ToUpper(strings.TrimSpace(j.SalaryCurrency))
	if period == "" || len(currency) != 3 {
		return extract.Salary{}, false
	}
	unit := float64(extract.MinorUnits(1, currency))
	minor := func(v *float64) *int64 {
		if v == nil || *v <= 0 {
			return nil
		}
		m := int64(math.Round(*v * unit))
		return &m
	}
	s := extract.Salary{Min: minor(j.SalaryMin), Max: minor(j.SalaryMax), Currency: currency, Period: period}
	if s.Min == nil && s.Max == nil {
		return extract.Salary{}, false
	}
	if s.Min != nil && s.Max != nil && *s.Min > *s.Max {
		s.Min, s.Max = s.Max, s.Min
	}
	return s, true
}
