// Package remotive is the adapter of Remotive (https://remotive.com), read through its documented
// public API (https://remotive.com/api/remote-jobs, D-24). Every job there is remote. Its terms:
// link back to the job's Remotive URL and mention Remotive as the source; request the API at most
// about four times a day (more than twice a minute is blocked); jobs appear 24 hours after they
// were published there. One request per run reads the software development category; the API's
// title search would cost a request per search term, which the rate advice does not allow.
package remotive

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Key is the source's stable id.
const Key = "remotive"

// DefaultURL is the API endpoint with the category this app reads.
const DefaultURL = "https://remotive.com/api/remote-jobs?category=software-dev"

// Adapter reads Remotive.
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
		Name:    "Remotive",
		HomeURL: "https://remotive.com",
		// "We advise max. 4 times a day."
		DefaultInterval: 6 * time.Hour,
		MinInterval:     6 * time.Hour,
		Attribution:     "Jobs from Remotive: every job links back to its Remotive page and mentions Remotive as the source (Remotive API terms).",
		Robots:          sources.DocumentedAPI,
	}
}

type response struct {
	Jobs []json.RawMessage `json:"jobs"`
}

type job struct {
	ID                        json.Number `json:"id"`
	URL                       string      `json:"url"`
	Title                     string      `json:"title"`
	CompanyName               string      `json:"company_name"`
	Category                  string      `json:"category"`
	Tags                      []string    `json:"tags"`
	JobType                   string      `json:"job_type"`
	PublicationDate           string      `json:"publication_date"`
	CandidateRequiredLocation string      `json:"candidate_required_location"`
	Salary                    string      `json:"salary"`
	Description               string      `json:"description"`
}

// Fetch reads the API once.
func (a Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	res, err := req.HTTP.Get(ctx, a.url, sources.WithHeader("Accept", "application/json"))
	if err != nil {
		return sources.Result{}, err
	}
	var body response
	if err := json.Unmarshal(res.Body, &body); err != nil {
		return sources.Result{}, sources.Failed("parse", err)
	}
	var out sources.Result
	for _, item := range body.Jobs {
		var j job
		dec := json.NewDecoder(strings.NewReader(string(item)))
		dec.UseNumber()
		if err := dec.Decode(&j); err != nil {
			out.Failures = append(out.Failures, sources.ParseFailure{Reason: "not a job object"})
			continue
		}
		p := sources.RawPosting{
			ExternalID:      j.ID.String(),
			URL:             j.URL,
			Title:           strings.TrimSpace(j.Title),
			Company:         strings.TrimSpace(j.CompanyName),
			WorkMode:        extract.Remote,
			RemoteText:      strings.TrimSpace(j.CandidateRequiredLocation),
			Tags:            j.Tags,
			Description:     j.Description,
			DescriptionHTML: true,
			SalaryText:      strings.TrimSpace(j.Salary),
			EmploymentType:  extract.ParseEmploymentType(j.JobType),
		}
		if _, err := strconv.ParseInt(p.ExternalID, 10, 64); err != nil || p.Title == "" || p.URL == "" {
			out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: p.ExternalID, Reason: "missing id, title or url"})
			continue
		}
		// Remotive's dates carry no zone; they are UTC.
		if t, ok := extract.ParseTime(j.PublicationDate); ok {
			p.PostedAt = &t
		}
		out.Postings = append(out.Postings, p)
	}
	return out, nil
}
