// Package devjobsat is the adapter of DEVjobs.at (https://en.devjobs.at), Austria's developer
// job board (A-02, A-13: jobs near Vienna and Sopron), read from its allowed pages (D-24):
// robots.txt disallows /api/ and /jobs/search?, and allows the technology and profession pages
// (/jobs/go, /jobs/software-engineer) and the job pages (/job/<id>).
//
// A technology or profession page lists its 15 newest jobs (by their last refresh) in the route
// data the server streams into the page (a turbo-stream of the page's loader data); its further
// pages redirect to /jobs/search?, which robots.txt disallows, so only the first page is read.
// The list has no posting date, so the job page (schema.org JobPosting JSON-LD: datePosted,
// hiringOrganization, jobLocation, baseSalary, description) is read for each new posting
// refreshed within the cut-off. Each skill of the search profile maps to its technology page,
// each role to its profession page (a page that does not exist answers 404 and is skipped); a
// run reads at most MaxQueries list pages and MaxDetails job pages.
package devjobsat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Key is the source's stable id.
const Key = "devjobsat"

// DefaultBaseURL is the English site.
const DefaultBaseURL = "https://en.devjobs.at"

const (
	// MaxQueries caps the list pages of one run (skills first, then roles).
	MaxQueries = 8
	// MaxDetails caps the job pages one run reads; the rest wait for the next run.
	MaxDetails = 20
)

// Adapter reads DEVjobs.at.
type Adapter struct {
	base string
}

// New returns the adapter on the real site.
func New() sources.Adapter { return NewWithBaseURL(DefaultBaseURL) }

// NewWithBaseURL returns the adapter on another origin (tests).
func NewWithBaseURL(base string) *Adapter {
	return &Adapter{base: strings.TrimRight(base, "/")}
}

// Info describes the source.
func (*Adapter) Info() sources.Info {
	return sources.Info{
		Key:             Key,
		Name:            "DEVjobs.at",
		HomeURL:         "https://en.devjobs.at",
		DefaultInterval: 30 * time.Minute,
		MinInterval:     30 * time.Minute,
		Attribution:     "Jobs from DEVjobs.at: every listing links back to its job page on devjobs.at.",
		Robots:          sources.ObeyRobots,
		HostDelay:       3 * time.Second,
	}
}

// slugs maps the dictionary's canonical names to the site's technology slugs where a plain
// lower-case, hyphenated name is not it (seen on the site 2026-11-28).
var slugs = map[string]string{"C++": "c-plus-plus", "C#": "c-sharp"}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug is the page slug for a skill or a role ("Go" → "go", "full stack developer" →
// "full-stack-developer").
func Slug(term string) string {
	if s, ok := slugs[strings.TrimSpace(term)]; ok {
		return s
	}
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(term), "-"), "-")
}

// Pages are the list pages of a profile: a technology page per skill, then a profession page
// per role, at most MaxQueries.
func Pages(p sources.Profile) []string {
	out := allPages(p)
	return out[:min(len(out), MaxQueries)]
}

// SearchPlan says how many of the profile's terms a run searches (MaxQueries).
func (*Adapter) SearchPlan(p sources.Profile) sources.SearchPlan {
	return sources.Plan(sources.SearchTerms, MaxQueries, len(allPages(p)))
}

func allPages(p sources.Profile) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range append(append([]string(nil), p.Skills...), p.Roles...) {
		if s := Slug(t); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, "/jobs/"+s)
		}
	}
	return out
}

// Fetch reads the list pages, then the job pages of new postings refreshed within the cut-off.
// Postings stored before (req.SeenBefore) come back with what the list says, without a request
// and without a title or date (the list has neither): the pipeline marks them seen and keeps what
// their job page gave. New jobs refreshed before the cut-off were posted before it and are left
// out (the list has no posting date).
func (a *Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	var out sources.Result
	var list []job
	listed := map[string]bool{}
	var stop error
	for _, path := range Pages(req.Profile) {
		res, err := req.HTTP.Get(ctx, a.base+path, sources.WithHeader("Accept", "text/html"))
		if err != nil {
			if sources.Classify(err).Code == "http_404" {
				continue // no such technology or profession page
			}
			stop = err
			break
		}
		jobs, err := parseList(res.Body)
		if err != nil {
			stop = err
			break
		}
		for _, j := range jobs {
			if j.Slug != "" && !listed[j.Slug] {
				listed[j.Slug] = true
				list = append(list, j)
			}
		}
	}
	details := 0
	for _, j := range list {
		if req.SeenBefore(j.Slug) {
			out.Postings = append(out.Postings, j.raw(a.jobURL(j)))
			continue
		}
		refreshed, ok := extract.ParseTime(j.SortedAt)
		if !ok {
			out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: j.Slug, Reason: "no refresh time"})
			continue
		}
		if refreshed.Before(req.Cutoff) || stop != nil || details >= MaxDetails {
			continue
		}
		details++
		raw, err := a.detail(ctx, req, j)
		if err != nil {
			if e := sources.Classify(err); e.Kind == sources.KindBlocked || ctx.Err() != nil {
				stop = err
			} else {
				out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: j.Slug, Reason: "job page: " + e.Code})
			}
			continue
		}
		out.Postings = append(out.Postings, raw)
	}
	return out, stop
}

func (a *Adapter) jobURL(j job) string { return a.base + "/job/" + j.Slug }

type job struct {
	Slug                string          `json:"slug"`
	SortedAt            string          `json:"sortedAt"`
	CreatedAt           string          `json:"createdAt"`
	SalaryYearRangeFrom json.Number     `json:"salaryYearRangeFrom"`
	SalaryYearRangeTo   json.Number     `json:"salaryYearRangeTo"`
	WorkingModels       []titled        `json:"metaJobWorkingModels"`
	EmploymentType      *titled         `json:"employmentType"`
	Level               *titled         `json:"metaJobLevel"`
	JobTitle            *titled         `json:"metaJobTitle"`
	Locations           []location      `json:"metaOsmLocations"`
	Company             *titled         `json:"company"`
	Technologies        []jobTechnology `json:"technologies"`
}

type titled struct {
	Title string `json:"title"`
	Slug  string `json:"slug"`
}

type location struct {
	Title   string `json:"title"`
	Country *struct {
		IsoCode string `json:"isoCode"`
	} `json:"metaCountry"`
}

type jobTechnology struct {
	Tech *titled `json:"metaTechnology"`
}

var enqueue = regexp.MustCompile(`streamController\.enqueue\(("(?:[^"\\]|\\.)*")\)`)

// parseList reads the jobs of a list page from its streamed loader data: the route whose data
// has activeJobs.
func parseList(page []byte) ([]job, error) {
	data, err := loaderData(page)
	if err != nil {
		return nil, err
	}
	for _, route := range data {
		var r struct {
			ActiveJobs *[]struct {
				Model job `json:"model"`
			} `json:"activeJobs"`
		}
		if json.Unmarshal(route, &r) != nil || r.ActiveJobs == nil {
			continue
		}
		out := make([]job, 0, len(*r.ActiveJobs))
		for _, j := range *r.ActiveJobs {
			out = append(out, j.Model)
		}
		return out, nil
	}
	return nil, sources.Failed("parse", errors.New("no job list in the page data"))
}

// loaderData decodes the page's first turbo-stream chunk and returns its loaderData by route.
func loaderData(page []byte) (map[string]json.RawMessage, error) {
	m := enqueue.FindSubmatch(page)
	if m == nil {
		return nil, sources.Failed("parse", errors.New("no streamed route data on the page"))
	}
	var chunk string
	if err := json.Unmarshal(m[1], &chunk); err != nil {
		return nil, sources.Failed("parse", err)
	}
	root, err := decodeTurboStream(chunk)
	if err != nil {
		return nil, sources.Failed("parse", err)
	}
	obj, _ := root.(map[string]any)
	data, _ := obj["loaderData"].(map[string]any)
	if data == nil {
		return nil, sources.Failed("parse", errors.New("no loaderData in the streamed data"))
	}
	out := map[string]json.RawMessage{}
	for k, v := range data {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, sources.Failed("parse", err)
		}
		out[k] = b
	}
	return out, nil
}

// maxDepth bounds the decoded nesting (the data is a tree; references could make it a cycle).
const maxDepth = 64

// decodeTurboStream decodes one turbo-stream chunk: a JSON array of values where an object is
// {"_<key index>": <value index>}, an array a list of value indices, a negative index a constant
// (null, undefined, NaN, ...) and a list starting with a string a typed value (a date, a promise,
// ...). Constants and typed values decode as null.
func decodeTurboStream(chunk string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(chunk))
	dec.UseNumber()
	var values []any
	if err := dec.Decode(&values); err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return nil, errors.New("empty stream")
	}
	var hydrate func(i int64, depth int) any
	hydrate = func(i int64, depth int) any {
		if i < 0 || i >= int64(len(values)) || depth > maxDepth {
			return nil
		}
		switch v := values[i].(type) {
		case map[string]any:
			out := make(map[string]any, len(v))
			for k, vi := range v {
				ki, err := strconv.ParseInt(strings.TrimPrefix(k, "_"), 10, 64)
				if err != nil || ki < 0 || ki >= int64(len(values)) {
					continue
				}
				key, ok := values[ki].(string)
				if !ok {
					continue
				}
				out[key] = hydrate(index(vi), depth+1)
			}
			return out
		case []any:
			if len(v) > 0 {
				if _, typed := v[0].(string); typed {
					return nil
				}
			}
			out := make([]any, 0, len(v))
			for _, vi := range v {
				out = append(out, hydrate(index(vi), depth+1))
			}
			return out
		default:
			return v
		}
	}
	return hydrate(0, 0), nil
}

func index(v any) int64 {
	n, ok := v.(json.Number)
	if !ok {
		return -1
	}
	i, err := n.Int64()
	if err != nil {
		return -1
	}
	return i
}

func (a *Adapter) detail(ctx context.Context, req sources.Request, j job) (sources.RawPosting, error) {
	url := a.jobURL(j)
	res, err := req.HTTP.Get(ctx, url, sources.WithHeader("Accept", "text/html"))
	if err != nil {
		return sources.RawPosting{}, err
	}
	var block []byte
	var jp extract.JobPosting
	for _, b := range extract.FindJSONLD(res.Body) {
		if p, ok := extract.ParseJobPosting(b); ok {
			block, jp = bytes.TrimSpace(b), p
			break
		}
	}
	if block == nil || jp.Title == "" || jp.DatePosted == nil {
		return sources.RawPosting{}, sources.Failed("parse", errors.New("no JobPosting with a title and date on the job page"))
	}
	raw := j.raw(url)
	raw.Title, raw.PostedAt, raw.JSONLD = jp.Title, jp.DatePosted, block
	return raw, nil
}

// raw is what the list says about the job; the job page's JSON-LD adds the rest (the pipeline
// fills empty fields from it: description, cities and countries of the job's addresses).
func (j job) raw(url string) sources.RawPosting {
	r := sources.RawPosting{ExternalID: j.Slug, URL: url, WorkMode: workMode(j.WorkingModels)}
	if j.Company != nil {
		r.Company = strings.TrimSpace(j.Company.Title)
	}
	var places []string
	for _, l := range j.Locations {
		if t := strings.TrimSpace(l.Title); t != "" {
			places = append(places, t)
		}
	}
	r.LocationText = strings.Join(places, ", ")
	for _, t := range j.Technologies {
		if t.Tech != nil && t.Tech.Title != "" {
			r.Tags = append(r.Tags, t.Tech.Title)
		}
	}
	if j.Level != nil {
		r.Seniority = seniority(j.Level.Slug)
	}
	if j.EmploymentType != nil {
		// "Part Time/Full Time": either; full time is the contract's own kind.
		for _, part := range strings.Split(j.EmploymentType.Title, "/") {
			if e := extract.ParseEmploymentType(part); e != extract.EmploymentUnknown && (r.EmploymentType == "" || e == extract.FullTime) {
				r.EmploymentType = e
			}
		}
	}
	// The site states yearly gross salaries in euros; 0 is not given.
	lo, _ := j.SalaryYearRangeFrom.Int64()
	hi, _ := j.SalaryYearRangeTo.Int64()
	if s, ok := extract.SalaryFromAmounts(lo, hi, "EUR", extract.PerYear); ok {
		r.Salary = &s
		switch {
		case lo > 0 && hi > lo:
			r.SalaryText = strconv.FormatInt(lo, 10) + "–" + strconv.FormatInt(hi, 10) + " EUR/year"
		case lo > 0:
			r.SalaryText = "from " + strconv.FormatInt(lo, 10) + " EUR/year"
		default:
			r.SalaryText = "up to " + strconv.FormatInt(hi, 10) + " EUR/year"
		}
	}
	return r
}

// workMode reads the job's working models: fully remote wins (remote is possible), then hybrid,
// then on-site.
func workMode(models []titled) extract.WorkMode {
	mode := extract.WorkMode("")
	for _, m := range models {
		s := strings.ToLower(m.Slug + " " + m.Title)
		switch {
		case strings.Contains(s, "remote"):
			return extract.Remote
		case strings.Contains(s, "hybrid"):
			mode = extract.Hybrid
		case mode == "" && (strings.Contains(s, "onsite") || strings.Contains(s, "on-site") || strings.Contains(s, "office")):
			mode = extract.Onsite
		}
	}
	return mode
}

// seniority reads the job level slugs (junior-job-level, erfahren-job-level for "Experienced",
// senior-job-level, lead-job-level).
func seniority(slug string) extract.Seniority {
	s := strings.ToLower(slug)
	switch {
	case strings.Contains(s, "intern") || strings.Contains(s, "praktik"):
		return extract.Intern
	case strings.Contains(s, "junior"):
		return extract.Junior
	case strings.Contains(s, "erfahren") || strings.Contains(s, "experienced") || strings.Contains(s, "mid"):
		return extract.Mid
	case strings.Contains(s, "senior"):
		return extract.Senior
	case strings.Contains(s, "lead") || strings.Contains(s, "head"):
		return extract.Lead
	}
	return ""
}
