// Package profession is the adapter of profession.hu (https://www.profession.hu), Hungary's
// general job board (A-02), read through the browser fetcher sidecar (D-25): the site answers
// every plain HTTP client with a block page ("The URL you requested has been blocked", HTTP 500,
// measured 2026-11-28), while a real browser gets the pages. Its robots.txt (fetched over plain
// HTTP, which the site allows) allows the /allasok search pages and the /allas job pages (D-24);
// the RSS feed it allows is the unfiltered /allasok?rss only, so searches use the pages.
//
// For each term of the search profile (roles as written, skills by name; Go as "golang") the
// adapter reads the search restricted to the IT development category ("IT programozás,
// Fejlesztés"), published in the last 3 days, newest first, following the next-page link up to
// MaxPages pages. A card names the title, company, place and work mode ("Hibrid • Budapest"),
// salary, contract, tech stack and its publication date ("feladva: Tegnap 09:41", "November
// 26.", Budapest time). The job page (schema.org JobPosting JSON-LD: description, address,
// datePosted) is read only for new postings within the cut-off; a run reads at most MaxQueries
// searches and MaxDetails job pages, slowly (HostDelay).
package profession

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Budapest for the cards' local dates, whatever the image ships

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"golang.org/x/net/html"
)

// Key is the source's stable id.
const Key = "profession"

// DefaultBaseURL is the site.
const DefaultBaseURL = "https://www.profession.hu"

const (
	// MaxQueries caps the searches of one run (skills first, then roles).
	MaxQueries = 6
	// MaxPages caps the pages (20 cards each) of one search.
	MaxPages = 3
	// MaxDetails caps the job pages one run reads; the rest wait for the next run.
	MaxDetails = 15
	// The search's category (IT programozás, Fejlesztés) and its path slug.
	itCategory   = "10"
	categorySlug = "it-programozas-fejlesztes"
	renderLimit  = 45 * time.Second
)

var budapest = mustLocation("Europe/Budapest")

func mustLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Adapter reads profession.hu.
type Adapter struct {
	base string
	now  func() time.Time
}

// New returns the adapter on the real site.
func New() sources.Adapter { return NewWithBaseURL(DefaultBaseURL, nil) }

// NewWithBaseURL returns the adapter on another origin with a clock (tests; nil: time.Now). The
// clock reads the cards' relative dates ("Ma", "Tegnap").
func NewWithBaseURL(base string, now func() time.Time) *Adapter {
	if now == nil {
		now = time.Now
	}
	return &Adapter{base: strings.TrimRight(base, "/"), now: now}
}

// Info describes the source.
func (*Adapter) Info() sources.Info {
	return sources.Info{
		Key:     Key,
		Name:    "Profession.hu",
		HomeURL: "https://www.profession.hu",
		// Hourly and 10 s apart: every request is a real browser render on a site that refuses
		// automated clients, so it stays well below what a person browsing would cause.
		DefaultInterval: time.Hour,
		MinInterval:     time.Hour,
		Attribution:     "Jobs from Profession.hu: every listing links back to its job page on profession.hu.",
		Robots:          sources.ObeyRobots,
		HostDelay:       10 * time.Second,
	}
}

// Terms are the search terms of a profile: the skills (Go as "golang", a bare "go" matches every
// text), then the roles, lower case, without duplicates, at most MaxQueries.
func Terms(p sources.Profile) []string {
	out := allTerms(p)
	return out[:min(len(out), MaxQueries)]
}

// SearchPlan says how many of the profile's terms a run searches (MaxQueries).
func (*Adapter) SearchPlan(p sources.Profile) sources.SearchPlan {
	return sources.Plan(sources.SearchTerms, MaxQueries, len(allTerms(p)))
}

func allTerms(p sources.Profile) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range append(append([]string(nil), p.Skills...), p.Roles...) {
		t = strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(t, ",", " ")), " "))
		if t == "go" {
			t = "golang"
		}
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// SearchURL is the search for term in the IT development category, published in the last 3 days
// (field 40: 4), newest first (field 41: 1).
func SearchURL(base, term string, page int) string {
	fields := make([]string, 42)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0], fields[1], fields[3], fields[40], fields[41] = strconv.Itoa(page), itCategory, url.PathEscape(term), "4", "1"
	return base + "/allasok/" + categorySlug + "/" + strings.Join(fields, ",")
}

// Fetch runs the profile's searches, then reads the job pages of new postings. Postings stored
// before (req.SeenBefore) and postings older than the cut-off by their card's date come back as
// their card gives them, without a request (the pipeline marks stored ones seen and never lets a
// card replace what the job page gave; it drops new ones that are too old).
func (a *Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	var out sources.Result
	var list []card
	listed := map[string]bool{}
	var stop error
	for _, term := range Terms(req.Profile) {
		found, err := a.search(ctx, req, term)
		for _, c := range found {
			if !listed[c.id] {
				listed[c.id] = true
				list = append(list, c)
			}
		}
		if err != nil {
			stop = err
			break
		}
	}
	now := a.now()
	details := 0
	for _, c := range list {
		raw, err := c.raw(a.base, now)
		if err != nil {
			out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: c.id, Reason: err.Error()})
			continue
		}
		if (raw.PostedAt != nil && raw.PostedAt.Before(req.Cutoff)) || req.SeenBefore(c.id) {
			out.Postings = append(out.Postings, raw)
			continue
		}
		if stop != nil || details >= MaxDetails {
			continue
		}
		details++
		if err := a.detail(ctx, req, &raw); err != nil {
			if e := sources.Classify(err); e.Kind == sources.KindBlocked || e.Kind == sources.KindTemporary || ctx.Err() != nil {
				stop = err
			} else {
				out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: c.id, Reason: "job page: " + e.Code})
			}
			continue
		}
		out.Postings = append(out.Postings, raw)
	}
	return out, stop
}

// browse renders a page; a 404 answer is notFound, other non-2xx answers are errors.
func browse(ctx context.Context, req sources.Request, u string) (page []byte, notFound bool, err error) {
	res, err := req.HTTP.Browse(ctx, browserfetch.Request{
		URL:            u,
		Timeout:        renderLimit,
		BlockResources: []browserfetch.Resource{browserfetch.ResourceImage, browserfetch.ResourceFont, browserfetch.ResourceMedia},
	})
	if err != nil {
		return nil, false, err
	}
	switch code := "http_" + strconv.Itoa(res.Status); {
	case res.Status >= 200 && res.Status < 300:
		return res.Body, false, nil
	case res.Status == 404:
		return nil, true, nil
	case res.Status >= 500:
		return nil, false, sources.Temporary(code, errors.New("HTTP "+strconv.Itoa(res.Status)))
	default:
		return nil, false, sources.Failed(code, errors.New("HTTP "+strconv.Itoa(res.Status)))
	}
}

func (a *Adapter) search(ctx context.Context, req sources.Request, term string) ([]card, error) {
	var out []card
	for page := 1; page <= MaxPages; page++ {
		body, notFound, err := browse(ctx, req, SearchURL(a.base, term, page))
		if err != nil {
			return out, err
		}
		if notFound { // the site answers a search without results with 404
			break
		}
		cards, next, err := parseList(body)
		if err != nil {
			return out, err
		}
		out = append(out, cards...)
		if !next || len(cards) == 0 {
			break
		}
	}
	return out, nil
}

// card is one search result as the page shows it.
type card struct {
	id, link, title, company         string
	location, salary, contract, tech string
	posted                           string
}

// parseList reads the result cards of a search page and whether it links a next page. A page
// without the result list is a changed page.
func parseList(page []byte) ([]card, bool, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil, false, sources.Failed("parse", err)
	}
	var cards []card
	hasList, next := false, false
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch id := attr(n, "id"); {
			case id == "advertisement-result-list":
				hasList = true
			case id == "cvdb-list_block_pager-next" && attr(n, "href") != "":
				next = true
			}
			if n.Data == "li" && strings.Contains(attr(n, "class"), "advertisement-result-list-item") && attr(n, "data-prof-id") != "" {
				cards = append(cards, readCard(n))
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if !hasList {
		return nil, false, sources.Failed("parse", errors.New("no result list on the search page"))
	}
	return cards, next, nil
}

func readCard(li *html.Node) card {
	c := card{id: attr(li, "data-prof-id"), link: attr(li, "data-link"), title: attr(li, "data-item-name"), company: attr(li, "data-item-brand")}
	prefix := "detailed-job-card-" + c.id + "-details-"
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if part, ok := strings.CutPrefix(attr(n, "id"), prefix); ok {
				text := textOf(n)
				switch part {
				case "location":
					c.location = text
				case "salary":
					c.salary = text
				case "classificationType":
					c.contract = text
				case "techStacks":
					c.tech = text
				case "start-date":
					c.posted = strings.TrimSpace(strings.TrimPrefix(text, "feladva:"))
				}
			}
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(li)
	return c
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

var district = regexp.MustCompile(`(?i)\s+[IVXL]+\.\s*kerület$`)

// raw is the posting as its card gives it.
func (c card) raw(base string, now time.Time) (sources.RawPosting, error) {
	link, err := url.Parse(c.link)
	if c.id == "" || strings.TrimSpace(c.title) == "" || err != nil || !strings.HasPrefix(link.Path, "/allas/") {
		return sources.RawPosting{}, errors.New("missing id, title or job link")
	}
	r := sources.RawPosting{
		ExternalID: c.id,
		URL:        base + link.Path,
		Title:      strings.Join(strings.Fields(c.title), " "),
		Company:    strings.TrimSpace(c.company),
		SalaryText: c.salary,
	}
	if t, ok := parsePosted(c.posted, now); ok {
		r.PostedAt = &t
	}
	var places []string
	for _, part := range split(c.location) {
		if mode := workMode(part); mode != "" {
			r.WorkMode = mode
			continue
		}
		part = district.ReplaceAllString(part, "")
		if code, ok := geo.LookupCountry(part); ok {
			r.Countries = append(r.Countries, code)
		}
		places = append(places, part)
	}
	r.LocationText = strings.Join(places, ", ")
	for _, part := range split(c.contract) {
		if e := contract(part); e != "" && (r.EmploymentType == "" || e != extract.FullTime) {
			r.EmploymentType = e
		}
	}
	r.Tags = split(c.tech)
	if s, ok := extract.ParseSalary(c.salary); ok {
		r.Salary = &s
	}
	return r, nil
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, "•") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// workMode reads the card's work mode marker in front of the place.
func workMode(part string) extract.WorkMode {
	switch strings.Join(strings.Fields(geo.Fold(part)), " ") {
	case "hibrid", "hybrid":
		return extract.Hybrid
	case "tavmunka", "teljes tavmunka", "home office", "teljes home office", "remote":
		return extract.Remote
	case "helyszini", "irodai":
		return extract.Onsite
	}
	return ""
}

// contract reads the card's contract parts: Teljes munkaidő (full time), Részmunkaidő (part
// time), Vállalkozói (contractor), Szakmai gyakorlat (internship); the kind of contract wins over
// the working time.
func contract(part string) extract.EmploymentType {
	switch strings.Join(strings.Fields(geo.Fold(part)), " ") {
	case "teljes munkaido":
		return extract.FullTime
	case "reszmunkaido":
		return extract.PartTime
	case "vallalkozoi", "megbizasi jogviszony":
		return extract.Contract
	case "szakmai gyakorlat":
		return extract.Internship
	}
	return ""
}

var (
	relative = regexp.MustCompile(`(?i)^(ma|tegnap)\s+(\d{1,2}):(\d{2})$`)
	dated    = regexp.MustCompile(`^(?:(\d{4})\.\s*)?(\p{L}+)\s+(\d{1,2})\.?$`)
	months   = map[string]time.Month{
		"januar": time.January, "februar": time.February, "marcius": time.March, "aprilis": time.April,
		"majus": time.May, "junius": time.June, "julius": time.July, "augusztus": time.August,
		"szeptember": time.September, "oktober": time.October, "november": time.November, "december": time.December,
	}
)

// parsePosted reads a card's publication date in Budapest time: "Ma 02:35" (today), "Tegnap
// 16:55" (yesterday), "November 26." (a day of the last twelve months, taken at its start) or
// "2025. December 3.".
func parsePosted(s string, now time.Time) (time.Time, bool) {
	s = strings.TrimSpace(s)
	local := now.In(budapest)
	if m := relative.FindStringSubmatch(s); m != nil {
		day := local
		if strings.EqualFold(m[1], "tegnap") {
			day = local.AddDate(0, 0, -1)
		}
		h, _ := strconv.Atoi(m[2])
		mi, _ := strconv.Atoi(m[3])
		if h > 23 || mi > 59 {
			return time.Time{}, false
		}
		return time.Date(day.Year(), day.Month(), day.Day(), h, mi, 0, 0, budapest).UTC(), true
	}
	m := dated.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, false
	}
	month, ok := months[geo.Fold(m[2])]
	d, _ := strconv.Atoi(m[3])
	if !ok || d < 1 || d > 31 {
		return time.Time{}, false
	}
	year := local.Year()
	if m[1] != "" {
		year, _ = strconv.Atoi(m[1])
	}
	t := time.Date(year, month, d, 0, 0, 0, 0, budapest)
	if m[1] == "" && t.After(local.Add(24*time.Hour)) {
		t = t.AddDate(-1, 0, 0)
	}
	return t.UTC(), true
}

// detail reads the job page's JobPosting JSON-LD into raw: the date when the card had none, the
// description, the address and the rest (the pipeline fills empty fields from it).
func (a *Adapter) detail(ctx context.Context, req sources.Request, raw *sources.RawPosting) error {
	body, notFound, err := browse(ctx, req, raw.URL)
	if err != nil {
		return err
	}
	if notFound {
		return sources.Failed("http_404", errors.New("job page gone"))
	}
	for _, block := range extract.FindJSONLD(body) {
		jp, ok := extract.ParseJobPosting(block)
		if !ok {
			continue
		}
		if raw.PostedAt == nil {
			raw.PostedAt = jp.DatePosted
		}
		if raw.PostedAt == nil {
			return sources.Failed("parse", errors.New("no publication date on the card or the job page"))
		}
		// The site marks jobs with a home office option as TELECOMMUTE; fully remote jobs say
		// so on the card ("Távmunka"), so without a marker it means hybrid.
		if raw.WorkMode == "" && jp.Remote {
			raw.WorkMode = extract.Hybrid
		}
		raw.JSONLD = bytes.TrimSpace(block)
		return nil
	}
	return sources.Failed("parse", errors.New("no JobPosting on the job page"))
}
