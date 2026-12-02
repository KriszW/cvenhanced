// Package remoteok is the adapter of Remote OK (https://remoteok.com), read through its
// documented JSON API (https://remoteok.com/api, D-24). Every job there is remote; the API's
// first element holds its terms: link back to the job's Remote OK page and name Remote OK as
// the source. The API has no search filter, so one request reads the newest jobs and the
// extraction and the alert filter do the rest.
package remoteok

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Key is the source's stable id.
const Key = "remoteok"

// DefaultURL is the API endpoint.
const DefaultURL = "https://remoteok.com/api"

// Adapter reads Remote OK.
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
		Name:    "Remote OK",
		HomeURL: "https://remoteok.com",
		// No published request rate; the feed changes a few times an hour (D-13).
		DefaultInterval: 30 * time.Minute,
		MinInterval:     30 * time.Minute,
		Attribution:     "Jobs from Remote OK: every job links back to its Remote OK page and names Remote OK as the source (Remote OK API terms).",
		Robots:          sources.DocumentedAPI,
	}
}

type job struct {
	ID          json.RawMessage `json:"id"`
	Slug        string          `json:"slug"`
	Date        string          `json:"date"`
	Epoch       int64           `json:"epoch"`
	Company     string          `json:"company"`
	Position    string          `json:"position"`
	Tags        []string        `json:"tags"`
	Description string          `json:"description"`
	Location    string          `json:"location"`
	SalaryMin   json.Number     `json:"salary_min"`
	SalaryMax   json.Number     `json:"salary_max"`
	URL         string          `json:"url"`
	Legal       string          `json:"legal"`
}

// Fetch reads the API once.
func (a Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	res, err := req.HTTP.Get(ctx, a.url, sources.WithHeader("Accept", "application/json"))
	if err != nil {
		return sources.Result{}, err
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(res.Body, &raw); err != nil {
		return sources.Result{}, sources.Failed("parse", err)
	}
	var out sources.Result
	for _, item := range raw {
		var j job
		dec := json.NewDecoder(strings.NewReader(string(item)))
		dec.UseNumber()
		if err := dec.Decode(&j); err != nil {
			out.Failures = append(out.Failures, sources.ParseFailure{Reason: "not a job object"})
			continue
		}
		if j.Legal != "" && j.Position == "" {
			continue // the terms element
		}
		p, reason := posting(j)
		if reason != "" {
			out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: p.ExternalID, Reason: reason})
			continue
		}
		out.Postings = append(out.Postings, p)
	}
	return out, nil
}

func posting(j job) (sources.RawPosting, string) {
	id := strings.Trim(string(j.ID), `"`)
	p := sources.RawPosting{
		ExternalID:      id,
		URL:             j.URL,
		Title:           strings.TrimSpace(j.Position),
		Company:         strings.TrimSpace(j.Company),
		LocationText:    strings.TrimSpace(j.Location),
		WorkMode:        extract.Remote,
		RemoteText:      strings.TrimSpace(j.Location),
		Tags:            j.Tags,
		Description:     j.Description,
		DescriptionHTML: true,
	}
	if id == "" || p.Title == "" || p.URL == "" {
		return p, "missing id, position or url"
	}
	if t, ok := extract.ParseTime(j.Date); ok {
		p.PostedAt = &t
	} else if j.Epoch > 0 {
		t := time.Unix(j.Epoch, 0).UTC()
		p.PostedAt = &t
	}
	lo, _ := j.SalaryMin.Int64()
	hi, _ := j.SalaryMax.Int64()
	// Remote OK states salaries in US dollars a year.
	if s, ok := extract.SalaryFromAmounts(lo, hi, "USD", extract.PerYear); ok {
		p.Salary = &s
	}
	return p, ""
}
