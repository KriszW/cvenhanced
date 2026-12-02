// Package nofluffjobs is the adapter of No Fluff Jobs (https://nofluffjobs.com), read from its
// server-rendered search pages (D-24): robots.txt disallows /api/ and the /posting/ pages, so the
// adapter reads the JSON state the site embeds in the allowed search pages (script
// serverApp-state) and, for new postings only, the allowed job page /hu/job/<slug>, whose state
// holds the description and the full requirement lists.
//
// It reads the Hungarian site (A-13). Its search results already include the remote postings of
// the other country sites that No Fluff Jobs offers to people in Hungary (measured 2026-11-28:
// remote postings of the Polish region on /hu/golang and /hu/backend); the list state has no
// field saying whether another region's remote posting is open to Hungary, so the other country
// sites are not read. Each skill of the search profile is a requirement search, each role a
// phrase search, newest first; a run reads at most MaxQueries searches (MaxPages pages each) and
// MaxDetails job pages.
package nofluffjobs

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// Key is the source's stable id.
const Key = "nofluffjobs"

// DefaultBaseURL is the site.
const DefaultBaseURL = "https://nofluffjobs.com"

// Region is the country site read (the user lives in Hungary, A-13).
const Region = "hu"

const (
	// MaxQueries caps the searches of one run (skills first, then roles).
	MaxQueries = 8
	// MaxPages caps the pages of one search. Page N answers the first N*20 postings, so a next
	// page is read only when the whole page is newer than the cut-off.
	MaxPages = 3
	// MaxDetails caps the job pages one run reads; the rest wait for the next run.
	MaxDetails = 20
	pageSize   = 20
)

// Adapter reads No Fluff Jobs.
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
		Name:            "No Fluff Jobs",
		HomeURL:         "https://nofluffjobs.com/hu",
		DefaultInterval: 30 * time.Minute,
		MinInterval:     30 * time.Minute,
		Attribution:     "Job offers from No Fluff Jobs: every listing links back to its offer on nofluffjobs.com.",
		Robots:          sources.ObeyRobots,
		HostDelay:       3 * time.Second,
	}
}

// Fetch runs the profile's searches, then reads the job pages of new postings within the cut-off.
// Postings stored before (req.SeenBefore) and postings older than the cut-off come back as the
// search lists them, without a request (the pipeline marks stored ones seen and never lets their
// list fields replace what the job page gave; it drops new ones that are too old).
func (a *Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	var out sources.Result
	var list []posting
	listed := map[string]bool{}
	var stop error
	for _, criteria := range Queries(req.Profile) {
		found, err := a.search(ctx, req, criteria)
		for _, p := range found {
			if !listed[p.ID] {
				listed[p.ID] = true
				list = append(list, p)
			}
		}
		if err != nil {
			stop = err
			break
		}
	}
	details := 0
	for _, p := range list {
		if err := p.check(); err != nil {
			out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: p.ID, Reason: err.Error()})
			continue
		}
		raw := p.raw(a.base)
		if raw.PostedAt.Before(req.Cutoff) || req.SeenBefore(p.ID) {
			out.Postings = append(out.Postings, raw)
			continue
		}
		if stop != nil || details >= MaxDetails {
			continue
		}
		details++
		d, err := a.detail(ctx, req, p)
		if err != nil {
			if e := sources.Classify(err); e.Kind == sources.KindBlocked || ctx.Err() != nil {
				stop = err
			} else {
				out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: p.ID, Reason: "job page: " + e.Code})
			}
			continue
		}
		d.apply(&raw)
		out.Postings = append(out.Postings, raw)
	}
	return out, stop
}

// requirementNames maps the dictionary's canonical names to No Fluff Jobs' requirement names
// where they differ.
var requirementNames = map[string]string{"Go": "Golang"}

// Queries are the search criteria of a profile: a requirement search per skill, then a phrase
// search per role, at most MaxQueries.
func Queries(p sources.Profile) []string {
	out := allQueries(p)
	return out[:min(len(out), MaxQueries)]
}

// SearchPlan says how many of the profile's terms a run searches (MaxQueries).
func (*Adapter) SearchPlan(p sources.Profile) sources.SearchPlan {
	return sources.Plan(sources.SearchTerms, MaxQueries, len(allQueries(p)))
}

func allQueries(p sources.Profile) []string {
	var out []string
	for _, s := range p.Skills {
		name := strings.TrimSpace(s)
		if n, ok := requirementNames[name]; ok {
			name = n
		}
		if name != "" {
			out = append(out, "requirement="+name)
		}
	}
	for _, r := range p.Roles {
		r = strings.Join(strings.Fields(strings.ReplaceAll(r, `"`, " ")), " ")
		if r != "" {
			out = append(out, `keyword="`+r+`"`)
		}
	}
	return out
}

// SearchURL is the Hungarian site's search page for criteria, newest first.
func SearchURL(base, criteria string, page int) string {
	u := base + "/" + Region + "/?criteria=" + strings.ReplaceAll(url.QueryEscape(criteria), "+", "%20") + "&sort=newest"
	if page > 1 {
		u += "&page=" + strconv.Itoa(page)
	}
	return u
}

func (a *Adapter) search(ctx context.Context, req sources.Request, criteria string) ([]posting, error) {
	var out []posting
	for page := 1; page <= MaxPages; page++ {
		res, err := req.HTTP.Get(ctx, SearchURL(a.base, criteria, page), sources.WithHeader("Accept", "text/html"))
		if err != nil {
			return out, err
		}
		results, err := parseSearch(res.Body)
		if err != nil {
			return out, err
		}
		out = results.Postings
		if len(results.Postings) < page*pageSize || page >= results.TotalPages {
			break
		}
		// Newest first (by the later of posting and renewal): a page whose last posting is
		// older than the cut-off ends the search.
		last := results.Postings[len(results.Postings)-1]
		if time.UnixMilli(max(last.Posted, last.Renewed)).Before(req.Cutoff) {
			break
		}
	}
	return out, nil
}

var stateScript = regexp.MustCompile(`(?s)<script id="serverApp-state" type="application/json">(.*?)</script>`)

// state reads the page's embedded state: one JSON object keyed by the requests the server made.
func state(page []byte) (map[string]json.RawMessage, error) {
	m := stateScript.FindSubmatch(page)
	if m == nil {
		return nil, sources.Failed("parse", errors.New("no serverApp-state script on the page"))
	}
	var st map[string]json.RawMessage
	if err := json.Unmarshal(m[1], &st); err != nil {
		return nil, sources.Failed("parse", err)
	}
	return st, nil
}

type searchResults struct {
	CriteriaSearch json.RawMessage `json:"criteriaSearch"`
	Postings       []posting       `json:"postings"`
	TotalPages     int             `json:"totalPages"`
}

// parseSearch finds the search answer in the state: the entry with criteriaSearch and postings.
func parseSearch(page []byte) (searchResults, error) {
	st, err := state(page)
	if err != nil {
		return searchResults{}, err
	}
	for _, v := range st {
		if len(v) == 0 || v[0] != '{' {
			continue
		}
		var r searchResults
		if json.Unmarshal(v, &r) == nil && r.CriteriaSearch != nil && r.Postings != nil {
			return r, nil
		}
	}
	return searchResults{}, sources.Failed("parse", errors.New("no search results in the page state"))
}

type posting struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Title      string   `json:"title"`
	URL        string   `json:"url"`
	Posted     int64    `json:"posted"`
	Renewed    int64    `json:"renewed"`
	Technology string   `json:"technology"`
	Seniority  []string `json:"seniority"`
	Regions    []string `json:"regions"`
	Location   struct {
		Places     []place `json:"places"`
		Type       string  `json:"type"`
		HybridDesc string  `json:"hybridDesc"`
	} `json:"location"`
	Salary *salary `json:"salary"`
	Tiles  struct {
		Values []struct {
			Value string `json:"value"`
			Type  string `json:"type"`
		} `json:"values"`
	} `json:"tiles"`
}

type place struct {
	City         string `json:"city"`
	ProvinceOnly bool   `json:"provinceOnly"`
	Country      *struct {
		Code string `json:"code"`
		Name string `json:"name"`
	} `json:"country"`
}

type salary struct {
	From     json.Number `json:"from"`
	To       json.Number `json:"to"`
	Type     string      `json:"type"`
	Currency string      `json:"currency"`
	Period   string      `json:"period"`
}

func (p posting) check() error {
	if p.ID == "" || p.URL == "" || strings.TrimSpace(p.Title) == "" || p.Posted <= 0 {
		return errors.New("missing id, url, title or posting time")
	}
	return nil
}

// raw is the posting as the search list gives it.
func (p posting) raw(base string) sources.RawPosting {
	posted := time.UnixMilli(p.Posted).UTC()
	r := sources.RawPosting{
		ExternalID: p.ID,
		URL:        base + "/" + Region + "/job/" + p.URL,
		Title:      strings.TrimSpace(p.Title),
		Company:    strings.TrimSpace(p.Name),
		PostedAt:   &posted,
		WorkMode:   workMode(p.Location.Type),
		Seniority:  seniority(p.Seniority),
	}
	var places []string
	countries := map[string]bool{}
	for _, pl := range p.Location.Places {
		if pl.Country != nil {
			if c := country(pl.Country.Code, pl.Country.Name); c != "" && !countries[c] {
				countries[c] = true
				r.Countries = append(r.Countries, c)
			}
		}
		// "Remote" is not a place; "Germany, DE" names a country.
		city := strings.TrimSpace(pl.City)
		if pl.ProvinceOnly || city == "" || strings.EqualFold(city, "remote") || strings.Contains(city, ",") {
			continue
		}
		r.Cities = append(r.Cities, city)
		places = append(places, city)
	}
	r.LocationText = strings.Join(places, ", ")
	if r.WorkMode == extract.Remote {
		r.RemoteText = remoteText(p.Regions)
	}
	if p.Technology != "" {
		r.Tags = append(r.Tags, p.Technology)
	}
	for _, t := range p.Tiles.Values {
		if t.Type == "requirement" && t.Value != "" {
			r.Tags = append(r.Tags, t.Value)
		}
	}
	r.Description = strings.TrimSpace(p.Location.HybridDesc)
	if s := p.Salary; s != nil {
		r.EmploymentType = contract(s.Type)
		r.Salary, r.SalaryText = s.mapped()
	}
	return r
}

// remoteText names the countries of the regions a remote posting is published for when they
// include Hungary. Otherwise it is empty (restriction unknown, which allows): the Hungarian site
// listed the posting, so the source offers it to people in Hungary.
func remoteText(regions []string) string {
	var names []string
	home := false
	for _, r := range regions {
		code := strings.ToUpper(strings.TrimSpace(r))
		if code == "UA-RU" {
			code = "UA"
		}
		c, ok := geo.CountryByCode(code)
		if !ok {
			continue
		}
		home = home || code == "HU"
		names = append(names, c.NameEN)
	}
	if !home {
		return ""
	}
	return strings.Join(names, ", ")
}

func country(code, name string) string {
	if c, ok := geo.LookupCountry(strings.ToUpper(strings.TrimSpace(code))); ok {
		return c
	}
	if c, ok := geo.LookupCountry(name); ok {
		return c
	}
	return ""
}

func workMode(t string) extract.WorkMode {
	switch strings.ToLower(t) {
	case "remote":
		return extract.Remote
	case "hybrid":
		return extract.Hybrid
	case "onsite", "office":
		return extract.Onsite
	}
	return ""
}

// seniority takes the first level the posting names (Trainee, Junior, Mid, Senior, Expert, Lead).
func seniority(levels []string) extract.Seniority {
	for _, l := range levels {
		switch strings.ToLower(strings.TrimSpace(l)) {
		case "trainee", "intern":
			return extract.Intern
		case "junior":
			return extract.Junior
		case "mid", "regular":
			return extract.Mid
		case "senior", "expert":
			return extract.Senior
		case "lead", "manager", "head":
			return extract.Lead
		}
	}
	return ""
}

// contract maps the salary's contract: B2B, an employment contract ("permanent") or a civil-law
// contract ("zlecenie").
func contract(t string) extract.EmploymentType {
	switch strings.ToLower(t) {
	case "b2b":
		return extract.B2B
	case "permanent":
		return extract.FullTime
	case "zlecenie", "dzielo", "contract":
		return extract.Contract
	}
	return ""
}

var periods = map[string]string{"hour": extract.PerHour, "day": extract.PerDay, "month": extract.PerMonth, "year": extract.PerYear}

// mapped is the salary in minor units with its currency and period, and a short text
// ("150–220 PLN/hour, b2b").
func (s salary) mapped() (*extract.Salary, string) {
	period := periods[strings.ToLower(s.Period)]
	lo, hi := whole(s.From), whole(s.To)
	sal, ok := extract.SalaryFromAmounts(lo, hi, s.Currency, period)
	if !ok || period == "" {
		return nil, ""
	}
	text := strconv.FormatInt(lo, 10)
	if hi > 0 && hi != lo {
		text += "–" + strconv.FormatInt(hi, 10)
	}
	text += " " + sal.Currency + "/" + period
	if s.Type != "" {
		text += ", " + s.Type
	}
	return &sal, text
}

func whole(n json.Number) int64 {
	v, err := strconv.ParseInt(strings.SplitN(n.String(), ".", 2)[0], 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

// detailFields is what a job page adds: the description and the full requirement lists.
type detailFields struct {
	Description  string
	Requirements string
	DailyTasks   []string
	Musts, Nices []string
}

func (d detailFields) apply(r *sources.RawPosting) {
	var parts []string
	if r.Description != "" {
		parts = append(parts, "<p>"+r.Description+"</p>")
	}
	for _, s := range []string{d.Description, d.Requirements} {
		if strings.TrimSpace(s) != "" {
			parts = append(parts, s)
		}
	}
	if len(d.DailyTasks) > 0 {
		parts = append(parts, "<ul><li>"+strings.Join(d.DailyTasks, "</li><li>")+"</li></ul>")
	}
	r.Description, r.DescriptionHTML = strings.Join(parts, "\n"), true
	r.Tags = append(append(r.Tags, d.Musts...), d.Nices...)
}

func (a *Adapter) detail(ctx context.Context, req sources.Request, p posting) (detailFields, error) {
	res, err := req.HTTP.Get(ctx, a.base+"/"+Region+"/job/"+p.URL, sources.WithHeader("Accept", "text/html"))
	if err != nil {
		return detailFields{}, err
	}
	return parseDetail(res.Body)
}

type jobState struct {
	Details struct {
		Description string `json:"description"`
	} `json:"details"`
	Requirements struct {
		Musts []struct {
			Value string `json:"value"`
		} `json:"musts"`
		Nices []struct {
			Value string `json:"value"`
		} `json:"nices"`
		Description string `json:"description"`
	} `json:"requirements"`
	Specs struct {
		DailyTasks []string `json:"dailyTasks"`
	} `json:"specs"`
}

// parseDetail reads the job page's state entry for the posting (key /posting/<id>...).
func parseDetail(page []byte) (detailFields, error) {
	st, err := state(page)
	if err != nil {
		return detailFields{}, err
	}
	for k, v := range st {
		if !strings.HasPrefix(k, "/posting/") {
			continue
		}
		var j jobState
		if err := json.Unmarshal(v, &j); err != nil {
			return detailFields{}, sources.Failed("parse", err)
		}
		d := detailFields{Description: j.Details.Description, Requirements: j.Requirements.Description, DailyTasks: j.Specs.DailyTasks}
		for _, m := range j.Requirements.Musts {
			d.Musts = append(d.Musts, m.Value)
		}
		for _, n := range j.Requirements.Nices {
			d.Nices = append(d.Nices, n.Value)
		}
		return d, nil
	}
	return detailFields{}, sources.Failed("parse", errors.New("no posting in the job page state"))
}
