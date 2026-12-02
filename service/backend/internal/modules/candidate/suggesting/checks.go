package suggesting

import (
	"strconv"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// LongBullet is the length over which a bullet point is "very long" (about two printed lines).
const LongBullet = 200

// Kinds and message codes of the suggestions (the contract's CvSuggestion.kind and message_code).
const (
	KindWeakVerb      = "weak_verb"
	KindMissingMetric = "missing_metric"
	KindTooLong       = "too_long"
	KindVague         = "vague"
	KindTypo          = "typo"
	KindTense         = "tense"
	KindDuplicate     = "duplicate"
	KindATSRisk       = "ats_risk"
	KindOther         = "other"

	CodeEmptyHighlights    = "empty_highlights"
	CodeLongBullet         = "long_bullet"
	CodeMissingDates       = "missing_dates"
	CodeMissingEmail       = "missing_email"
	CodeMissingPhone       = "missing_phone"
	CodeMissingLocation    = "missing_location"
	CodeMixedDatePrecision = "mixed_date_precision"
)

// Kinds lists every kind; AICodes the message codes the AI may use.
var (
	Kinds   = []string{KindWeakVerb, KindMissingMetric, KindTooLong, KindVague, KindTypo, KindTense, KindDuplicate, KindATSRisk, KindOther}
	AICodes = []string{"use_strong_verb", "add_metric", "shorten", "be_specific", "fix_spelling", "fix_tense", "remove_duplicate",
		"ats_wording", "improve_wording"}
)

// Checks finds what can be found without AI, in the CV's order: missing contact details, jobs and
// other entries without bullet points or a summary, bullet points over LongBullet characters,
// education and volunteering without dates, and dates written at two precisions (months and days).
// Each is an open suggestion; those about one text field are applicable (the owner writes it).
func Checks(doc cvdoc.Document) []domain.Suggestion {
	var out []domain.Suggestion
	add := func(itemID *uuid.UUID, section, field, kind, code, original string, applicable bool) {
		out = append(out, domain.Suggestion{Source: domain.SourceCheck, ItemID: itemID, Section: section, Field: field, Kind: kind,
			MessageCode: code, Original: original, Applicable: applicable, State: domain.SuggestionOpen})
	}
	b := doc.Basics
	if b.Email == "" {
		add(nil, "basics", "/email", KindATSRisk, CodeMissingEmail, "", true)
	}
	if b.Phone == "" {
		add(nil, "basics", "/phone", KindATSRisk, CodeMissingPhone, "", true)
	}
	if b.Location.City == "" && b.Location.CountryCode == "" {
		add(nil, "basics", "/location", KindATSRisk, CodeMissingLocation, "", false)
	}
	longBullets := func(id uuid.UUID, section string, items []string) {
		for i, h := range items {
			if utf8.RuneCountInString(h) > LongBullet {
				add(ptr(id), section, "/highlights/"+strconv.Itoa(i), KindTooLong, CodeLongBullet, h, true)
			}
		}
	}
	for _, k := range doc.SectionOrder() {
		switch k {
		case cvdoc.SectionWork:
			for _, w := range doc.Work {
				if len(w.Highlights) == 0 && w.Summary == "" {
					add(ptr(w.ID), "work", "/highlights", KindOther, CodeEmptyHighlights, "", false)
				}
				longBullets(w.ID, "work", w.Highlights)
			}
		case cvdoc.SectionEducation:
			for _, e := range doc.Education {
				if e.StartDate == "" && e.EndDate == "" {
					add(ptr(e.ID), "education", "/end_date", KindOther, CodeMissingDates, "", false)
				}
				longBullets(e.ID, "education", e.Highlights)
			}
		case cvdoc.SectionProjects:
			for _, p := range doc.Projects {
				if len(p.Highlights) == 0 && p.Description == "" {
					add(ptr(p.ID), "projects", "/highlights", KindOther, CodeEmptyHighlights, "", false)
				}
				longBullets(p.ID, "projects", p.Highlights)
			}
		case cvdoc.SectionVolunteer:
			for _, v := range doc.Volunteer {
				if v.StartDate == "" && v.EndDate == "" {
					add(ptr(v.ID), "volunteer", "/start_date", KindOther, CodeMissingDates, "", false)
				}
				longBullets(v.ID, "volunteer", v.Highlights)
			}
		default:
			id, ok := k.CustomID()
			if !ok {
				continue
			}
			for _, s := range doc.CustomSections {
				if s.ID == id {
					for _, it := range s.Items {
						longBullets(it.ID, string(k), it.Highlights)
					}
				}
			}
		}
	}
	if mixedPrecision(doc) {
		add(nil, "", "", KindOther, CodeMixedDatePrecision, "", false)
	}
	return out
}

// mixedPrecision reports whether the CV writes some dates as months and others as days.
func mixedPrecision(doc cvdoc.Document) bool {
	months, days := false, false
	see := func(dates ...string) {
		for _, d := range dates {
			switch len(d) {
			case len("2006-01"):
				months = true
			case len("2006-01-02"):
				days = true
			}
		}
	}
	for _, w := range doc.Work {
		see(w.StartDate, w.EndDate)
	}
	for _, e := range doc.Education {
		see(e.StartDate, e.EndDate)
	}
	for _, p := range doc.Projects {
		see(p.StartDate, p.EndDate)
	}
	for _, v := range doc.Volunteer {
		see(v.StartDate, v.EndDate)
	}
	for _, c := range doc.Certifications {
		see(c.Date)
	}
	for _, a := range doc.Awards {
		see(a.Date)
	}
	for _, p := range doc.Publications {
		see(p.ReleaseDate)
	}
	return months && days
}
