// Package weworkremotely is the adapter of We Work Remotely (https://weworkremotely.com), read
// through its public RSS feeds (https://weworkremotely.com/remote-job-rss-feed, D-24): "Anyone can
// use the feed, all we ask is that you attribute the links back to We Work Remotely." Every job
// there is remote. One run reads the programming categories' feeds (back-end, full-stack,
// front-end, devops), one request each; the feeds declare a time to live of 60 minutes, so the
// source runs at most hourly. Each item carries its publication date, "Company: Title" as its
// title, the region and the countries it is open to, the job type and, sometimes, skills.
package weworkremotely

import (
	"context"
	"encoding/xml"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Key is the source's stable id.
const Key = "weworkremotely"

// DefaultFeeds are the programming categories' feeds.
var DefaultFeeds = []string{
	"https://weworkremotely.com/categories/remote-back-end-programming-jobs.rss",
	"https://weworkremotely.com/categories/remote-full-stack-programming-jobs.rss",
	"https://weworkremotely.com/categories/remote-front-end-programming-jobs.rss",
	"https://weworkremotely.com/categories/remote-devops-sysadmin-jobs.rss",
}

// Adapter reads We Work Remotely.
type Adapter struct {
	feeds []string
}

// New returns the adapter on the real feeds.
func New() sources.Adapter { return Adapter{feeds: DefaultFeeds} }

// NewWithFeeds returns the adapter on other feeds (tests).
func NewWithFeeds(feeds ...string) sources.Adapter { return Adapter{feeds: feeds} }

// Info describes the source.
func (Adapter) Info() sources.Info {
	return sources.Info{
		Key:     Key,
		Name:    "We Work Remotely",
		HomeURL: "https://weworkremotely.com",
		// The feeds declare <ttl>60</ttl>: reading them more often gains nothing.
		DefaultInterval: time.Hour,
		MinInterval:     time.Hour,
		Attribution:     "Jobs from We Work Remotely's public RSS feeds: every job links back to its We Work Remotely page (We Work Remotely RSS terms).",
		Robots:          sources.DocumentedAPI,
	}
}

type feed struct {
	XMLName xml.Name `xml:"rss"`
	Channel *struct {
		Items []item `xml:"item"`
	} `xml:"channel"`
}

type item struct {
	Title       string `xml:"title"`
	Region      string `xml:"region"`
	Country     string `xml:"country"`
	Skills      string `xml:"skills"`
	Type        string `xml:"type"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
	GUID        string `xml:"guid"`
	Link        string `xml:"link"`
}

// Fetch reads every feed once; a job listed twice (in several categories, or once per country
// it is open to) is returned once, with the countries of every copy. A feed that fails ends the
// run with what the earlier feeds gave. The feeds are short and not paged, so every item is
// returned and the pipeline's 72-hour rule drops the old ones.
func (a Adapter) Fetch(ctx context.Context, req sources.Request) (sources.Result, error) {
	var out sources.Result
	seen := map[string]int{}
	for _, u := range a.feeds {
		res, err := req.HTTP.Get(ctx, u, sources.WithHeader("Accept", "application/rss+xml, application/xml;q=0.9"))
		if err != nil {
			return out, err
		}
		var f feed
		if err := xml.Unmarshal(res.Body, &f); err != nil {
			return out, sources.Failed("parse", err)
		}
		if f.Channel == nil {
			return out, sources.Failed("parse", errors.New("no channel in the feed"))
		}
		for _, it := range f.Channel.Items {
			p, reason := posting(it)
			if reason != "" {
				out.Failures = append(out.Failures, sources.ParseFailure{ExternalID: p.ExternalID, Reason: reason})
				continue
			}
			if i, dup := seen[p.ExternalID]; dup {
				first := &out.Postings[i]
				if p.RemoteText != "" && !strings.Contains(first.RemoteText, p.RemoteText) {
					first.RemoteText += ", " + p.RemoteText
				}
				continue
			}
			seen[p.ExternalID] = len(out.Postings)
			out.Postings = append(out.Postings, p)
		}
	}
	return out, nil
}

func posting(it item) (sources.RawPosting, string) {
	link := strings.TrimSpace(it.Link)
	if link == "" {
		link = strings.TrimSpace(it.GUID)
	}
	p := sources.RawPosting{
		ExternalID:      externalID(link),
		URL:             link,
		WorkMode:        extract.Remote,
		RemoteText:      remoteText(it.Region, it.Country),
		Tags:            list(it.Skills),
		Description:     it.Description,
		DescriptionHTML: true,
		EmploymentType:  extract.ParseEmploymentType(it.Type),
	}
	p.Company, p.Title = splitTitle(it.Title)
	if p.ExternalID == "" || p.Title == "" {
		return p, "missing link or title"
	}
	if t, ok := parseDate(it.PubDate); ok {
		p.PostedAt = &t
	}
	return p, ""
}

// externalID is the job's slug: the last segment of its link
// (https://weworkremotely.com/remote-jobs/<slug>).
func externalID(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return ""
	}
	path := strings.Trim(u.Path, "/")
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		path = path[i+1:]
	}
	return path
}

// splitTitle reads "Company: Title".
func splitTitle(s string) (company, title string) {
	s = strings.TrimSpace(s)
	if c, t, ok := strings.Cut(s, ": "); ok && strings.TrimSpace(t) != "" {
		return strings.TrimSpace(c), strings.TrimSpace(t)
	}
	return "", s
}

// remoteText is where the job may be worked from: the countries when the item lists them
// ("<flag> Poland, <flag> Canada, and <flag> United States of America"), otherwise the region
// ("Anywhere in the World", "USA Only").
func remoteText(region, countries string) string {
	if names := list(countries); len(names) > 0 {
		return strings.Join(names, ", ")
	}
	return strings.TrimSpace(region)
}

// list splits the feed's English lists ("a, b, and c") and drops flag emoji.
func list(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(strings.Map(func(r rune) rune {
			if r >= 0x1F1E6 && r <= 0x1F1FF { // regional indicator symbols: flags
				return -1
			}
			return r
		}, part))
		part = strings.TrimSpace(strings.TrimPrefix(part, "and "))
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC1123Z, time.RFC1123} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return extract.ParseTime(s)
}
