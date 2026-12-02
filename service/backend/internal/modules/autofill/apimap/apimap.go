// Package apimap converts between the autofill module's domain types and its generated API
// types.
package apimap

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
)

// Count is a count as the API writes it (counts of fields, answers and uses are small).
func Count(n int) int32 { return int32(min(n, 1<<31-1)) } //nolint:gosec // clamped to int32

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Fields are the request's form fields.
func Fields(in []api.FormField) []domain.Field {
	out := make([]domain.Field, 0, len(in))
	for _, f := range in {
		field := domain.Field{
			Key: f.Key, Label: f.Label, Name: str(f.Name), IDAttr: str(f.IdAttr), Placeholder: str(f.Placeholder),
			AriaLabel: str(f.AriaLabel), HelpText: str(f.HelpText), SectionHeading: str(f.SectionHeading),
			Type: domain.FieldType(f.Type), Required: f.Required, CurrentValue: str(f.CurrentValue),
			Autocomplete: str(f.AutocompleteAttr), Accept: str(f.Accept),
		}
		if f.MaxLength != nil {
			field.MaxLength = int(*f.MaxLength)
		}
		if f.Options != nil {
			for _, o := range *f.Options {
				field.Options = append(field.Options, domain.Option{Value: o.Value, Label: o.Label})
			}
		}
		out = append(out, field)
	}
	return out
}

// Plan is a stored plan as the API answers it.
func Plan(p domain.Plan) api.FillPlan {
	out := api.FillPlan{
		Id: p.ID, PageUrl: p.PageURL, PageTitle: p.PageTitle, ListingId: p.ListingID, Language: ptr(p.Language),
		AiStatus: api.FillAIStatus(p.AIStatus), CreatedAt: p.CreatedAt, Fills: make([]api.Fill, 0, len(p.Fills)),
	}
	for _, f := range p.Fills {
		out.Fills = append(out.Fills, Fill(f))
	}
	if p.File != nil {
		out.File = &api.FillFile{Kind: api.FillFileKind(p.File.Kind), TailoringId: p.File.TailoringID, Filename: p.File.Filename}
	}
	if p.CoverLetterFile != nil {
		out.CoverLetterFile = &api.FillCoverLetterFile{TailoringId: p.CoverLetterFile.TailoringID, Filename: p.CoverLetterFile.Filename}
	}
	s := p.Summary()
	out.Summary = api.FillSummary{
		Fields: Count(s.Fields), Filled: Count(s.Filled), Skipped: Count(s.Skipped), Sensitive: Count(s.Sensitive),
		NeedsReview: Count(s.NeedsReview),
		BySource: api.FillCounts{
			Profile: Count(s.BySource[domain.SourceProfile]), Cv: Count(s.BySource[domain.SourceCV]),
			TailoredCv: Count(s.BySource[domain.SourceTailoredCV]), Listing: Count(s.BySource[domain.SourceListing]),
			AnswerLibrary: Count(s.BySource[domain.SourceAnswerLibrary]), AiDraft: Count(s.BySource[domain.SourceAIDraft]),
		},
	}
	return out
}

// Fill is one fill as the API answers it.
func Fill(f domain.Fill) api.Fill {
	out := api.Fill{
		Key: f.Key, Action: api.FillAction(f.Action), Value: ptr(f.Value), OptionValue: f.OptionValue, Checked: f.Checked,
		Source: api.FillSource(f.Source), Confidence: f.Confidence, NeedsReview: f.NeedsReview, Sensitive: f.Sensitive,
		AnswerId: f.AnswerID,
	}
	if f.Action == domain.ActionSet && f.Value == "" {
		empty := ""
		out.Value = &empty
	}
	if len(f.OptionValues) > 0 {
		values := append([]string(nil), f.OptionValues...)
		out.OptionValues = &values
	}
	if f.SensitiveCategory != "" {
		c := api.SensitiveCategory(f.SensitiveCategory)
		out.SensitiveCategory = &c
	}
	if f.Reason != "" {
		r := api.FillReasonCode(f.Reason)
		out.ReasonCode = &r
	}
	if f.FileKind != "" {
		k := api.FillAttachKind(f.FileKind)
		out.FileKind = &k
	}
	return out
}

// AnswerInput is the body of createAnswer and updateAnswer.
func AnswerInput(b api.SaveAnswer) domain.AnswerInput {
	in := domain.AnswerInput{Question: b.Question, Answer: b.Answer, Language: str(b.Language)}
	if b.Tags != nil {
		in.Tags = *b.Tags
	}
	return in
}

// Answer is a saved answer as the API answers it.
func Answer(a domain.Answer) api.Answer {
	out := api.Answer{
		Id: a.ID, Question: a.Question, Answer: a.Answer, Language: ptr(a.Language), Tags: append([]string{}, a.Tags...),
		Origin: api.AnswerOrigin(a.Origin), WasAiDraft: a.WasAIDraft, SourceHost: ptr(a.SourceHost), ListingId: a.ListingID,
		TimesUsed: Count(a.TimesUsed), LastUsedAt: a.LastUsedAt, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
	if a.FieldType != "" {
		t := api.FormFieldType(a.FieldType)
		out.FieldType = &t
	}
	return out
}
