// Package views turns the alerts module's data into its API shapes, and holds the inbox cursor.
package views

import (
	"encoding/base64"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/lang"
	"github.com/google/uuid"
)

// Filter is the filter as the API shows it, with the search profile's terms and available picker
// options.
func Filter(f filter.Filter, updatedAt time.Time, terms []listing.Term, availableSkills []string) api.AlertFilter {
	out := api.AlertFilter{
		Skills: nonNil(f.Skills), MinSkillOverlap: clampInt32(f.MinSkillOverlap), Exclusions: nonNil(f.Exclusions),
		AllowedLanguages: nonNil(f.AllowedLanguages), AvailableSkills: nonNil(availableSkills),
		AvailableLanguages: lang.Codes(), Seniorities: []api.AlertSeniority{},
		WorkModes: []api.AlertWorkMode{}, Areas: []api.AlertArea{}, RemoteCountries: nonNil(f.RemoteCountries),
		SearchTerms: []api.SearchTerm{}, UpdatedAt: updatedAt,
		Discord: api.AlertDiscordDelivery{Mode: api.AlertDeliveryMode(f.Delivery.Mode), DigestTime: f.Delivery.DigestTime,
			TimeZone: f.Delivery.TimeZone},
	}
	for _, s := range f.Seniorities {
		out.Seniorities = append(out.Seniorities, api.AlertSeniority(s))
	}
	for _, m := range f.WorkModes {
		out.WorkModes = append(out.WorkModes, api.AlertWorkMode(m))
	}
	for _, a := range f.Areas {
		out.Areas = append(out.Areas, api.AlertArea{Label: a.Label, City: a.City, Country: a.Country, RadiusKm: clampInt32(a.RadiusKm)})
	}
	for _, t := range terms {
		out.SearchTerms = append(out.SearchTerms, api.SearchTerm{Term: t.Term, Kind: api.SearchTermKind(t.Kind)})
	}
	return out
}

// FilterInput is the filter of an update body (not yet normalized).
func FilterInput(u api.AlertFilterUpdate) filter.Filter {
	f := filter.Filter{MinSkillOverlap: int(u.MinSkillOverlap), Exclusions: u.Exclusions, RemoteCountries: u.RemoteCountries}
	if u.Skills != nil {
		f.Skills = *u.Skills
	}
	if u.AllowedLanguages != nil {
		f.AllowedLanguages = *u.AllowedLanguages
	}
	for _, s := range u.Seniorities {
		f.Seniorities = append(f.Seniorities, string(s))
	}
	for _, m := range u.WorkModes {
		f.WorkModes = append(f.WorkModes, string(m))
	}
	for _, a := range u.Areas {
		f.Areas = append(f.Areas, filter.Area{Label: a.Label, City: a.City, Country: a.Country, RadiusKm: int(a.RadiusKm)})
	}
	if d := u.Discord; d != nil {
		f.Delivery = filter.Delivery{Mode: string(d.Mode), DigestTime: d.DigestTime, TimeZone: d.TimeZone}
	}
	return f
}

// Problem is the API error of a filter problem.
func Problem(p *filter.Problem) error {
	switch p.Kind {
	case "unknown_city":
		return apierrors.AlertAreaCityUnknown.WithDetails(map[string]any{"field": p.Field})
	case "unknown_country":
		return apierrors.AlertCountryUnknown.WithDetails(map[string]any{"field": p.Field})
	case "unknown_language":
		return apierrors.AlertLanguageUnknown.WithDetails(map[string]any{"field": p.Field})
	case "unknown_time_zone":
		return apierrors.AlertTimeZoneUnknown.WithDetails(map[string]any{"field": p.Field})
	case "too_long":
		return apierrors.Validation(apierrors.FieldError{Location: "body", Field: p.Field, Reason: "an entry is too long"})
	case "too_many":
		return apierrors.Validation(apierrors.FieldError{Location: "body", Field: p.Field, Reason: "too many entries"})
	case "too_few":
		return apierrors.Validation(apierrors.FieldError{Location: "body", Field: p.Field, Reason: "at least one entry is needed"})
	case "out_of_range":
		return apierrors.Validation(apierrors.FieldError{Location: "body", Field: p.Field, Reason: "out of range"})
	}
	return apierrors.Validation(apierrors.FieldError{Location: "body", Field: p.Field, Reason: "not an allowed value"})
}

// Listing is a notification's snapshot as the API shows it.
func Listing(s notice.Snapshot) api.AlertListing {
	out := api.AlertListing{
		ListingId: s.ListingID, Title: s.Title, Company: s.Company, WorkMode: api.DiscoverWorkMode(orUnknown(s.WorkMode)),
		Cities: []api.AlertListingCity{}, Countries: nonNil(s.Countries), RemoteScope: scope(s.RemoteScope),
		LocationUnclear: s.LocationUnclear, Tech: nonNil(s.Tech), RequiredLanguages: nonNil(s.RequiredLanguages),
		Seniority: api.DiscoverSeniority(orUnknown(s.Seniority)),
		PostedAt:  s.PostedAt, PostedAtEstimated: s.PostedAtEstimated, DiscoveredAt: s.DiscoveredAt,
		Sources: []api.DiscoverListingSource{}, MatchedBy: api.AlertMatchReason(s.MatchedBy),
	}
	if s.Area != "" {
		area := s.Area
		out.Area = &area
	}
	for _, c := range s.Cities {
		city := api.AlertListingCity{Name: c.Name}
		if c.Country != "" {
			country := c.Country
			city.Country = &country
		}
		out.Cities = append(out.Cities, city)
	}
	for _, src := range s.Sources {
		out.Sources = append(out.Sources, api.DiscoverListingSource{Key: src.Key, Name: src.Name, Url: src.URL})
	}
	if s.Salary != nil {
		out.Salary = &api.DiscoverSalary{Min: s.Salary.Min, Max: s.Salary.Max, Currency: s.Salary.Currency, Period: api.DiscoverSalaryPeriod(s.Salary.Period)}
	}
	return out
}

// Deliveries are a notification's outbox rows as the API shows them.
func Deliveries(rows []store.Delivery) []api.AlertDelivery {
	out := make([]api.AlertDelivery, 0, len(rows))
	for _, d := range rows {
		item := api.AlertDelivery{Channel: d.Channel, Status: api.AlertDeliveryState(d.Status), Attempts: d.Attempts, FinishedAt: d.FinishedAt}
		if d.LastError != "" {
			code := d.LastError
			item.LastError = &code
		}
		out = append(out, item)
	}
	return out
}

func scope(s geo.Scope) api.DiscoverRemoteScope {
	kind := s.Kind
	if kind == "" {
		kind = geo.ScopeUnknown
	}
	out := api.DiscoverRemoteScope{Kind: api.DiscoverRemoteScopeKind(kind), Regions: nonNil(s.Regions), Countries: nonNil(s.Countries)}
	if s.Text != "" {
		text := s.Text
		out.Text = &text
	}
	if s.Timezone != nil {
		out.Timezone = &api.DiscoverTimezoneRange{FromMinutes: clampInt32(s.Timezone.FromMinutes), ToMinutes: clampInt32(s.Timezone.ToMinutes)}
	}
	return out
}

func clampInt32(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func nonNil(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// The inbox cursor is opaque to clients (keyset pagination): "i1:" and the last item's id, base64url.
const cursorPrefix = "i1:"

// ErrBadCursor indicates the token is not a cursor of the inbox.
var ErrBadCursor = errors.New("unreadable cursor")

// EncodeCursor encodes the place after id.
func EncodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(cursorPrefix + id.String()))
}

// DecodeCursor reads a cursor of EncodeCursor.
func DecodeCursor(s string) (uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return uuid.Nil, ErrBadCursor
	}
	body, ok := strings.CutPrefix(string(raw), cursorPrefix)
	if !ok {
		return uuid.Nil, ErrBadCursor
	}
	id, err := uuid.Parse(body)
	if err != nil {
		return uuid.Nil, ErrBadCursor
	}
	return id, nil
}

// BadCursor is the validation error of an unreadable `before`.
func BadCursor() error {
	return apierrors.Validation(apierrors.FieldError{Location: "query", Field: "before", Reason: "not a cursor from this list"})
}
