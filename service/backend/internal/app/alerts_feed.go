package app

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	identitydomain "github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/feed"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
)

// ListingsConfig maps configuration keys under `Listings:` into listings.Config.
func ListingsConfig(cfg config.Config) listings.Config {
	return listings.Config{
		SchedulerEnabled:  cfg.Listings.SchedulerEnabled,
		Tick:              time.Duration(cfg.Listings.TickSeconds) * time.Second,
		MaxConcurrentRuns: cfg.Listings.MaxConcurrentRuns,
		Lease:             time.Duration(cfg.Listings.LeaseMinutes) * time.Minute,
		HomeCountry:       cfg.Listings.HomeCountry,
		SearchTerms:       cfg.Listings.Search.Terms,
		UserAgent:         cfg.Listings.UserAgent,
		LinkedInFetch:     cfg.Listings.Sources.LinkedIn.Fetch,
		RetentionDays:     cfg.Listings.RetentionDays,
	}
}

// AlertsOwner supplies the bootstrapped identity owner ID to the alerts module.
func AlertsOwner(owner identitydomain.Owner) *alerts.Owner {
	return &alerts.Owner{ID: owner.ID.String()}
}

// AlertsConfig turns the alerts section of the config files into alerts.Config.
func AlertsConfig(cfg config.Config) alerts.Config {
	c := cfg.Alerts
	f := filter.Defaults()
	if c.Filter.MinSkillOverlap != 0 || len(c.Filter.WorkModes) > 0 {
		f = filter.Filter{
			Skills: canonicalSkills(c.Filter.Skills), MinSkillOverlap: c.Filter.MinSkillOverlap,
			Exclusions: c.Filter.Exclusions, AllowedLanguages: c.Filter.AllowedLanguages,
			Seniorities: c.Filter.Seniorities, WorkModes: c.Filter.WorkModes, RemoteCountries: c.Filter.RemoteCountries,
		}
		for _, a := range c.Filter.Areas {
			f.Areas = append(f.Areas, filter.Area{Label: a.Label, City: a.City, Country: a.Country, RadiusKm: a.RadiusKm})
		}
	}
	return alerts.Config{
		SecretsDir:        cfg.UserSecretsDir,
		MatchInterval:     time.Duration(c.MatchIntervalSeconds) * time.Second,
		MessagesPerMinute: c.MessagesPerMinute,
		Filter:            f,
		FilterKey:         "Alerts.Filter",
	}
}

// FeedContract adapts the listings module's feed contract onto the alerts module's listing.Reader.
func FeedContract(f *listings.Feed) alerts.FeedReader {
	return feedAdapter{feed: f}
}

type feedAdapter struct {
	feed *listings.Feed
}

var _ listing.Reader = feedAdapter{}

func (a feedAdapter) DiscoveredAfter(ctx context.Context, cursor string, limit int) (listing.Page, error) {
	page, err := a.feed.DiscoveredAfter(ctx, cursor, limit)
	if errors.Is(err, feed.ErrBadCursor) {
		return listing.Page{}, listing.ErrBadCursor
	}
	if err != nil {
		return listing.Page{}, err
	}
	out := listing.Page{Cursor: page.Cursor, Listings: make([]listing.Listing, 0, len(page.Items))}
	for _, it := range page.Items {
		l := listing.Listing{
			ID: it.ID, Title: it.Title, Company: it.Company, WorkMode: it.WorkMode, Countries: it.Countries,
			RemoteScope: it.RemoteScope, Tech: it.Tech, RequiredLanguages: it.RequiredLanguages,
			Seniority: it.Seniority, EmploymentType: it.EmploymentType,
			PostedAt: it.PostedAt, PostedAtEstimated: it.PostedAtEstimated, DiscoveredAt: it.DiscoveredAt, Seed: it.Seed,
		}
		for _, s := range it.Sources {
			l.Sources = append(l.Sources, listing.Source{Key: s.Key, Name: s.Name, URL: s.URL})
		}
		for _, c := range it.Cities {
			l.Cities = append(l.Cities, listing.Place{Name: c.Name, Country: c.Country, Point: c.Point})
		}
		if s := it.Salary; s != nil {
			l.Salary = &listing.Salary{Min: s.Min, Max: s.Max, Currency: s.Currency, Period: s.Period}
		}
		out.Listings = append(out.Listings, l)
	}
	return out, nil
}

func (a feedAdapter) SearchProfile(ctx context.Context) ([]listing.Term, error) {
	terms, err := a.feed.SearchProfile(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]listing.Term, 0, len(terms))
	for _, t := range terms {
		term := listing.Term{Term: t.Term, Kind: t.Kind}
		if t.Kind == listing.KindSkill {
			if name, ok := extract.SkillName(t.Term); ok {
				term.Skill = name
			}
		}
		out = append(out, term)
	}
	return out, nil
}

func (a feedAdapter) AvailableSkills() []string {
	techs := extract.Technologies()
	out := make([]string, 0, len(techs))
	for _, t := range techs {
		out = append(out, t.Name)
	}
	return out
}

func (a feedAdapter) CanonicalSkill(term string) (string, bool) {
	return extract.SkillName(term)
}

func canonicalSkills(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if name, ok := extract.SkillName(s); ok {
			out = append(out, name)
		} else {
			out = append(out, s)
		}
	}
	return out
}
