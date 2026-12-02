// Package arbeitnow is the adapter of Arbeitnow (https://www.arbeitnow.com), read through its
// free public job board API (https://www.arbeitnow.com/api/job-board-api, D-24): jobs from
// European employers, newest first, 300 a page, updated every hour. Its terms: a free public API,
// please do not abuse it, link back to the site. The API has no search filter, so each run pages
// back to the 72-hour cut-off (at most MaxPages pages) and stops early at a page whose IT jobs
// were all seen before. Most of its jobs are not IT jobs (about 860 in 72 hours on 2026-11-28,
// mostly German): only those sources.IsITJob keeps are returned (A-18).
package arbeitnow

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Key is the source's stable id.
const Key = "arbeitnow"

// DefaultURL is the API endpoint; ?page=N is added.
const DefaultURL = "https://www.arbeitnow.com/api/job-board-api"

// MaxPages caps the pages one run reads (300 jobs each; 72 hours were about three pages on
// 2026-11-28).
const MaxPages = 5

// Adapter reads Arbeitnow.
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
		Name:    "Arbeitnow",
		HomeURL: "https://www.arbeitnow.com",
		// "Jobs are updated every hour."
		DefaultInterval: time.Hour,
		MinInterval:     time.Hour,
		Attribution:     "Jobs from Arbeitnow's free public API: every job links back to its Arbeitnow page.",
		Robots:          sources.DocumentedAPI,
	}
}

type page struct {
	Data  []json.RawMessage `json:"data"`
	Links struct {
		Next *string `json:"next"`
	} `json:"links"`
}

type job struct {
	Slug        string   `json:"slug"`
	CompanyName string   `json:"company_name"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Remote      bool     `json:"remote"`
	URL         string   `json:"url"`
	Tags        []string `json:"tags"`
	JobTypes    []string `json:"job_types"`
	Location    string   `json:"location"`
	CreatedAt   int64    `json:"created_at"`
}

// Fetch pages back to the cut-off.
func (a Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	var out sources.Result
	for n := 1; n <= MaxPages; n++ {
		res, err := req.HTTP.Get(ctx, a.url+"?page="+strconv.Itoa(n), sources.WithHeader("Accept", "application/json"))
		if err != nil {
			return out, err
		}
		var p page
		if err := json.Unmarshal(res.Body, &p); err != nil {
			return out, sources.Failed("parse", err)
		}
		oldest := int64(-1)
		kept := 0
		allSeen := true
		for _, item := range p.Data {
			var j job
			if err := json.Unmarshal(item, &j); err != nil {
				out.Failures = append(out.Failures, sources.ParseFailure{Reason: "not a job object"})
				continue
			}
			if j.Slug == "" || j.Title == "" || j.URL == "" {
				out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: j.Slug, Reason: "missing slug, title or url"})
				continue
			}
			if oldest < 0 || j.CreatedAt < oldest {
				oldest = j.CreatedAt
			}
			// Most of Arbeitnow's jobs are not IT jobs (A-18): they are never stored, so they
			// never count as seen either.
			if !sources.IsITJob(j.Title, append(slices.Clone(j.Tags), j.JobTypes...)) {
				continue
			}
			kept++
			if !req.SeenBefore(j.Slug) {
				allSeen = false
			}
			out.Postings = append(out.Postings, posting(j))
		}
		if p.Links.Next == nil || len(p.Data) == 0 || (kept > 0 && allSeen) ||
			(oldest >= 0 && time.Unix(oldest, 0).Before(req.Cutoff)) {
			break
		}
	}
	return out, nil
}

func posting(j job) sources.RawPosting {
	p := sources.RawPosting{
		ExternalID:      j.Slug,
		URL:             j.URL,
		Title:           strings.TrimSpace(j.Title),
		Company:         strings.TrimSpace(j.CompanyName),
		LocationText:    strings.TrimSpace(j.Location),
		Tags:            j.Tags,
		Description:     j.Description,
		DescriptionHTML: true,
	}
	if j.Remote {
		p.WorkMode = extract.Remote
	}
	if j.CreatedAt > 0 {
		t := time.Unix(j.CreatedAt, 0).UTC()
		p.PostedAt = &t
	}
	for _, t := range j.JobTypes {
		if e := extract.ParseEmploymentType(t); e != extract.EmploymentUnknown && p.EmploymentType == "" {
			p.EmploymentType = e
		}
		if s := seniority(t); s != extract.SeniorityUnknown && p.Seniority == "" {
			p.Seniority = s
		}
	}
	return p
}

// seniority reads the levels Arbeitnow's job types name ("Entry", "Mid", "Intern", "Working
// Student"); the rest ("Experienced Professional", "berufserfahren") say nothing exact.
func seniority(jobType string) extract.Seniority {
	switch strings.ToLower(strings.TrimSpace(jobType)) {
	case "entry", "entry level", "berufseinstieg", "no experience required / student":
		return extract.Junior
	case "intern", "internship", "working student", "working student (part time)", "student college", "praktikum":
		return extract.Intern
	case "mid", "mid-level", "mid level":
		return extract.Mid
	}
	return extract.SeniorityUnknown
}
