// Package notice is the alerts module's notification types: alerts.listing_matched (D-12), the
// snapshot of a matched listing that the inbox shows and the Discord sender formats, and
// alerts.digest (A-18 item 5), the day's matches in one notification. The snapshot or the digest
// is the notification's Data; its JSON shape only grows (the previous release reads it).
package notice

import (
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
)

// Type is the notification type of a match; Channel the external channel it goes to by default.
// DigestType is the daily digest's, off on Discord until the user chooses a digest.
const (
	Type       = "alerts.listing_matched"
	DigestType = "alerts.digest"
	Channel    = "discord"
)

// Types are the alerts module's notification types for the base's notifications module.
func Types() []notifications.Type {
	return []notifications.Type{
		{Name: Type, DefaultChannels: []string{Channel}},
		{Name: DigestType},
	}
}

// Preferences are the Discord switches per type for a delivery mode (D-29): instant, the match
// on and the digest off; digest, the match off and the digest on; both, both on.
func Preferences(d filter.Delivery) map[string]bool {
	return map[string]bool{Type: d.Instant(), DigestType: d.Digest()}
}

// City is a city of the listing.
type City struct {
	Name    string `json:"name"`
	Country string `json:"country,omitempty"`
}

// Source is one source showing the listing.
type Source struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Salary is a pay range in the currency's minor unit.
type Salary struct {
	Min      *int64 `json:"min,omitempty"`
	Max      *int64 `json:"max,omitempty"`
	Currency string `json:"currency"`
	Period   string `json:"period"`
}

// Snapshot is the listing as it was when it matched.
type Snapshot struct {
	ListingID         uuid.UUID `json:"listing_id"`
	Title             string    `json:"title"`
	Company           string    `json:"company"`
	WorkMode          string    `json:"work_mode"`
	Cities            []City    `json:"cities"`
	Countries         []string  `json:"countries"`
	RemoteScope       geo.Scope `json:"remote_scope"`
	LocationUnclear   bool      `json:"location_unclear"`
	Area              string    `json:"area,omitempty"`
	Tech              []string  `json:"tech"`
	RequiredLanguages []string  `json:"required_languages,omitempty"`
	Seniority         string    `json:"seniority"`
	Salary            *Salary   `json:"salary,omitempty"`
	PostedAt          time.Time `json:"posted_at"`
	PostedAtEstimated bool      `json:"posted_at_estimated"`
	DiscoveredAt      time.Time `json:"discovered_at"`
	Sources           []Source  `json:"sources"`
	MatchedBy         string    `json:"matched_by"`
}

// New takes the snapshot of a matched listing.
func New(l listing.Listing, r filter.Result) Snapshot {
	s := Snapshot{
		ListingID: l.ID, Title: l.Title, Company: l.Company, WorkMode: l.WorkMode, Cities: []City{},
		Countries: append([]string{}, l.Countries...), RemoteScope: l.RemoteScope, LocationUnclear: r.LocationUnclear,
		Area: r.Area, Tech: append([]string{}, l.Tech...), RequiredLanguages: append([]string{}, l.RequiredLanguages...),
		Seniority: l.Seniority, PostedAt: l.PostedAt.UTC(),
		PostedAtEstimated: l.PostedAtEstimated, DiscoveredAt: l.DiscoveredAt.UTC(), Sources: []Source{},
		MatchedBy: string(r.Reason),
	}
	for _, c := range l.Cities {
		s.Cities = append(s.Cities, City{Name: c.Name, Country: c.Country})
	}
	for _, src := range l.Sources {
		s.Sources = append(s.Sources, Source{Key: src.Key, Name: src.Name, URL: src.URL})
	}
	if l.Salary != nil {
		s.Salary = &Salary{Min: l.Salary.Min, Max: l.Salary.Max, Currency: l.Salary.Currency, Period: l.Salary.Period}
	}
	return s
}

// Link is the app's own address of a listing: the Discover page with its detail open.
func Link(id uuid.UUID) string { return "/discover?listing=" + id.String() }

// Notification is the inbox notification of a matched listing for the user. The dedupe key is the
// listing's id, so a listing is notified once however often matching runs (A-04, D-20).
func Notification(userID string, s Snapshot) notifications.Notification {
	return notifications.Notification{
		UserID: userID, Type: Type, Title: s.Title, Body: s.Company, Link: Link(s.ListingID), Data: s,
		DedupeKey: s.ListingID.String(),
	}
}

// Digest is the data of a digest notification: the matches of one period, oldest first.
type Digest struct {
	// Day is the local day of the digest's scheduled time ("2006-01-02"); empty for a test.
	Day   string    `json:"day"`
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	// Listings are the snapshots as they were when each matched.
	Listings []Snapshot `json:"listings"`
	Test     bool       `json:"test,omitempty"`
}

// DigestLink is where a digest leads in the app: the Alerts page with its inbox.
const DigestLink = "/alerts"

// DigestNotification is the inbox notification of the day's digest. The dedupe key is the local
// day, so a day has one digest however often the job runs.
func DigestNotification(userID, title string, d Digest) notifications.Notification {
	return notifications.Notification{
		UserID: userID, Type: DigestType, Title: title, Link: DigestLink, Data: d, DedupeKey: "digest:" + d.Day,
	}
}
