// Package karriereat is the adapter of karriere.at (https://www.karriere.at), Austria's largest
// job board (A-18 item 4; A-13: jobs near Vienna and Sopron). Its robots.txt allows every path
// for `User-agent: *` and its terms of use (karriere.at/nutzungsbedingungen, read 2026-11-28) do
// not forbid reading the job search and job pages (D-24).
//
// A search is the site's own search page, /jobs?keywords=<term>&locations=<place>, asked for
// with the headers its "more jobs" button sends (Accept: application/json, X-Requested-With):
// the site then answers the page's state as JSON instead of the 230 KB HTML around it. Each page
// lists 15 jobs by relevance, not by date, with a day-precise relative date ("Heute",
// "Gestern", "vor 3 Tagen veröffentlicht"), so a search reads up to MaxPages pages. Each role of
// the search profile (its skills when it has no role, at most MaxTerms) is searched in Vienna
// and in Burgenland (the Austrian side of Sopron). The job page's schema.org JobPosting JSON-LD
// (exact posting time, description, salary, address) is read for each new job listed within the
// cut-off, at most MaxDetails a run.
package karriereat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Vienna for the list's local dates, whatever the image ships

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Key is the source's stable id.
const Key = "karriereat"

// DefaultBaseURL is the site.
const DefaultBaseURL = "https://www.karriere.at"

const (
	// MaxTerms caps the profile terms one run searches.
	MaxTerms = 5
	// MaxPages caps the pages (15 jobs each) of one search.
	MaxPages = 3
	// MaxDetails caps the job pages one run reads; the rest wait for the next run.
	MaxDetails = 20
)

// Locations are the places searched (the site's location slugs): Vienna, and Burgenland for
// the towns near Sopron (Eisenstadt, Mattersburg, Neusiedl am See).
var Locations = []string{"wien", "burgenland"}

var vienna = mustLocation("Europe/Vienna")

func mustLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Adapter reads karriere.at.
type Adapter struct {
	base string
	now  func() time.Time
}

// New returns the adapter on the real site.
func New() sources.Adapter { return NewWithBaseURL(DefaultBaseURL, nil) }

// NewWithBaseURL returns the adapter on another origin with a clock (tests; nil: time.Now). The
// clock reads the list's relative dates ("Heute", "Gestern").
func NewWithBaseURL(base string, now func() time.Time) *Adapter {
	if now == nil {
		now = time.Now
	}
	return &Adapter{base: strings.TrimRight(base, "/"), now: now}
}

// Info describes the source.
func (*Adapter) Info() sources.Info {
	return sources.Info{
		Key:             Key,
		Name:            "karriere.at",
		HomeURL:         "https://www.karriere.at",
		DefaultInterval: 30 * time.Minute,
		MinInterval:     30 * time.Minute,
		Attribution:     "Jobs from karriere.at: every listing links back to its job page on karriere.at.",
		Robots:          sources.ObeyRobots,
		HostDelay:       3 * time.Second,
	}
}

// SearchPlan says how many of the profile's terms a run searches (MaxTerms).
func (*Adapter) SearchPlan(p sources.Profile) sources.SearchPlan {
	terms, kind := sources.RolesOrSkills(p)
	return sources.Plan(kind, MaxTerms, len(slugs(terms)))
}

var nonSlug = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// Slug is the site's keyword slug of a term ("Backend Developer" → "backend-developer").
func Slug(term string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(term), "-"), "-")
}

func slugs(terms []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range terms {
		if s := Slug(t); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Searches are the first pages of a profile's searches: each term (at most MaxTerms) in each
// of the Locations.
func Searches(p sources.Profile) []string {
	terms, _ := sources.RolesOrSkills(p)
	all := slugs(terms)
	var out []string
	for _, s := range all[:min(len(all), MaxTerms)] {
		for _, loc := range Locations {
			out = append(out, "/jobs?keywords="+url.QueryEscape(s)+"&locations="+url.QueryEscape(loc))
		}
	}
	return out
}

// Fetch runs the searches, then reads the job pages of new jobs listed within the cut-off.
// Jobs stored before (req.SeenBefore) come back with the list's title and company only, without
// a request: the pipeline marks them seen and keeps what their job page gave.
func (a *Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	var out sources.Result
	var list []item
	listed := map[string]bool{}
	var stop error
	for _, first := range Searches(req.Profile) {
		if stop != nil {
			break
		}
		for page := 1; page <= MaxPages; page++ {
			path := first
			if page > 1 {
				path += "&page=" + strconv.Itoa(page)
			}
			res, err := req.HTTP.Get(ctx, a.base+path,
				sources.WithHeader("Accept", "application/json"), sources.WithHeader("X-Requested-With", "XMLHttpRequest"))
			if err != nil {
				if sources.Classify(err).Code != "http_404" { // 404: the site knows no such search
					stop = err
				}
				break
			}
			items, more, err := parseList(res.Body)
			if err != nil {
				stop = err
				break
			}
			for _, it := range items {
				if it.ID != "" && !listed[it.ID] {
					listed[it.ID] = true
					list = append(list, it)
				}
			}
			if !more || len(items) == 0 {
				break
			}
		}
	}
	now := a.now()
	details := 0
	for _, it := range list {
		if req.SeenBefore(it.ID) {
			out.Postings = append(out.Postings, a.seen(it))
			continue
		}
		if day, ok := listDate(it.Date, now); ok && !day.AddDate(0, 0, 1).After(req.Cutoff) {
			continue // listed on a day wholly before the cut-off
		}
		if stop != nil || details >= MaxDetails {
			continue
		}
		details++
		raw, err := a.detail(ctx, req, it)
		if err != nil {
			if e := sources.Classify(err); e.Kind == sources.KindBlocked || ctx.Err() != nil {
				stop = err
			} else {
				out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: it.ID, Reason: "job page: " + e.Code})
			}
			continue
		}
		out.Postings = append(out.Postings, raw)
	}
	return out, stop
}

func (a *Adapter) jobURL(id string) string { return a.base + "/jobs/" + id }

type item struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Company struct {
		Name string `json:"name"`
	} `json:"company"`
	Locations []struct {
		Name string `json:"name"`
	} `json:"locations"`
	IsHomeOffice    bool   `json:"isHomeOffice"`
	EmploymentTypes string `json:"employmentTypes"`
	Salary          string `json:"salary"`
	Date            string `json:"date"`
}

// parseList reads the active jobs of a search page's state, and whether there is a next page.
// The page's inactive jobs ("Diese Jobs hast du verpasst") are no longer open and are left out.
func parseList(body []byte) ([]item, bool, error) {
	var page struct {
		Data struct {
			List *struct {
				LoadMore struct {
					Active bool `json:"active"`
				} `json:"loadMoreJobsButton"`
				Active *struct {
					Items []struct {
						Job *item `json:"jobsItem"`
					} `json:"items"`
				} `json:"activeItems"`
			} `json:"jobsSearchList"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, false, sources.Failed("parse", err)
	}
	l := page.Data.List
	if l == nil || l.Active == nil {
		return nil, false, sources.Failed("parse", errors.New("no job list in the search page's state"))
	}
	var out []item
	for _, it := range l.Active.Items {
		if it.Job != nil { // the other items are adverts and the job alarm box
			out = append(out, *it.Job)
		}
	}
	return out, l.LoadMore.Active, nil
}

var (
	daysAgo   = regexp.MustCompile(`(?i)\bvor (\d+) tag`)
	todayWord = regexp.MustCompile(`(?i)\b(heute|stunde|minute)`)
	dayMonth  = regexp.MustCompile(`\b(\d{1,2})\.(\d{1,2})\.(\d{4})\b`)
)

// listDate reads the list's date ("Heute veröffentlicht", "Gestern veröffentlicht", "vor 3
// Tagen veröffentlicht", "20.11.2026") as the start of that day in Vienna.
func listDate(s string, now time.Time) (time.Time, bool) {
	n := now.In(vienna)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, vienna)
	switch {
	case todayWord.MatchString(s):
		return today, true
	case strings.Contains(strings.ToLower(s), "gestern"):
		return today.AddDate(0, 0, -1), true
	}
	if m := daysAgo.FindStringSubmatch(s); m != nil {
		d, _ := strconv.Atoi(m[1])
		return today.AddDate(0, 0, -d), true
	}
	if m := dayMonth.FindStringSubmatch(s); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		if mo >= 1 && mo <= 12 && d >= 1 && d <= 31 {
			return time.Date(y, time.Month(mo), d, 0, 0, 0, 0, vienna), true
		}
	}
	return time.Time{}, false
}

// seen is a job stored before: its title and company, so the listing is marked seen without
// replacing what its job page gave (exact date, places, salary).
func (a *Adapter) seen(it item) sources.RawPosting {
	return sources.RawPosting{ExternalID: it.ID, URL: a.jobURL(it.ID), Title: strings.TrimSpace(it.Title),
		Company: strings.TrimSpace(it.Company.Name)}
}

func (a *Adapter) detail(ctx context.Context, req sources.Request, it item) (sources.RawPosting, error) {
	u := a.jobURL(it.ID)
	res, err := req.HTTP.Get(ctx, u, sources.WithHeader("Accept", "text/html"))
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
	if block == nil || jp.DatePosted == nil {
		return sources.RawPosting{}, sources.Failed("parse", errors.New("no JobPosting with a date on the job page"))
	}
	raw := it.raw(u)
	if jp.Title != "" {
		raw.Title = jp.Title
	}
	raw.PostedAt, raw.JSONLD = jp.DatePosted, block
	return raw, nil
}

// raw is what the list says about a new job; the job page's JSON-LD adds the rest (the pipeline
// fills empty fields from it: description, salary, countries).
func (it item) raw(u string) sources.RawPosting {
	r := sources.RawPosting{ExternalID: it.ID, URL: u, Title: strings.TrimSpace(it.Title),
		Company: strings.TrimSpace(it.Company.Name), SalaryText: strings.TrimSpace(it.Salary)}
	seen := map[string]bool{}
	for _, l := range it.Locations {
		if p := Place(l.Name); p != "" && !seen[p] {
			seen[p] = true
			r.Cities = append(r.Cities, p)
		}
	}
	r.LocationText = strings.Join(r.Cities, ", ")
	if it.IsHomeOffice {
		// "Homeoffice möglich": some days at home, unless the title says the job is remote.
		r.WorkMode = extract.Hybrid
		if extract.DetectWorkMode("", r.Title, "", "") == extract.Remote {
			r.WorkMode = extract.Remote
		}
	}
	// "Vollzeit, Teilzeit": either; full time is the contract's own kind.
	for _, part := range strings.Split(it.EmploymentTypes, ",") {
		if e := extract.ParseEmploymentType(part); e != extract.EmploymentUnknown && (r.EmploymentType == "" || e == extract.FullTime) {
			r.EmploymentType = e
		}
	}
	return r
}

var (
	district    = regexp.MustCompile(`(?i)^bezirk\s+`)
	parenthesis = regexp.MustCompile(`\s*\([^)]*\)\s*$`)
	wienWord    = regexp.MustCompile(`(?i)(^|[^\p{L}])wien([^\p{L}]|$)`)
)

// Place is the town of one of the site's location names: Vienna's districts and quarters
// ("Wien 22. Bezirk (Donaustadt)", "Erdberg (Wien)", "Südliches Wien") are Vienna; "Bezirk
// Mödling" is Mödling; "Salzburg (Stadt)" is Salzburg.
func Place(name string) string {
	name = strings.TrimSpace(name)
	if wienWord.MatchString(name) {
		return "Wien"
	}
	name = district.ReplaceAllString(name, "")
	return strings.TrimSpace(parenthesis.ReplaceAllString(name, ""))
}
