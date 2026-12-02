package intake

import (
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// Improve returns a stored listing's fields after one of its postings was read again (the same
// source and external id, or another source's posting of the same job, D-20). An update never
// makes a listing worse: each field takes the new value only when it is richer than the stored
// one, or as rich and read from the listing's origin source (fromOrigin), which owns the
// listing's values. So an empty or unknown value never replaces a known one, a posting without a
// date (estimated) never moves the stored date, a real date replaces an estimated one, a shorter
// description or a smaller tech stack (a list page without the job page's details) keeps the
// stored one, and another source only fills what is missing or adds what is richer. The dedupe
// keys stay as they are.
func Improve(stored, in store.ListingFields, fromOrigin bool) store.ListingFields {
	out := stored
	take := func(richIn, richStored int) bool {
		return richIn > richStored || (richIn == richStored && richIn > 0 && fromOrigin)
	}
	if take(incomingDateRichness(in), dateRichness(stored)) {
		out.PostedAt, out.PostedAtEstimated = in.PostedAt, in.PostedAtEstimated
	}
	if take(known(in.Title != ""), known(stored.Title != "")) {
		out.Title = in.Title
	}
	if take(known(in.Company != ""), known(stored.Company != "")) {
		out.Company = in.Company
	}
	if take(utf8.RuneCountInString(in.Description), utf8.RuneCountInString(stored.Description)) {
		out.Description = in.Description
	}
	if take(len(in.Tech), len(stored.Tech)) {
		out.Tech = in.Tech
	}
	if take(len(in.RequiredLanguages), len(stored.RequiredLanguages)) {
		out.RequiredLanguages = in.RequiredLanguages
	}
	if take(placesRichness(in), placesRichness(stored)) {
		out.Cities, out.Countries = in.Cities, in.Countries
	}
	if take(known(in.LocationText != ""), known(stored.LocationText != "")) {
		out.LocationText = in.LocationText
	}
	if take(known(in.WorkMode != "" && in.WorkMode != extract.WorkModeUnknown),
		known(stored.WorkMode != "" && stored.WorkMode != extract.WorkModeUnknown)) {
		out.WorkMode = in.WorkMode
	}
	if take(scopeRichness(in.RemoteScope), scopeRichness(stored.RemoteScope)) {
		out.RemoteScope = in.RemoteScope
	}
	if take(known(in.Seniority != "" && in.Seniority != extract.SeniorityUnknown),
		known(stored.Seniority != "" && stored.Seniority != extract.SeniorityUnknown)) {
		out.Seniority = in.Seniority
	}
	if take(known(in.EmploymentType != "" && in.EmploymentType != extract.EmploymentUnknown),
		known(stored.EmploymentType != "" && stored.EmploymentType != extract.EmploymentUnknown)) {
		out.EmploymentType = in.EmploymentType
	}
	if take(salaryRichness(in.Salary), salaryRichness(stored.Salary)) {
		out.Salary = in.Salary
	}
	if take(known(in.SalaryText != ""), known(stored.SalaryText != "")) {
		out.SalaryText = in.SalaryText
	}
	return out
}

func known(ok bool) int {
	if ok {
		return 1
	}
	return 0
}

// dateRichness: a date the source stated beats an estimated one.
func dateRichness(f store.ListingFields) int {
	switch {
	case f.PostedAt.IsZero():
		return 0
	case !f.PostedAtEstimated:
		return 2
	default:
		return 1
	}
}

// incomingDateRichness: an incoming estimate (the time the posting was first seen) never moves a
// stored date, estimated or not.
func incomingDateRichness(f store.ListingFields) int {
	if f.PostedAtEstimated {
		return 0
	}
	return dateRichness(f)
}

// placesRichness: cities count before countries (a city names its country too).
func placesRichness(f store.ListingFields) int {
	return len(f.Cities)*1000 + len(f.Countries)
}

func scopeRichness(s geo.Scope) int {
	if s.Kind == "" || s.Kind == geo.ScopeUnknown {
		return 0
	}
	return 1
}

// salaryRichness: a range with both ends beats one end.
func salaryRichness(s *extract.Salary) int {
	if s == nil || (s.Min == nil && s.Max == nil) {
		return 0
	}
	if s.Min != nil && s.Max != nil {
		return 2
	}
	return 1
}
