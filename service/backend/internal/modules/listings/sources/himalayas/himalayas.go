// Package himalayas is the adapter of Himalayas (https://himalayas.app), read through its free
// public jobs API (https://himalayas.app/docs/remote-jobs-api, D-24). Every job there is remote,
// with structured location and time-zone restrictions, seniority, employment type, salary and
// categories. The search endpoint (/jobs/api/search) is read once per role of the search profile,
// for jobs open to the home country, newest first, 20 a page; paging stops at the 72-hour cut-off.
// Its terms: no key needed (requests without one share a public allowance), answers are cached
// for up to an hour, so polling more often gains nothing; show visible Himalayas credit with a
// link back, apply through the job's Himalayas link, and pass the jobs on to no other job board.
package himalayas

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Key is the source's stable id.
const Key = "himalayas"

// DefaultURL is the search endpoint.
const DefaultURL = "https://himalayas.app/jobs/api/search"

// Limits of one run: the searches (one per role) and the pages of each (20 jobs a page).
const (
	MaxQueries = 8
	MaxPages   = 3
)

// DefaultQuery is searched when the profile names no role and no skill.
const DefaultQuery = "software developer"

// Adapter reads Himalayas.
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
		Name:    "Himalayas",
		HomeURL: "https://himalayas.app",
		// "Search answers are cached for up to an hour": polling more often returns the same data.
		DefaultInterval: time.Hour,
		MinInterval:     time.Hour,
		Attribution:     "Jobs from Himalayas' free public jobs API: sourced from Himalayas, every job links back to its Himalayas page and applications go through it (Himalayas API terms).",
		Robots:          sources.DocumentedAPI,
	}
}

type page struct {
	Limit      int               `json:"limit"`
	TotalCount *int              `json:"totalCount"`
	Jobs       []json.RawMessage `json:"jobs"`
}

type job struct {
	Title                string          `json:"title"`
	CompanyName          string          `json:"companyName"`
	EmploymentType       string          `json:"employmentType"`
	MinSalary            *float64        `json:"minSalary"`
	MaxSalary            *float64        `json:"maxSalary"`
	SalaryPeriod         string          `json:"salaryPeriod"`
	Seniority            json.RawMessage `json:"seniority"`
	Currency             string          `json:"currency"`
	LocationRestrictions []string        `json:"locationRestrictions"`
	TimezoneRestrictions []float64       `json:"timezoneRestrictions"`
	Description          string          `json:"description"`
	PubDate              int64           `json:"pubDate"`
	ApplicationLink      string          `json:"applicationLink"`
	GUID                 string          `json:"guid"`
}

// Fetch searches each role (the skills when the profile has no role) for jobs open to the home
// country, newest first, and pages until a page reaches back past the cut-off, holds only jobs
// seen before, or is the last. A failed request ends the run with what was read.
func (a Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	var out sources.Result
	seen := map[string]bool{}
	for _, q := range queries(req.Profile) {
		for n := 1; n <= MaxPages; n++ {
			v := url.Values{"q": {q}, "sort": {"recent"}, "page": {strconv.Itoa(n)}}
			if req.HomeCountry != "" {
				v.Set("country", req.HomeCountry)
			}
			res, err := req.HTTP.Get(ctx, a.url+"?"+v.Encode(), sources.WithHeader("Accept", "application/json"))
			if err != nil {
				return out, err
			}
			var p page
			if err := json.Unmarshal(res.Body, &p); err != nil {
				return out, sources.Failed("parse", err)
			}
			if p.TotalCount == nil || p.Jobs == nil {
				return out, sources.Failed("parse", fmt.Errorf("no jobs or totalCount in the answer"))
			}
			var oldest int64 = -1
			allSeen := len(p.Jobs) > 0
			for _, item := range p.Jobs {
				var j job
				if err := json.Unmarshal(item, &j); err != nil {
					out.Failures = append(out.Failures, sources.ParseFailure{Reason: "not a job object"})
					continue
				}
				posting, reason := toPosting(j)
				if reason != "" {
					out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: posting.ExternalID, Reason: reason})
					continue
				}
				if oldest < 0 || j.PubDate < oldest {
					oldest = j.PubDate
				}
				if req.Seen == nil || !req.Seen(posting.ExternalID) {
					allSeen = false
				}
				if !seen[posting.ExternalID] {
					seen[posting.ExternalID] = true
					out.Postings = append(out.Postings, posting)
				}
			}
			limit := max(p.Limit, len(p.Jobs))
			if len(p.Jobs) == 0 || n*limit >= *p.TotalCount || allSeen ||
				(oldest >= 0 && time.Unix(oldest, 0).Before(req.Cutoff)) {
				break
			}
		}
	}
	return out, nil
}

// queries are the profile's roles, or its skills when it has none, at most MaxQueries.
func queries(p sources.Profile) []string {
	q, _ := sources.RolesOrSkills(p)
	if len(q) == 0 {
		q = []string{DefaultQuery}
	}
	return q[:min(len(q), MaxQueries)]
}

// SearchPlan says how many of the profile's roles (or skills, without roles) a run searches
// (MaxQueries).
func (Adapter) SearchPlan(p sources.Profile) sources.SearchPlan {
	q, kind := sources.RolesOrSkills(p)
	return sources.Plan(kind, MaxQueries, len(q))
}

func toPosting(j job) (sources.RawPosting, string) {
	p := sources.RawPosting{
		ExternalID:      strings.TrimSpace(j.GUID),
		URL:             strings.TrimSpace(j.ApplicationLink),
		Title:           strings.TrimSpace(j.Title),
		Company:         strings.TrimSpace(j.CompanyName),
		WorkMode:        extract.Remote,
		RemoteText:      remoteText(j.LocationRestrictions, j.TimezoneRestrictions),
		Description:     j.Description,
		DescriptionHTML: true,
		EmploymentType:  extract.ParseEmploymentType(j.EmploymentType),
		Seniority:       seniority(j.Seniority),
	}
	if p.URL == "" {
		p.URL = p.ExternalID
	}
	if p.ExternalID == "" || p.Title == "" || !strings.HasPrefix(p.URL, "http") {
		return p, "missing guid, title or link"
	}
	if j.PubDate > 0 {
		t := time.Unix(j.PubDate, 0).UTC()
		p.PostedAt = &t
	}
	if s, ok := salary(j); ok {
		p.Salary = &s
	}
	return p, ""
}

// remoteText is where the job may be worked from: the countries it is restricted to; without
// them, the band of the accepted time zones when it is narrower than the world's; otherwise
// anywhere.
func remoteText(countries []string, zones []float64) string {
	if len(countries) > 0 {
		return strings.Join(countries, ", ")
	}
	if len(zones) > 0 {
		lo, hi := zones[0], zones[0]
		for _, z := range zones {
			lo, hi = math.Min(lo, z), math.Max(hi, z)
		}
		// Every zone from UTC-10 to UTC+12 is no restriction.
		if lo > -10 || hi < 12 {
			return utc(lo) + " to " + utc(hi)
		}
	}
	return "Worldwide"
}

func utc(offset float64) string {
	sign := "+"
	if offset < 0 {
		sign, offset = "-", -offset
	}
	h := int(offset)
	if m := int(math.Round((offset - float64(h)) * 60)); m > 0 {
		return fmt.Sprintf("UTC%s%d:%02d", sign, h, m)
	}
	return fmt.Sprintf("UTC%s%d", sign, h)
}

// seniority reads the API's levels (Entry-level, Mid-level, Senior, Manager, Director,
// Executive): the lowest level a job names, since a job open to several levels names them all.
func seniority(raw json.RawMessage) extract.Seniority {
	var levels []string
	if err := json.Unmarshal(raw, &levels); err != nil {
		var one string
		if json.Unmarshal(raw, &one) == nil {
			levels = []string{one}
		}
	}
	rank := map[extract.Seniority]int{extract.Junior: 1, extract.Mid: 2, extract.Senior: 3, extract.Lead: 4}
	best := extract.SeniorityUnknown
	for _, l := range levels {
		var s extract.Seniority
		switch strings.ToLower(strings.TrimSpace(l)) {
		case "entry-level", "entry level", "junior":
			s = extract.Junior
		case "mid-level", "mid level", "mid":
			s = extract.Mid
		case "senior":
			s = extract.Senior
		case "manager", "director", "executive":
			s = extract.Lead
		default:
			continue
		}
		if best == extract.SeniorityUnknown || rank[s] < rank[best] {
			best = s
		}
	}
	return best
}

// salary reads the structured range in the currency's minor unit; weekly and fortnightly amounts
// have no period of ours and are left out.
func salary(j job) (extract.Salary, bool) {
	period := map[string]string{"hourly": extract.PerHour, "monthly": extract.PerMonth, "annual": extract.PerYear, "": extract.PerYear}[strings.ToLower(j.SalaryPeriod)]
	currency := strings.ToUpper(strings.TrimSpace(j.Currency))
	if period == "" || currency == "" {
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
	s := extract.Salary{Min: minor(j.MinSalary), Max: minor(j.MaxSalary), Currency: currency, Period: period}
	if s.Min == nil && s.Max == nil {
		return extract.Salary{}, false
	}
	if s.Min != nil && s.Max != nil && *s.Min > *s.Max {
		s.Min, s.Max = s.Max, s.Min
	}
	return s, true
}
