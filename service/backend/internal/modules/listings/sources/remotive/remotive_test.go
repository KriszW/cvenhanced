package remotive_test

import (
	"context"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/remotive"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

func TestFetchReadsTheRecordedAPI(t *testing.T) {
	srv, _ := sourcestest.Serve(t, map[string]string{"/api/remote-jobs?category=software-dev": "remote-jobs.json"})
	a := remotive.NewWithURL(srv.URL + "/api/remote-jobs?category=software-dev")
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Postings) != 6 || len(res.Failures) != 0 {
		t.Fatalf("%d postings, %d failures; want 6 and 0", len(res.Postings), len(res.Failures))
	}
	first := res.Postings[0]
	if first.ExternalID != "2091212" || first.Company != "Creative Force" || first.WorkMode != extract.Remote ||
		first.RemoteText != "Europe, EMEA, Germany, European timezones" || first.EmploymentType != extract.FullTime ||
		first.PostedAt == nil || first.PostedAt.Format(time.RFC3339) != "2026-11-25T11:26:35Z" {
		t.Errorf("first posting %+v", first)
	}
	var salaries []string
	for _, p := range res.Postings {
		if p.SalaryText != "" {
			salaries = append(salaries, p.SalaryText)
			if _, ok := extract.ParseSalary(p.SalaryText); !ok {
				t.Errorf("salary %q not readable", p.SalaryText)
			}
		}
	}
	if len(salaries) != 2 {
		t.Errorf("salaries %v, want the fixture's two", salaries)
	}
}

func TestInfoFollowsTheTerms(t *testing.T) {
	info := remotive.New().Info()
	if info.Key != "remotive" || info.Robots != sources.DocumentedAPI || info.MinInterval < 6*time.Hour || info.Attribution == "" {
		t.Errorf("info %+v: Remotive asks for at most four requests a day", info)
	}
}
