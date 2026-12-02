// Package cvonline is the adapter of Cvonline.hu (https://www.cvonline.hu), a Hungarian job
// board strong in IT and engineering jobs, which also carries jobs in Austria (A-18 item 4; A-13:
// jobs near Budapest and Vienna). Its robots.txt (read 2026-11-28) allows the search pages
// /hu/allashirdetesek and the job pages /hu/allas/ for `User-agent: *` (it shuts out /search/,
// the admin and user paths) and asks for a Crawl-delay of 10 seconds, which is the adapter's
// host delay. Its terms for job seekers (felhasznalasi-feltetelek, read 2026-11-28) forbid
// business use of the job seekers' services and use that endangers the site; they do not forbid
// reading job ads (their ban on automated software is about the CV database, D-24).
//
// A search is the site's own search page, /hu/allashirdetesek?search=<term>[&page=N] (N from 0):
// 20 jobs a page, ordered by relevance, each with a day-precise date ("28.11.2026", Budapest
// time), the company and the place. The first MaxTerms roles of the search profile (its skills
// when it has no role) are searched, up to MaxPages pages each. The job page's schema.org
// JobPosting JSON-LD (description, employment type, country and town) is read for each new job
// listed on a day within the cut-off, at most MaxDetails a run.
package cvonline

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Budapest for the list's local dates, whatever the image ships

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"golang.org/x/net/html"
)

// Key is the source's stable id.
const Key = "cvonline"

// DefaultBaseURL is the site.
const DefaultBaseURL = "https://www.cvonline.hu"

const (
	// MaxTerms caps the profile terms one run searches.
	MaxTerms = 5
	// MaxPages caps the pages (20 jobs each) of one search.
	MaxPages = 2
	// MaxDetails caps the job pages one run reads; the rest wait for the next run.
	MaxDetails = 15
)

var budapest = mustLocation("Europe/Budapest")

func mustLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Adapter reads Cvonline.hu.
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
		Name:            "Cvonline.hu",
		HomeURL:         "https://www.cvonline.hu",
		DefaultInterval: 30 * time.Minute,
		MinInterval:     30 * time.Minute,
		Attribution:     "Jobs from Cvonline.hu: every listing links back to its job page on cvonline.hu.",
		Robots:          sources.ObeyRobots,
		HostDelay:       10 * time.Second, // the robots.txt's Crawl-delay
	}
}

// SearchPlan says how many of the profile's terms a run searches (MaxTerms).
func (*Adapter) SearchPlan(p sources.Profile) sources.SearchPlan {
	terms, kind := sources.RolesOrSkills(p)
	return sources.Plan(kind, MaxTerms, len(clean(terms)))
}

// clean is the terms lower case, spaces collapsed, without duplicates.
func clean(terms []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range terms {
		t = strings.ToLower(strings.Join(strings.Fields(t), " "))
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// Searches are the first pages of a profile's searches: each term, at most MaxTerms.
func Searches(p sources.Profile) []string {
	terms, _ := sources.RolesOrSkills(p)
	all := clean(terms)
	var out []string
	for _, t := range all[:min(len(all), MaxTerms)] {
		out = append(out, "/hu/allashirdetesek?search="+url.QueryEscape(t))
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
		for page := 0; page < MaxPages; page++ {
			path := first
			if page > 0 {
				path += "&page=" + strconv.Itoa(page)
			}
			res, err := req.HTTP.Get(ctx, a.base+path, sources.WithHeader("Accept", "text/html"))
			if err != nil {
				if sources.Classify(err).Code != "http_404" {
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
				if !listed[it.id] {
					listed[it.id] = true
					list = append(list, it)
				}
			}
			if !more || len(items) == 0 {
				break
			}
		}
	}
	details := 0
	for _, it := range list {
		if req.SeenBefore(it.id) {
			out.Postings = append(out.Postings, a.seen(it))
			continue
		}
		day, ok := listDate(it.date)
		if !ok {
			out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: it.id, Reason: "list: no date"})
			continue
		}
		if day.Before(req.Cutoff) {
			continue // the day's start is all the list says: the pipeline would drop it as too old
		}
		if stop != nil || details >= MaxDetails {
			continue
		}
		details++
		raw, err := a.detail(ctx, req, it, day)
		if err != nil {
			if e := sources.Classify(err); e.Kind == sources.KindBlocked || ctx.Err() != nil {
				stop = err
			} else {
				out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: it.id, Reason: "job page: " + e.Code})
			}
			continue
		}
		out.Postings = append(out.Postings, raw)
	}
	return out, stop
}

// item is one search result as the page shows it.
type item struct {
	id, path, title, company, date, location string
}

var (
	nodeID = regexp.MustCompile(`^node-(\d+)$`)
	// jobPath is a job page: /hu/allas/<slug>, or /hu/premium|freemium|lite/allas/<slug> by the ad's package.
	jobPath = regexp.MustCompile(`^/hu/(?:[a-z]+/)?allas/[^/?#]+$`)
)

// parseList reads the jobs of a search page and whether it links a next page. A page without
// the result view is a changed page; a search without results has the view and no job.
func parseList(page []byte) ([]item, bool, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil, false, sources.Failed("parse", err)
	}
	var items []item
	hasView, next := false, false
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			class := attr(n, "class")
			switch {
			case hasClass(class, "view-job-search"):
				hasView = true
			case n.Data == "li" && hasClass(class, "pager__item--next"):
				next = true
			case n.Data == "article" && hasClass(class, "node-job"):
				if m := nodeID.FindStringSubmatch(attr(n, "id")); m != nil {
					if it := readItem(n, m[1]); it.title != "" && jobPath.MatchString(it.path) {
						items = append(items, it)
					}
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if !hasView {
		return nil, false, sources.Failed("parse", errors.New("no job search view on the search page"))
	}
	return items, next, nil
}

func readItem(article *html.Node, id string) item {
	it := item{id: id, path: attr(article, "about")}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			class := attr(n, "class")
			switch {
			case n.Data == "h2" && hasClass(class, "node__title"):
				it.title = textOf(n)
				return
			case n.Data == "span" && hasClass(class, "date"):
				it.date = textOf(n)
				return
			case hasClass(class, "recruiter-company-profile-job-organization"):
				it.company = textOf(n)
				return
			case n.Data == "div" && hasClass(class, "location"):
				it.location = textOf(n)
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(article)
	return it
}

func hasClass(class, name string) bool {
	for _, c := range strings.Fields(class) {
		if c == name {
			return true
		}
	}
	return false
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

var dayMonthYear = regexp.MustCompile(`\b(\d{1,2})\.(\d{1,2})\.(\d{4})\b`)

// listDate reads the list's date ("28.11.2026,") as the start of that day in Budapest.
func listDate(s string) (time.Time, bool) {
	m := dayMonthYear.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, false
	}
	d, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	y, _ := strconv.Atoi(m[3])
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	return time.Date(y, time.Month(mo), d, 0, 0, 0, 0, budapest), true
}

func (a *Adapter) jobURL(it item) string { return a.base + it.path }

// seen is a job stored before: its title and company, so the listing is marked seen without
// replacing what its job page gave.
func (a *Adapter) seen(it item) sources.RawPosting {
	return sources.RawPosting{ExternalID: it.id, URL: a.jobURL(it), Title: it.title, Company: it.company}
}

func (a *Adapter) detail(ctx context.Context, req sources.Request, it item, day time.Time) (sources.RawPosting, error) {
	u := a.jobURL(it)
	res, err := req.HTTP.Get(ctx, u, sources.WithHeader("Accept", "text/html"))
	if err != nil {
		return sources.RawPosting{}, err
	}
	var block []byte
	for _, b := range extract.FindJSONLD(res.Body) {
		if _, ok := extract.ParseJobPosting(b); ok {
			block = bytes.TrimSpace(b)
			break
		}
	}
	if block == nil {
		return sources.RawPosting{}, sources.Failed("parse", errors.New("no JobPosting on the job page"))
	}
	raw := it.raw(u)
	// The JSON-LD's datePosted is the list's day without a zone: the day's start in Budapest stays.
	raw.PostedAt, raw.JSONLD = &day, block
	return raw, nil
}

// raw is what the list says about a new job; the job page's JSON-LD adds the rest (the pipeline
// fills empty fields from it: description, employment type, town).
func (it item) raw(u string) sources.RawPosting {
	r := sources.RawPosting{ExternalID: it.id, URL: u, Title: it.title, Company: it.company}
	r.LocationText, r.Countries = Place(it.location)
	return r
}

var postcode = regexp.MustCompile(`^\d{4}\s+`)

// Place reads the list's place: a town, then its county or "<postcode> <country>" after a comma
// ("Budapest, Pest", "Tatabánya, 2800 Magyarország"), or a country alone ("Austria"). It answers
// the town and country as text (the county left out) and the country codes it names.
func Place(s string) (string, []string) {
	var keep, countries []string
	for i, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(postcode.ReplaceAllString(strings.TrimSpace(part), ""))
		if part == "" {
			continue
		}
		if code, ok := geo.LookupCountry(part); ok {
			keep, countries = append(keep, part), append(countries, code)
			continue
		}
		if i == 0 {
			keep = append(keep, part)
		}
	}
	return strings.Join(keep, ", "), countries
}
