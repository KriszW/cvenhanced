package views_test

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
)

func TestTimeCursor(t *testing.T) {
	at := time.Date(2026, 11, 28, 9, 30, 0, 123456000, time.UTC)
	gotT, gotID, err := views.DecodeTimeCursor(views.EncodeTimeCursor(at, "abc"))
	if err != nil || !gotT.Equal(at) || gotID != "abc" {
		t.Errorf("round trip: %v %q %v", gotT, gotID, err)
	}
	b64 := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for name, c := range map[string]string{
		"not base64": "***", "no prefix": b64(`["2026-11-28T09:30:00Z","x"]`), "other version": b64(`v2:["2026-11-28T09:30:00Z","x"]`),
		"one part": b64(`v1:["2026-11-28T09:30:00Z"]`), "bad time": b64(`v1:["yesterday","x"]`), "not json": b64("v1:x"),
	} {
		if _, _, err := views.DecodeTimeCursor(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestPageSizeAndHours(t *testing.T) {
	ptr := func(v int32) *int32 { return &v }
	for _, tt := range []struct {
		in   *int32
		want int
		ok   bool
	}{{nil, 50, true}, {ptr(1), 1, true}, {ptr(100), 100, true}, {ptr(0), 0, false}, {ptr(101), 0, false}} {
		got, err := views.PageSize(tt.in)
		if got != tt.want || (err == nil) != tt.ok {
			t.Errorf("PageSize(%v) = %d, %v", tt.in, got, err)
		}
	}
	for _, tt := range []struct {
		in   *int32
		want int
		ok   bool
	}{{nil, 72, true}, {ptr(720), 720, true}, {ptr(721), 0, false}, {ptr(0), 0, false}} {
		got, err := views.Hours(tt.in)
		if got != tt.want || (err == nil) != tt.ok {
			t.Errorf("Hours(%v) = %d, %v", tt.in, got, err)
		}
	}
}

func TestListingView(t *testing.T) {
	min := int64(6_000_000)
	l := store.Listing{ID: uuid.Must(uuid.NewV7()), Postings: []store.PostingRef{{Source: "remoteok", URL: "https://r/1"}, {Source: "gone", URL: "https://g/1"}},
		ListingFields: store.ListingFields{Title: "T", WorkMode: extract.Remote, Cities: []extract.Place{{Name: "Vienna", Country: "AT",
			Point: &geo.Point{Lat: 48.2, Lon: 16.37}}}, RemoteScope: geo.Scope{Kind: geo.ScopeTimezones, Text: "CET",
			Timezone: &geo.TimezoneRange{FromMinutes: 0, ToMinutes: 120}}, Salary: &extract.Salary{Min: &min, Currency: "EUR", Period: "year"}}}
	cat := views.NewCatalog(nil)
	v := views.Listing(l, cat)
	if v.Countries == nil || v.Tech == nil || v.RemoteScope.Regions == nil || v.RemoteScope.Countries == nil {
		t.Error("empty lists must be [] in JSON, not null")
	}
	if v.RemoteScope.Timezone == nil || v.RemoteScope.Timezone.ToMinutes != 120 || *v.RemoteScope.Text != "CET" ||
		*v.Cities[0].Lat != 48.2 || *v.Salary.Min != min || v.Sources[1].Name != "gone" {
		t.Errorf("view %+v", v)
	}
}
