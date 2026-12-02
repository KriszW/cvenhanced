// Package linkedin is the adapter of LinkedIn's public guest job search (A-02, A-10, D-08): the
// one source read against its robots.txt, because the user named it (D-24). It never signs in,
// never uses an account and never solves a captcha. It reads slowly: at most hourly, HostDelay
// between two requests, at most MaxRequests a run; a 429, 999, sign-in wall or captcha ends the
// run as blocked and the scheduler backs off.
//
// How it reads (A-18 item 9, amending A-10; config Listings.Sources.LinkedIn.Fetch): FetchAuto
// (the default) asks the guest API over plain HTTP through the polite client with its honest
// user agent; on a blocked answer it tries that request once through the browser fetcher sidecar
// (D-25) and reads the rest of the run through it; blocked there too, the run is blocked.
// FetchHTTP never uses the sidecar, FetchBrowser only the sidecar (the behaviour before A-18).
// Both ways share the request cap, the host delay and the backoff.
//
// What was measured on 2026-11-28 (service/browser/README.md): the guest search API
// /jobs-guest/jobs/api/seeMoreJobPostings/search answers 10 job cards a call (start=0, 10, ...),
// f_TPR=r259200 limits it to the last 72 hours, f_WT (work mode) does not filter on guest pages;
// the card carries the posting date (<time datetime>); the guest job API
// /jobs-guest/jobs/api/jobPosting/<id> answers the full job (title, company, location,
// description, seniority level, employment type), while /jobs/view/<id> is refused.
//
// A run searches each role of the search profile in the places that matter (A-13): Hungary,
// Austria (Vienna and the Sopron area on the Austrian side), and remote jobs in the European
// Union ("<role> remote"). It then reads the job API for the postings not seen before, newest
// first, as far as the request cap allows; the others wait for the next run. Postings seen before
// come back as their card shows them, without a request (the pipeline marks them seen and never
// lets the card replace what their job page gave).
package linkedin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
	"golang.org/x/net/html"
)

// Key is the source's stable id.
const Key = "linkedin"

// The guest endpoints.
const (
	SearchURL = "https://www.linkedin.com/jobs-guest/jobs/api/seeMoreJobPostings/search"
	JobURL    = "https://www.linkedin.com/jobs-guest/jobs/api/jobPosting/"
	ViewURL   = "https://www.linkedin.com/jobs/view/"
)

// Limits of one run (D-08).
const (
	// MaxRequests caps every request of a run: searches and job pages.
	MaxRequests = 40
	// MaxSearchRequests caps the search pages, so job pages always get the rest.
	MaxSearchRequests = 20
	// MaxPages is how many pages of 10 cards one search reads.
	MaxPages = 2
	// MaxRoles is how many roles of the profile are searched.
	MaxRoles = 6
	// PageSize is the cards one search page holds.
	PageSize = 10
	// HostDelay is the pause between two requests.
	HostDelay = 5 * time.Second
	// PastThreeDays is the guest search's time filter (f_TPR): the last 72 hours, in seconds.
	PastThreeDays = "r259200"
)

// Place is where a search looks.
type Place struct {
	// Location is the guest search's location text.
	Location string
	// Remote adds "remote" to the keywords (the guest pages do not filter by work mode).
	Remote bool
}

// Places are the searches of each role (A-13).
var Places = []Place{
	{Location: "Hungary"},
	{Location: "Austria"},
	{Location: "European Union", Remote: true},
}

// FetchMode says how the adapter reads LinkedIn.
type FetchMode string

// Fetch modes.
const (
	// FetchAuto: plain HTTP; on a block, the browser sidecar for the rest of the run.
	FetchAuto FetchMode = "auto"
	// FetchHTTP: plain HTTP only.
	FetchHTTP FetchMode = "http"
	// FetchBrowser: the browser sidecar only.
	FetchBrowser FetchMode = "browser"
)

// ParseFetchMode reads the config value: auto, http or browser, any case; empty is auto.
func ParseFetchMode(s string) (FetchMode, error) {
	switch m := FetchMode(strings.ToLower(strings.TrimSpace(s))); m {
	case "":
		return FetchAuto, nil
	case FetchAuto, FetchHTTP, FetchBrowser:
		return m, nil
	}
	return "", fmt.Errorf("linkedin fetch mode %q: want auto, http or browser", s)
}

// Options configure the adapter; zero values take the defaults.
type Options struct {
	// Fetch is how pages are read (default FetchAuto).
	Fetch FetchMode
	// MaxRequests caps the requests of a run (default MaxRequests).
	MaxRequests int
	// Now is the clock (default time.Now).
	Now func() time.Time
}

// Adapter reads LinkedIn's guest pages.
type Adapter struct {
	maxRequests int
	now         func() time.Time
	mode        FetchMode
}

// New returns the adapter with the defaults: plain HTTP first, the run's request cap.
func New() sources.Adapter { return NewWith(Options{}) }

// NewWith returns the adapter with o (the registry, tests, the live check).
func NewWith(o Options) sources.Adapter {
	a := Adapter{maxRequests: o.MaxRequests, now: o.Now, mode: o.Fetch}
	if a.maxRequests <= 0 {
		a.maxRequests = MaxRequests
	}
	if a.now == nil {
		a.now = time.Now
	}
	if a.mode == "" {
		a.mode = FetchAuto
	}
	return a
}

// Info describes the source.
func (Adapter) Info() sources.Info {
	return sources.Info{
		Key:     Key,
		Name:    "LinkedIn",
		HomeURL: "https://www.linkedin.com/jobs",
		// D-08, D-13: at most hourly.
		DefaultInterval: time.Hour,
		MinInterval:     time.Hour,
		Attribution:     "Jobs from LinkedIn's public guest job pages, read without signing in: every job links back to its LinkedIn page.",
		Robots:          sources.NamedByUser,
		HostDelay:       HostDelay,
	}
}

// card is a job as the search lists it.
type card struct {
	ID       string
	Title    string
	Company  string
	Location string
	PostedAt *time.Time
}

type search struct {
	keywords string
	place    Place
	done     bool
}

// Fetch searches, then reads the job pages of the new postings.
func (a Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	var out sources.Result
	r := run{a: a, req: req, budget: a.maxRequests}

	var searches []*search
	for _, role := range roles(req.Profile) {
		for _, p := range Places {
			kw := role
			if p.Remote {
				kw += " remote"
			}
			searches = append(searches, &search{keywords: kw, place: p})
		}
	}
	var cards []card
	have := map[string]bool{}
	var softErr error
	// Page 0 of every search first, then page 1, so a small budget still covers every search; at
	// most half the budget goes to searches.
	searchCap := min(MaxSearchRequests, max(1, r.budget/2))
pages:
	for page := 0; page < MaxPages; page++ {
		for _, s := range searches {
			if s.done {
				continue
			}
			if r.searches >= searchCap {
				break pages
			}
			found, err := r.searchPage(ctx, s, page)
			if err != nil {
				if e := sources.Classify(err); e.Kind == sources.KindBlocked || e.Code == "parse" {
					return out, err
				}
				softErr = err
				break pages
			}
			if len(found) < PageSize {
				s.done = true
			}
			allSeen := len(found) > 0
			for _, c := range found {
				if !r.seen(c.ID) {
					allSeen = false
				}
				if !have[c.ID] {
					have[c.ID] = true
					cards = append(cards, c)
				}
			}
			if allSeen {
				s.done = true
			}
		}
	}

	// Postings seen before come back as their card shows them, without a request: the pipeline
	// marks them seen and keeps what their job page gave. Job pages for the others, newest first.
	var fresh []card
	for _, c := range cards {
		if r.seen(c.ID) {
			out.Postings = append(out.Postings, c.raw())
		} else {
			fresh = append(fresh, c)
		}
	}
	slices.SortStableFunc(fresh, func(x, y card) int {
		switch {
		case x.PostedAt == nil || y.PostedAt == nil:
			return 0
		case x.PostedAt.After(*y.PostedAt):
			return -1
		case x.PostedAt.Before(*y.PostedAt):
			return 1
		}
		return 0
	})
	read, readable := 0, 0
	for _, c := range fresh {
		if r.used >= r.budget {
			break
		}
		p, reason, err := r.job(ctx, c)
		if err != nil {
			if sources.Classify(err).Kind == sources.KindBlocked {
				return out, err
			}
			softErr = err
			continue
		}
		read++
		if reason != "" {
			out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: c.ID, Reason: reason})
			continue
		}
		readable++
		out.Postings = append(out.Postings, p)
	}
	if read > 0 && readable == 0 {
		return out, sources.Failed("parse", errors.New("no job page could be read"))
	}
	return out, softErr
}

// raw is the posting as its search card shows it.
func (c card) raw() sources.RawPosting {
	return sources.RawPosting{ExternalID: c.ID, URL: ViewURL + c.ID + "/", Title: c.Title, Company: c.Company,
		LocationText: c.Location, RemoteText: c.Location, PostedAt: c.PostedAt}
}

// roles are the profile's roles, or its skills when it has none, at most MaxRoles.
func roles(p sources.Profile) []string {
	r, _ := sources.RolesOrSkills(p)
	return r[:min(len(r), MaxRoles)]
}

// SearchPlan says how many of the profile's roles (or skills, without roles) a run searches
// (MaxRoles).
func (Adapter) SearchPlan(p sources.Profile) sources.SearchPlan {
	r, kind := sources.RolesOrSkills(p)
	return sources.Plan(kind, MaxRoles, len(r))
}

type run struct {
	a        Adapter
	req      sources.Request
	budget   int
	used     int
	searches int
	// browser: the rest of the run goes through the sidecar (FetchBrowser, or FetchAuto after a
	// block).
	browser bool
}

func (r *run) seen(id string) bool { return r.req.SeenBefore(id) }

// fetch reads one page the run's way. In FetchAuto a blocked plain answer is tried once through
// the sidecar, budget allowing; the sidecar then reads the rest of the run. Without a sidecar to
// fall back to, the plain block stands.
func (r *run) fetch(ctx context.Context, u string) (*sources.Response, error) {
	if r.browser || r.a.mode == FetchBrowser {
		return r.browse(ctx, u)
	}
	res, err := r.get(ctx, u)
	if err == nil || r.a.mode != FetchAuto || sources.Classify(err).Kind != sources.KindBlocked || r.used >= r.budget {
		return res, err
	}
	r.browser = true
	res, berr := r.browse(ctx, u)
	if e := sources.Classify(berr); e != nil && (e.Code == "no_browser" || e.Code == "browser_unavailable") {
		return nil, err
	}
	return res, berr
}

// get asks for one page over plain HTTP. Besides the client's 403 and 429, a 999 and a page a
// browser would show as blocked (a sign-in wall, a captcha) are blocks.
func (r *run) get(ctx context.Context, u string) (*sources.Response, error) {
	r.used++
	res, err := r.req.HTTP.Get(ctx, u, sources.WithHeader("Accept", "text/html"))
	if err != nil {
		if e := sources.Classify(err); e.Code == "http_999" {
			return nil, sources.Blocked(e.Code, e.RetryAfter, e.Err)
		}
		return nil, err
	}
	page := browserfetch.Page{Status: res.Status, FinalURL: res.URL, HTML: string(res.Body)}
	if code, reason := browserfetch.Block(page); code != "" {
		return nil, sources.Blocked(code, 0, errors.New(reason))
	}
	return res, nil
}

// browse renders one page; a refusal comes back as a blocked error from the polite client.
func (r *run) browse(ctx context.Context, u string) (*sources.Response, error) {
	r.used++
	res, err := r.req.HTTP.Browse(ctx, browserfetch.Request{
		URL:     u,
		Timeout: 30 * time.Second,
		BlockResources: []browserfetch.Resource{browserfetch.ResourceImage, browserfetch.ResourceFont,
			browserfetch.ResourceMedia, browserfetch.ResourceStylesheet},
	})
	if err != nil {
		return nil, err
	}
	switch code := "http_" + strconv.Itoa(res.Status); {
	case res.Status == 0 || res.Status >= 200 && res.Status < 300:
		return res, nil
	case res.Status >= 500:
		return res, sources.Temporary(code, fmt.Errorf("HTTP %d", res.Status))
	default:
		return res, sources.Failed(code, fmt.Errorf("HTTP %d", res.Status))
	}
}

func (r *run) searchPage(ctx context.Context, s *search, page int) ([]card, error) {
	r.searches++
	v := url.Values{"keywords": {s.keywords}, "location": {s.place.Location}, "f_TPR": {PastThreeDays},
		"start": {strconv.Itoa(page * PageSize)}}
	res, err := r.fetch(ctx, SearchURL+"?"+v.Encode())
	if err != nil {
		// Past the last result the guest API answers 400 or 404: the search is over.
		if e := sources.Classify(err); page > 0 && (e.Code == "http_400" || e.Code == "http_404") {
			s.done = true
			return nil, nil
		}
		return nil, err
	}
	return parseCards(string(res.Body), r.a.now())
}

var urnPattern = regexp.MustCompile(`^urn:li:jobPosting:(\d+)$`)

// parseCards reads a search page. An empty page has no cards; a page with content but no job
// card means the markup changed: a parse error, never guesses.
func parseCards(page string, now time.Time) ([]card, error) {
	doc, err := parseHTML(page)
	if err != nil {
		return nil, sources.Failed("parse", err)
	}
	nodes := findAll(doc, func(n *html.Node) bool { return strings.HasPrefix(attr(n, "data-entity-urn"), "urn:li:jobPosting:") })
	if len(nodes) == 0 {
		if len(findAll(doc, func(n *html.Node) bool { return n.Data == "li" })) > 0 || text(doc) != "" {
			return nil, sources.Failed("parse", errors.New("search page without job cards"))
		}
		return nil, nil
	}
	var out []card
	for _, n := range nodes {
		m := urnPattern.FindStringSubmatch(attr(n, "data-entity-urn"))
		c := card{
			Title:    text(find(n, tagClass("", "base-search-card__title"))),
			Company:  text(find(n, tagClass("", "base-search-card__subtitle"))),
			Location: text(find(n, tagClass("", "job-search-card__location"))),
		}
		if m == nil || c.Title == "" {
			return nil, sources.Failed("parse", errors.New("job card without id or title"))
		}
		c.ID = m[1]
		if t := find(n, func(n *html.Node) bool { return n.Data == "time" }); t != nil {
			c.PostedAt = postedAt(attr(t, "datetime"), text(t), now)
		}
		out = append(out, c)
	}
	return out, nil
}

var agoPattern = regexp.MustCompile(`(?i)^(\d+)\s+(minute|hour)s?\s+ago`)

// postedAt is the card's date (a day, read as midnight UTC), or the time "N minutes/hours ago"
// gives when the card says so.
func postedAt(datetime, label string, now time.Time) *time.Time {
	if m := agoPattern.FindStringSubmatch(strings.TrimSpace(label)); m != nil {
		n, _ := strconv.Atoi(m[1])
		unit := time.Minute
		if strings.EqualFold(m[2], "hour") {
			unit = time.Hour
		}
		t := now.Add(-time.Duration(n) * unit).UTC().Truncate(time.Minute)
		return &t
	}
	if t, ok := extract.ParseTime(datetime); ok {
		return &t
	}
	return nil
}

// job reads the job API for one card.
func (r *run) job(ctx context.Context, c card) (sources.RawPosting, string, error) {
	res, err := r.fetch(ctx, JobURL+c.ID)
	if err != nil {
		return sources.RawPosting{}, "", err
	}
	p, reason := parseJob(string(res.Body), c)
	return p, reason, nil
}

// parseJob reads a guest job page; the card fills what the page leaves out.
func parseJob(page string, c card) (sources.RawPosting, string) {
	doc, err := parseHTML(page)
	if err != nil {
		return sources.RawPosting{}, "job page not readable"
	}
	desc := find(doc, tagClass("", "show-more-less-html__markup"))
	title := text(find(doc, tagClass("", "top-card-layout__title")))
	if desc == nil || title == "" {
		return sources.RawPosting{}, "job page without title or description"
	}
	p := sources.RawPosting{
		ExternalID:      c.ID,
		URL:             ViewURL + c.ID + "/",
		Title:           title,
		Company:         first(text(find(doc, tagClass("a", "topcard__org-name-link"))), c.Company),
		LocationText:    first(text(find(doc, tagClass("span", "topcard__flavor--bullet"))), c.Location),
		Description:     innerHTML(desc),
		DescriptionHTML: true,
		PostedAt:        c.PostedAt,
	}
	// Where a remote job may be worked from is what LinkedIn shows as its location.
	p.RemoteText = p.LocationText
	for _, item := range findAll(doc, tagClass("li", "description__job-criteria-item")) {
		value := text(find(item, tagClass("", "description__job-criteria-text")))
		switch strings.ToLower(text(find(item, tagClass("", "description__job-criteria-subheader")))) {
		case "seniority level":
			p.Seniority = seniority(value)
		case "employment type":
			p.EmploymentType = extract.ParseEmploymentType(value)
		}
	}
	return p, ""
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// seniority reads LinkedIn's levels. "Mid-Senior level" and "Not Applicable" say nothing exact,
// so the title decides.
func seniority(level string) extract.Seniority {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "internship":
		return extract.Intern
	case "entry level":
		return extract.Junior
	case "associate":
		return extract.Mid
	case "director", "executive":
		return extract.Lead
	}
	return extract.SeniorityUnknown
}
