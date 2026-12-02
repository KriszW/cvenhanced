// Package views turns the store's rows into the API's shapes, for every slice of the module that
// answers with listings, sources or runs, and holds the list cursor format.
package views

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

// Catalog is the registered sources, in display order.
type Catalog struct {
	infos     []sources.Info
	byKey     map[string]sources.Info
	searchers map[string]sources.Searcher
}

// NewCatalog builds the catalog of the adapters.
func NewCatalog(adapters []sources.Adapter) Catalog {
	c := Catalog{byKey: map[string]sources.Info{}, searchers: map[string]sources.Searcher{}}
	for _, a := range adapters {
		info := a.Info()
		c.infos = append(c.infos, info)
		c.byKey[info.Key] = info
		if s, ok := a.(sources.Searcher); ok {
			c.searchers[info.Key] = s
		}
	}
	return c
}

// SearchPlan says how many of the profile's terms one run of the source searches; false for a
// source that does not search by the profile.
func (c Catalog) SearchPlan(key string, p sources.Profile) (sources.SearchPlan, bool) {
	s, ok := c.searchers[key]
	if !ok {
		return sources.SearchPlan{}, false
	}
	return s.SearchPlan(p), true
}

// Infos returns every source's info, in display order.
func (c Catalog) Infos() []sources.Info { return append([]sources.Info(nil), c.infos...) }

// Info returns a source's info.
func (c Catalog) Info(key string) (sources.Info, bool) {
	i, ok := c.byKey[key]
	return i, ok
}

// Name is a source's display name (its key when it is not registered any more).
func (c Catalog) Name(key string) string {
	if i, ok := c.byKey[key]; ok {
		return i.Name
	}
	return key
}

// Listing is a discovered listing as the list returns it.
func Listing(l store.Listing, cat Catalog) api.DiscoverListing {
	f := l.ListingFields
	out := api.DiscoverListing{
		Id:                l.ID,
		Title:             f.Title,
		Company:           f.Company,
		WorkMode:          api.DiscoverWorkMode(f.WorkMode),
		Location:          f.LocationText,
		Cities:            make([]api.DiscoverCity, 0, len(f.Cities)),
		Countries:         nonNil(f.Countries),
		RemoteScope:       api.DiscoverRemoteScope{Kind: api.DiscoverRemoteScopeKind(f.RemoteScope.Kind), Regions: nonNil(f.RemoteScope.Regions), Countries: nonNil(f.RemoteScope.Countries)},
		Tech:              nonNil(f.Tech),
		RequiredLanguages: nonNil(f.RequiredLanguages),
		Seniority:         api.DiscoverSeniority(f.Seniority),
		EmploymentType:    api.DiscoverEmploymentType(f.EmploymentType),
		PostedAt:          f.PostedAt.UTC(),
		PostedAtEstimated: f.PostedAtEstimated,
		DiscoveredAt:      l.DiscoveredAt.UTC(),
		Sources:           make([]api.DiscoverListingSource, 0, len(l.Postings)),
		State:             api.DiscoverListingState(l.Mark.State),
		Seen:              l.Mark.Seen,
	}
	if out.State == "" {
		out.State = api.DiscoverListingStateNone
	}
	if l.Mark.Note != "" {
		note := l.Mark.Note
		out.Note = &note
	}
	if l.Mark.SetAt != nil {
		t := l.Mark.SetAt.UTC()
		out.StateSetAt = &t
	}
	if out.RemoteScope.Kind == "" {
		out.RemoteScope.Kind = api.DiscoverRemoteScopeKindUnknown
	}
	if f.RemoteScope.Text != "" {
		text := f.RemoteScope.Text
		out.RemoteScope.Text = &text
	}
	if tz := f.RemoteScope.Timezone; tz != nil {
		out.RemoteScope.Timezone = &api.DiscoverTimezoneRange{FromMinutes: int32(tz.FromMinutes), ToMinutes: int32(tz.ToMinutes)} //nolint:gosec // minutes of a day
	}
	for _, c := range f.Cities {
		city := api.DiscoverCity{Name: c.Name}
		if c.Country != "" {
			country := c.Country
			city.Country = &country
		}
		if c.Point != nil {
			lat, lon := c.Point.Lat, c.Point.Lon
			city.Lat, city.Lon = &lat, &lon
		}
		out.Cities = append(out.Cities, city)
	}
	if s := f.Salary; s != nil {
		out.Salary = &api.DiscoverSalary{Min: s.Min, Max: s.Max, Currency: s.Currency, Period: api.DiscoverSalaryPeriod(s.Period)}
	}
	if f.SalaryText != "" {
		text := f.SalaryText
		out.SalaryText = &text
	}
	for _, p := range l.Postings {
		out.Sources = append(out.Sources, api.DiscoverListingSource{Key: p.Source, Name: cat.Name(p.Source), Url: p.URL})
	}
	return out
}

// ListingDetail is a discovered listing with its description.
func ListingDetail(l store.Listing, cat Catalog) api.DiscoverListingDetail {
	v := Listing(l, cat)
	return api.DiscoverListingDetail{
		Id: v.Id, Title: v.Title, Company: v.Company, WorkMode: v.WorkMode, Location: v.Location, Cities: v.Cities,
		Countries: v.Countries, RemoteScope: v.RemoteScope, Tech: v.Tech, RequiredLanguages: v.RequiredLanguages,
		Seniority:      v.Seniority,
		EmploymentType: v.EmploymentType, Salary: v.Salary, SalaryText: v.SalaryText, PostedAt: v.PostedAt,
		PostedAtEstimated: v.PostedAtEstimated, DiscoveredAt: v.DiscoveredAt, Sources: v.Sources,
		State: v.State, Note: v.Note, StateSetAt: v.StateSetAt, Seen: v.Seen,
		Description: l.Description,
	}
}

// Run is a stored run as the API shows it.
func Run(r store.Run) api.Run {
	c := r.Counts
	out := api.Run{
		Id:        r.ID,
		Trigger:   api.RunTrigger(r.Trigger),
		StartedAt: r.StartedAt.UTC(),
		Counts: api.RunCounts{Fetched: int32(c.Fetched), Kept: int32(c.Kept), TooOld: int32(c.TooOld), New: int32(c.New), //nolint:gosec // counts of one run
			Updated: int32(c.Updated), Merged: int32(c.Merged), ParseFailed: int32(c.ParseFailed)}, //nolint:gosec // counts of one run
		ErrorCode:  r.ErrorCode,
		DurationMs: r.DurationMS,
	}
	if r.FinishedAt != nil {
		t := r.FinishedAt.UTC()
		out.FinishedAt = &t
	}
	if r.Outcome != nil {
		o := api.RunOutcome(*r.Outcome)
		out.Outcome = &o
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Page sizes: the default and maximum stated in the contract.
const (
	DefaultLimit = 50
	MaxLimit     = 100
)

// PageSize checks a list's limit (the contract validator rejects most first).
func PageSize(limit *int32) (int, error) {
	if limit == nil {
		return DefaultLimit, nil
	}
	if *limit < 1 || *limit > MaxLimit {
		return 0, apierrors.Validation(apierrors.FieldError{Location: "query", Field: "limit",
			Reason: "must be between 1 and " + strconv.Itoa(MaxLimit)})
	}
	return int(*limit), nil
}

// Hours of the posting-time window: the default and maximum stated in the contract (D-19).
const (
	DefaultHours = 72
	MaxHours     = 720
)

// Hours checks posted_within_hours (the contract validator rejects most first).
func Hours(h *int32) (int, error) {
	if h == nil {
		return DefaultHours, nil
	}
	if *h < 1 || *h > MaxHours {
		return 0, apierrors.Validation(apierrors.FieldError{Location: "query", Field: "posted_within_hours",
			Reason: "must be between 1 and " + strconv.Itoa(MaxHours)})
	}
	return int(*h), nil
}

// BadCursor is the validation error of an unreadable `before`.
func BadCursor() error {
	return apierrors.Validation(apierrors.FieldError{Location: "query", Field: "before", Reason: "not a cursor from this list"})
}

// The list cursor is opaque to clients: the last item's place in the order as
// JSON behind a version prefix, base64url without padding.
const cursorPrefix = "v1:"

// ErrBadCursor indicates the cursor is not one this list made.
var ErrBadCursor = errors.New("unreadable cursor")

// EncodeTimeCursor encodes a (time, id) place.
func EncodeTimeCursor(t time.Time, id string) string {
	raw, _ := json.Marshal([]string{t.UTC().Format(time.RFC3339Nano), id})
	return base64.RawURLEncoding.EncodeToString(append([]byte(cursorPrefix), raw...))
}

// DecodeTimeCursor reads a (time, id) place.
func DecodeTimeCursor(s string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, "", ErrBadCursor
	}
	body, ok := strings.CutPrefix(string(raw), cursorPrefix)
	if !ok {
		return time.Time{}, "", ErrBadCursor
	}
	var parts []string
	if err := json.Unmarshal([]byte(body), &parts); err != nil || len(parts) != 2 {
		return time.Time{}, "", ErrBadCursor
	}
	t, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, "", ErrBadCursor
	}
	return t, parts[1], nil
}
