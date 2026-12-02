package extraction

import (
	"slices"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
)

// OverPartial combines the AI's reading with what the extension detected (partial, may be nil).
// trusted says the detector read structured data (a site extractor or JSON-LD): its one-line
// fields then win; otherwise the AI's do. A section the AI found replaces the detected one; extra
// facts are joined; the language is the AI's, else the detector's, else the page's lang
// attribute; the description, posting date and apply address are the detector's.
func OverPartial(res Result, partial *domain.Content, trusted bool, htmlLang string) domain.Content {
	var base domain.Content
	if partial != nil {
		base = *partial
	}
	ai := res.Content
	out := base
	pick := func(detected, read string) string {
		if trusted && detected != "" || read == "" {
			return detected
		}
		return read
	}
	out.Title = pick(base.Title, ai.Title)
	out.Company = pick(base.Company, ai.Company)
	out.Location = pick(base.Location, ai.Location)
	out.EmploymentType = pick(base.EmploymentType, ai.EmploymentType)
	out.WorkplaceType = pick(base.WorkplaceType, ai.WorkplaceType)
	out.SalaryText = pick(base.SalaryText, ai.SalaryText)
	out.Requirements = section(base.Requirements, ai.Requirements)
	out.NiceToHave = section(base.NiceToHave, ai.NiceToHave)
	out.Responsibilities = section(base.Responsibilities, ai.Responsibilities)
	out.Benefits = section(base.Benefits, ai.Benefits)
	out.ExtraInfo = domain.UnionExtraInfo(orEmpty(base.ExtraInfo), ai.ExtraInfo)
	switch {
	case ai.Language != "":
		out.Language = ai.Language
	case base.Language != "":
	case domain.ValidLanguage(htmlLang):
		out.Language = htmlLang
	}
	return out
}

// OverListing applies the AI's reading to a saved listing (refine): a section the AI found
// replaces the stored one, extra facts with new labels are added, and empty one-line fields and
// the language are filled; nothing else changes. It returns the listing and the changed fields.
func OverListing(res Result, l domain.Listing) (domain.Listing, []string) {
	out := l
	ai := res.Content
	var changed []string
	fill := func(field string, dst *string, value string) {
		if *dst == "" && value != "" {
			*dst = value
			changed = append(changed, field)
		}
	}
	replace := func(field string, dst *[]string, value []string) {
		if len(value) > 0 && !slices.Equal(*dst, value) {
			*dst = slices.Clone(value)
			changed = append(changed, field)
		}
	}
	fill(domain.FieldTitle, &out.Title, ai.Title)
	fill(domain.FieldCompany, &out.Company, ai.Company)
	fill(domain.FieldLocation, &out.Location, ai.Location)
	fill(domain.FieldEmploymentType, &out.EmploymentType, ai.EmploymentType)
	fill(domain.FieldWorkplaceType, &out.WorkplaceType, ai.WorkplaceType)
	fill(domain.FieldSalaryText, &out.SalaryText, ai.SalaryText)
	replace(domain.FieldRequirements, &out.Requirements, ai.Requirements)
	replace(domain.FieldNiceToHave, &out.NiceToHave, ai.NiceToHave)
	replace(domain.FieldResponsibilities, &out.Responsibilities, ai.Responsibilities)
	replace(domain.FieldBenefits, &out.Benefits, ai.Benefits)
	if merged := domain.UnionExtraInfo(orEmpty(l.ExtraInfo), ai.ExtraInfo); len(merged) != len(l.ExtraInfo) {
		out.ExtraInfo = merged
		changed = append(changed, domain.FieldExtraInfo)
	}
	fill(domain.FieldLanguage, &out.Language, ai.Language)
	return out, changed
}

func section(detected, read []string) []string {
	if len(read) > 0 {
		return read
	}
	if detected == nil {
		return []string{}
	}
	return detected
}

func orEmpty(items []domain.ExtraInfo) []domain.ExtraInfo {
	if items == nil {
		return []domain.ExtraInfo{}
	}
	return items
}
