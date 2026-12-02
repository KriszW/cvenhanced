// Package apimap converts between the tailoring module's domain values and its generated API
// types.
package apimap

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/google/uuid"
)

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func int32Of(n int) int32 { return int32(n) } //nolint:gosec // revisions, scores and counts are small

// Tailoring is the API's view of a tailoring and its cover letter (nil when none).
func Tailoring(t domain.Tailoring, letter *domain.CoverLetter) api.Tailoring {
	out := api.Tailoring{
		Id: t.ID, ListingId: t.ListingID, ListingTitle: t.ListingTitle, ListingCompany: t.ListingCompany,
		Status: api.TailoringStatus(t.Status), Language: t.Language, TemplateId: t.TemplateID,
		IncludeCoverLetter: t.IncludeCoverLetter, Revision: int32Of(t.Revision), ChangeLog: Changes(t.ChangeLog),
		ErrorCode: optString(t.ErrorCode), CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
		SourceDocument: t.Source, Document: t.Document,
	}
	if t.TargetPages > 0 {
		tp := int32Of(t.TargetPages)
		out.TargetPages = &tp
	}
	if t.PageCount > 0 {
		pc := int32Of(t.PageCount)
		out.PageCount = &pc
	}
	if t.SourceRevision > 0 {
		r := int32Of(t.SourceRevision)
		out.SourceCvRevision = &r
	}
	if t.Match != nil {
		m := Match(*t.Match)
		out.Match = &m
	}
	if t.Honesty != nil {
		h := Honesty(*t.Honesty)
		out.HonestyReport = &h
	}
	if letter != nil {
		c := CoverLetter(*letter)
		out.CoverLetter = &c
	}
	return out
}

// Summary is the list's view of a tailoring.
func Summary(s domain.Summary) api.TailoringSummary {
	out := api.TailoringSummary{
		Id: s.ID, ListingId: s.ListingID, ListingTitle: s.ListingTitle, ListingCompany: s.ListingCompany,
		Status: api.TailoringStatus(s.Status), Language: s.Language, TemplateId: s.TemplateID,
		RevertedChanges: int32Of(s.RevertedChanges), ErrorCode: optString(s.ErrorCode), CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
	if s.TargetPages > 0 {
		tp := int32Of(s.TargetPages)
		out.TargetPages = &tp
	}
	if s.Score != nil {
		score := int32Of(*s.Score)
		out.Score = &score
	}
	if s.CoverLetterStatus != nil {
		st := api.TailoringStatus(*s.CoverLetterStatus)
		out.CoverLetterStatus = &st
	}
	return out
}

// Match is the API's view of a match analysis.
func Match(m domain.Match) api.MatchAnalysis {
	out := api.MatchAnalysis{Score: int32Of(m.Score), MatchedKeywords: nonNil(m.MatchedKeywords), MissingKeywords: nonNil(m.MissingKeywords),
		Notes: nonNil(m.Notes), RequirementCoverage: make([]api.RequirementCoverage, 0, len(m.RequirementCoverage))}
	for _, c := range m.RequirementCoverage {
		ids := c.EvidenceItemIDs
		if ids == nil {
			ids = []uuid.UUID{}
		}
		out.RequirementCoverage = append(out.RequirementCoverage, api.RequirementCoverage{Requirement: c.Requirement, Covered: c.Covered, EvidenceItemIds: ids})
	}
	return out
}

// Changes is the API's view of a change log.
func Changes(changes []domain.Change) []api.TailoringChange {
	out := make([]api.TailoringChange, 0, len(changes))
	for _, c := range changes {
		out = append(out, api.TailoringChange{Kind: api.TailoringChangeKind(c.Kind), Section: c.Section, ItemId: c.ItemID,
			Field: optString(c.Field), Before: optString(c.Before), After: optString(c.After)})
	}
	return out
}

// Honesty is the API's view of an honesty report.
func Honesty(h domain.HonestyReport) api.HonestyReport {
	return api.HonestyReport{Checked: h.Checked, RejectedChanges: Findings(h.RejectedChanges), UserUnverified: Findings(h.UserUnverified)}
}

// Findings is the API's view of honesty findings.
func Findings(findings []domain.Finding) []api.HonestyFinding {
	out := make([]api.HonestyFinding, 0, len(findings))
	for _, f := range findings {
		out = append(out, api.HonestyFinding{Rule: api.HonestyRule(f.Rule), Section: f.Section, ItemId: f.ItemID, Field: optString(f.Field),
			Before: optString(f.Before), After: optString(f.After), Values: nonNil(f.Values)})
	}
	return out
}

// CoverLetter is the API's view of a cover letter.
func CoverLetter(c domain.CoverLetter) api.CoverLetter {
	out := api.CoverLetter{Status: api.TailoringStatus(c.Status), Tone: api.CoverLetterTone(c.Tone), Length: api.CoverLetterLength(c.Length),
		Language: c.Language, Revision: int32Of(c.Revision), ErrorCode: optString(c.ErrorCode), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
	if c.Content != nil {
		content := LetterContent(*c.Content)
		out.Content = &content
	}
	if c.Honesty != nil {
		h := Honesty(*c.Honesty)
		out.HonestyReport = &h
	}
	return out
}

// LetterContent is the API's view of a letter's text.
func LetterContent(c domain.LetterContent) api.CoverLetterContent {
	return api.CoverLetterContent{Greeting: c.Greeting, Paragraphs: nonNil(c.Paragraphs), Closing: c.Closing, Signature: c.Signature}
}

func nonNil(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}
