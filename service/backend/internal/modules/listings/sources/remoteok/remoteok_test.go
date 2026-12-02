package remoteok_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/remoteok"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

func TestFetchReadsTheRecordedAPI(t *testing.T) {
	srv, _ := sourcestest.Serve(t, map[string]string{"/api": "api.json"})
	a := remoteok.NewWithURL(srv.URL + "/api")
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Postings) != 7 || len(res.Failures) != 0 {
		t.Fatalf("%d postings, %d failures; want 7 and 0 (the terms element is skipped)", len(res.Postings), len(res.Failures))
	}
	first := res.Postings[0]
	if first.ExternalID == "" || first.Title != "Account Manager II" || first.Company == "" ||
		first.URL == "" || first.PostedAt == nil || first.WorkMode != extract.Remote || first.RemoteText != "US Only" ||
		!first.DescriptionHTML || first.Description == "" {
		t.Errorf("first posting %+v", first)
	}
	withSalary := 0
	for _, p := range res.Postings {
		if p.Salary != nil {
			withSalary++
			if p.Salary.Currency != "USD" || p.Salary.Period != extract.PerYear || p.Salary.Min == nil || *p.Salary.Min%100 != 0 {
				t.Errorf("salary %+v", p.Salary)
			}
		}
	}
	if withSalary == 0 {
		t.Error("no posting with a salary; the fixture has some")
	}
	if got := extract.RemoteScope(first.RemoteText); len(got.Countries) != 1 || got.Countries[0] != "US" {
		t.Errorf("scope of %q: %+v", first.RemoteText, got)
	}
}

func TestInfoFollowsTheTerms(t *testing.T) {
	info := remoteok.New().Info()
	if info.Key != "remoteok" || info.Robots != sources.DocumentedAPI || info.MinInterval < 30*time.Minute ||
		info.Attribution == "" || info.HomeURL != "https://remoteok.com" {
		t.Errorf("info %+v", info)
	}
}

func TestBlockedIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	a := remoteok.NewWithURL(srv.URL + "/api")
	_, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked {
		t.Errorf("got %v", err)
	}
}
