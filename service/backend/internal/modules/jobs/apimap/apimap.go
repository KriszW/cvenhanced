// Package apimap converts between the jobs module's generated API types and its domain types,
// and turns domain refusals into catalogue errors. Shared by the module's slices.
package apimap

import (
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/extraction"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

// RawCapture is the capture of a request.
func RawCapture(c api.ListingCapture) domain.RawCapture {
	return domain.RawCapture{
		URL:              c.Url,
		CanonicalURL:     c.CanonicalUrl,
		Source:           string(c.Source),
		Detection:        string(c.Detection),
		Title:            c.Title,
		Company:          c.Company,
		Location:         c.Location,
		EmploymentType:   c.EmploymentType,
		WorkplaceType:    (*string)(c.WorkplaceType),
		SalaryText:       c.SalaryText,
		DescriptionText:  c.DescriptionText,
		Requirements:     c.Requirements,
		NiceToHave:       c.NiceToHave,
		Responsibilities: c.Responsibilities,
		Benefits:         c.Benefits,
		ExtraInfo:        ExtraInfoIn(c.ExtraInfo),
		Language:         c.Language,
		PostedAt:         c.PostedAt,
		ApplyURL:         c.ApplyUrl,
		Confidence:       c.Confidence,
		CapturedAt:       c.CapturedAt,
	}
}

// ExtraInfoIn converts request facts.
func ExtraInfoIn(items []api.ListingExtraInfo) []domain.ExtraInfo {
	out := make([]domain.ExtraInfo, 0, len(items))
	for _, item := range items {
		out = append(out, domain.ExtraInfo{Label: item.Label, Value: item.Value})
	}
	return out
}

// ExtraInfoOut converts facts for an answer (never null).
func ExtraInfoOut(items []domain.ExtraInfo) []api.ListingExtraInfo {
	out := make([]api.ListingExtraInfo, 0, len(items))
	for _, item := range items {
		out = append(out, api.ListingExtraInfo{Label: item.Label, Value: item.Value})
	}
	return out
}

// Items returns a list for an answer (never null).
func Items(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

// Deref is the value of an optional list (nil = empty).
func Deref[T any](items *[]T) []T {
	if items == nil {
		return nil
	}
	return *items
}

// Optional is a text for an answer: nil when empty.
func Optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func date(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

// Listing is the answer for a listing and its history.
func Listing(l domain.Listing, history []domain.StatusChange) api.Listing {
	out := api.Listing{
		Id:               l.ID,
		Source:           api.ListingSource(l.Source),
		Url:              Optional(l.URL),
		CanonicalUrl:     Optional(l.CanonicalURL),
		Title:            l.Title,
		Company:          l.Company,
		Location:         l.Location,
		EmploymentType:   l.EmploymentType,
		SalaryText:       l.SalaryText,
		DescriptionText:  l.DescriptionText,
		Requirements:     Items(l.Requirements),
		NiceToHave:       Items(l.NiceToHave),
		Responsibilities: Items(l.Responsibilities),
		Benefits:         Items(l.Benefits),
		ExtraInfo:        ExtraInfoOut(l.ExtraInfo),
		Language:         Optional(l.Language),
		PostedAt:         l.PostedAt,
		ApplyUrl:         Optional(l.ApplyURL),
		Detection:        api.ListingDetection(l.Detection),
		Confidence:       l.Confidence,
		CapturedAt:       l.CapturedAt,
		Status:           api.ListingStatus(l.Status),
		AppliedAt:        l.AppliedAt,
		Notes:            l.Notes,
		Deadline:         date(l.Deadline),
		StatusHistory:    make([]api.ListingStatusChange, 0, len(history)),
		CreatedAt:        l.CreatedAt,
		UpdatedAt:        l.UpdatedAt,
	}
	if l.WorkplaceType != "" {
		w := api.ListingWorkplaceType(l.WorkplaceType)
		out.WorkplaceType = &w
	}
	for _, c := range history {
		origin := api.ListingStatusOrigin(c.Origin.OrManual())
		entry := api.ListingStatusChange{ToStatus: api.ListingStatus(c.To), At: c.At, RecordedAt: c.RecordedAt, Origin: &origin}
		if c.From != "" {
			from := api.ListingStatusChangeFromStatus(c.From)
			entry.FromStatus = &from
		}
		out.StatusHistory = append(out.StatusHistory, entry)
	}
	return out
}

// Summary is the answer for a listing in a list.
func Summary(s domain.Summary) api.ListingSummary {
	origin := api.ListingStatusOrigin(s.StatusOrigin.OrManual())
	out := api.ListingSummary{
		Id:           s.ID,
		Source:       api.ListingSource(s.Source),
		Url:          Optional(s.URL),
		Title:        s.Title,
		Company:      s.Company,
		Location:     s.Location,
		Status:       api.ListingStatus(s.Status),
		AppliedAt:    s.AppliedAt,
		Deadline:     date(s.Deadline),
		StatusOrigin: &origin,
		CreatedAt:    s.CreatedAt,
		UpdatedAt:    s.UpdatedAt,
	}
	if s.WorkplaceType != "" {
		w := api.ListingSummaryWorkplaceType(s.WorkplaceType)
		out.WorkplaceType = &w
	}
	return out
}

// Dropped is an answer's account of what the extraction check left out.
func Dropped(d extraction.Dropped) api.ListingDropped {
	fields := d.Fields
	if fields == nil {
		fields = []string{}
	}
	return api.ListingDropped{
		Total: d.Total(), Requirements: d.Requirements, NiceToHave: d.NiceToHave,
		Responsibilities: d.Responsibilities, Benefits: d.Benefits, ExtraInfo: d.ExtraInfo, Fields: fields,
	}
}

// Error turns a domain refusal into its catalogue error; other errors pass unchanged.
func Error(err error) error {
	var problems domain.Problems
	if errors.As(err, &problems) {
		fields := make([]apierrors.FieldError, 0, len(problems))
		for _, p := range problems {
			fields = append(fields, apierrors.FieldError{Location: "body", Field: p.Field, Reason: p.Reason})
		}
		return apierrors.Validation(fields...)
	}
	var tooLong *domain.TextTooLong
	if errors.As(err, &tooLong) {
		return apierrors.ListingTextTooLong.WithDetails(map[string]any{"field": tooLong.Field, "max_chars": domain.MaxDescription})
	}
	return err
}
