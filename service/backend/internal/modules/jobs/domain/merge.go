package domain

import (
	"slices"
	"strings"
	"time"
)

// richer is the merge rule for a text: never blank a value, and of two values keep the longer
// (mergeDrafts' "richer" in the extension).
func richer(old, new string) string {
	switch {
	case new == "":
		return old
	case old == "":
		return new
	case Len(new) > Len(old):
		return new
	}
	return old
}

// longer keeps the longer list; an equal or shorter one never replaces it.
func longer(old, new []string) []string {
	if len(new) > len(old) {
		return slices.Clone(new)
	}
	return old
}

// UnionExtraInfo adds the facts of add whose label (ignoring case) base does not have yet, up to
// MaxExtraInfo.
func UnionExtraInfo(base, add []ExtraInfo) []ExtraInfo {
	out := slices.Clone(base)
	for _, item := range add {
		if len(out) >= MaxExtraInfo {
			break
		}
		if !slices.ContainsFunc(out, func(e ExtraInfo) bool { return strings.EqualFold(e.Label, item.Label) }) {
			out = append(out, item)
		}
	}
	return out
}

// Merge applies a new capture of the same page to a saved listing. Each field takes the richer
// value: the longer text, the longer list, extra facts with new labels; a value the listing lacks
// (canonical address, workplace, language, posting date) is filled; nothing is ever blanked, and
// a field the owner edited is left alone. A higher detection confidence brings its detection
// method along; a generic source becomes the site's. It returns the merged listing and the names
// of the fields that changed (none: nothing to save). Timestamps are the caller's.
func Merge(l Listing, c Capture) (Listing, []string) {
	out := l
	var changed []string
	edited := func(field string) bool { return slices.Contains(l.EditedFields, field) }
	text := func(field string, dst *string, value string) {
		if edited(field) {
			return
		}
		if merged := richer(*dst, value); merged != *dst {
			*dst = merged
			changed = append(changed, field)
		}
	}
	fill := func(field string, dst *string, value string) {
		if !edited(field) && *dst == "" && value != "" {
			*dst = value
			changed = append(changed, field)
		}
	}
	list := func(field string, dst *[]string, value []string) {
		if edited(field) {
			return
		}
		if merged := longer(*dst, value); len(merged) != len(*dst) {
			*dst = merged
			changed = append(changed, field)
		}
	}

	fill(FieldCanonicalURL, &out.CanonicalURL, c.CanonicalURL)
	text(FieldTitle, &out.Title, c.Title)
	text(FieldCompany, &out.Company, c.Company)
	text(FieldLocation, &out.Location, c.Location)
	text(FieldEmploymentType, &out.EmploymentType, c.EmploymentType)
	fill(FieldWorkplaceType, &out.WorkplaceType, c.WorkplaceType)
	text(FieldSalaryText, &out.SalaryText, c.SalaryText)
	text(FieldDescriptionText, &out.DescriptionText, c.DescriptionText)
	list(FieldRequirements, &out.Requirements, c.Requirements)
	list(FieldNiceToHave, &out.NiceToHave, c.NiceToHave)
	list(FieldResponsibilities, &out.Responsibilities, c.Responsibilities)
	list(FieldBenefits, &out.Benefits, c.Benefits)
	if !edited(FieldExtraInfo) {
		if merged := UnionExtraInfo(l.ExtraInfo, c.ExtraInfo); len(merged) != len(l.ExtraInfo) {
			out.ExtraInfo = merged
			changed = append(changed, FieldExtraInfo)
		}
	}
	fill(FieldLanguage, &out.Language, c.Language)
	if out.PostedAt == nil && c.PostedAt != nil && !edited(FieldPostedAt) {
		t := *c.PostedAt
		out.PostedAt = &t
		changed = append(changed, FieldPostedAt)
	}
	text(FieldApplyURL, &out.ApplyURL, c.ApplyURL)
	if c.Confidence > l.Confidence && l.Detection != DetectionManual {
		out.Confidence, out.Detection = c.Confidence, c.Detection
		changed = append(changed, FieldConfidence)
		if c.Detection != l.Detection {
			changed = append(changed, FieldDetection)
		}
	}
	if l.Source == SourceGeneric && c.Source != SourceGeneric && slices.Contains(CaptureSources, c.Source) {
		out.Source = c.Source
		changed = append(changed, FieldSource)
	}
	return out, changed
}

// NewFromCapture is a new listing from a capture: status saved, captured and created now.
func NewFromCapture(c Capture, base Listing) Listing {
	l := base
	l.Source, l.URL, l.CanonicalURL = c.Source, c.URL, c.CanonicalURL
	l.Content = c.Content
	l.Detection, l.Confidence, l.CapturedAt = c.Detection, c.Confidence, c.CapturedAt
	l.Status = StatusSaved
	return l
}

// NewFromManual is a new manual listing: source and detection manual, confidence 1, status saved.
func NewFromManual(m Manual, base Listing, now time.Time) Listing {
	l := base
	l.Source, l.Detection, l.Confidence = SourceManual, DetectionManual, 1
	l.URL = m.URL
	l.Content = m.Content
	l.CapturedAt = now
	l.Status = StatusSaved
	return l
}
