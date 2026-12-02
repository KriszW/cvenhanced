// Package workingnomads is the adapter of Working Nomads (https://www.workingnomads.com), read
// through the public JSON feed its job pages link to (https://www.workingnomads.com/api/exposed_jobs/,
// D-24): the jobs the site exposes, newest first, one request, no paging and no filter. Every job
// there is remote; its location names where the job may be worked from. The feed publishes no
// rate rules, so the source runs on the default interval (D-13) and links every job back to its
// Working Nomads page. Only the development categories are kept.
package workingnomads

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Key is the source's stable id.
const Key = "workingnomads"

// DefaultURL is the feed.
const DefaultURL = "https://www.workingnomads.com/api/exposed_jobs/"

// Adapter reads Working Nomads.
type Adapter struct {
	url string
}

// New returns the adapter on the real feed.
func New() sources.Adapter { return Adapter{url: DefaultURL} }

// NewWithURL returns the adapter on another endpoint (tests).
func NewWithURL(url string) sources.Adapter { return Adapter{url: url} }

// Info describes the source.
func (Adapter) Info() sources.Info {
	return sources.Info{
		Key:     Key,
		Name:    "Working Nomads",
		HomeURL: "https://www.workingnomads.com",
		// No published request rate; the feed holds a few dozen jobs of the last weeks (D-13).
		DefaultInterval: 30 * time.Minute,
		MinInterval:     30 * time.Minute,
		Attribution:     "Jobs from Working Nomads' public jobs feed: every job links back to its Working Nomads page.",
		Robots:          sources.DocumentedAPI,
	}
}

type job struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
	CompanyName string `json:"company_name"`
	Category    string `json:"category_name"`
	Tags        string `json:"tags"`
	Location    string `json:"location"`
	PubDate     string `json:"pub_date"`
}

// Fetch reads the feed once and keeps the development jobs. The feed is short and not paged, so
// every development job is returned and the pipeline's 72-hour rule drops the old ones.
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
		if err := json.Unmarshal(item, &j); err != nil {
			out.Failures = append(out.Failures, sources.ParseFailure{Reason: "not a job object"})
			continue
		}
		if !development(j.Category) {
			continue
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

// development reports whether a category holds software jobs ("Development"; the site also has
// Sales, Marketing, Design, Administration, ...).
func development(category string) bool {
	c := strings.ToLower(category)
	for _, k := range []string{"develop", "devops", "sysadmin", "system admin", "engineering", "programming"} {
		if strings.Contains(c, k) {
			return true
		}
	}
	return false
}

func posting(j job) (sources.RawPosting, string) {
	p := sources.RawPosting{
		ExternalID:      externalID(j.URL),
		URL:             strings.TrimSpace(j.URL),
		Title:           strings.TrimSpace(j.Title),
		Company:         strings.TrimSpace(j.CompanyName),
		WorkMode:        extract.Remote,
		RemoteText:      remoteText(j.Location),
		Description:     j.Description,
		DescriptionHTML: true,
	}
	for _, t := range strings.Split(j.Tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			p.Tags = append(p.Tags, t)
		}
	}
	if p.ExternalID == "" || p.Title == "" {
		return p, "missing id, title or url"
	}
	if t, ok := extract.ParseTime(j.PubDate); ok {
		p.PostedAt = &t
	}
	return p, ""
}

// externalID is the job's number in its URL (https://www.workingnomads.com/job/go/2054343/).
func externalID(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	id := parts[len(parts)-1]
	for _, r := range id {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return id
}

// remoteText is the location as written, without the parentheses around a time-zone spread
// ("Time zone: CET (+/- 3 hours)" reads as CET ±3 h).
func remoteText(location string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("(", " ", ")", " ").Replace(location)), " ")
}
