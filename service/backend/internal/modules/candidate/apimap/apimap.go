// Package apimap turns the candidate module's import and suggestion records into their API shapes,
// for the slices that answer with them.
package apimap

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/google/uuid"
)

// Import is the CvImport of an import; duplicates are the draft items the main CV has already.
func Import(imp domain.Import, duplicates []uuid.UUID) api.CvImport {
	out := api.CvImport{
		Id:            imp.ID,
		Format:        api.CvImportFormat(imp.Format),
		FileName:      imp.FileName,
		FileSize:      int32(imp.FileSize), //nolint:gosec // at most 10 MB
		FileAvailable: imp.FileDeletedAt == nil,
		Status:        api.CvImportStatus(imp.Status),
		Draft:         imp.Draft,
		Flags:         make([]api.CvImportFlag, 0, len(imp.Flags)),
		Duplicates:    duplicates,
		CreatedAt:     imp.CreatedAt,
		CompletedAt:   imp.CompletedAt,
		AppliedAt:     imp.AppliedAt,
		DiscardedAt:   imp.DiscardedAt,
	}
	if out.Duplicates == nil {
		out.Duplicates = []uuid.UUID{}
	}
	if imp.Error != "" {
		e := imp.Error
		out.Error = &e
	}
	if s := imp.TextStats; s != nil {
		out.TextStats = &api.CvImportTextStats{
			Characters: int32(s.Characters), //nolint:gosec // bounded by the file size
			Words:      int32(s.Words),      //nolint:gosec // bounded by the file size
			Lines:      int32(s.Lines),      //nolint:gosec // bounded by the file size
			Truncated:  s.Truncated,
		}
		if s.Pages > 0 {
			pages := int32(s.Pages) //nolint:gosec // a page count fits
			out.TextStats.Pages = &pages
		}
	}
	for _, f := range imp.Flags {
		out.Flags = append(out.Flags, api.CvImportFlag{Code: api.CvImportFlagCode(f.Code), Action: api.CvImportFlagAction(f.Action),
			Path: f.Path, Value: f.Value})
	}
	if imp.AppliedMode != "" {
		mode := api.CvImportMode(imp.AppliedMode)
		out.AppliedMode = &mode
	}
	if imp.AppliedRevision > 0 {
		rev := int32(imp.AppliedRevision) //nolint:gosec // a revision fits
		out.AppliedRevision = &rev
	}
	return out
}

// Run is the CvSuggestionRun of an analysis.
func Run(run domain.SuggestionRun) api.CvSuggestionRun {
	out := api.CvSuggestionRun{
		Id:          run.ID,
		Status:      api.CvSuggestionRunStatus(run.Status),
		AiStatus:    api.CvSuggestionRunAiStatus(run.AIStatus),
		CvRevision:  int32(run.CVRevision), //nolint:gosec // a revision fits
		CreatedAt:   run.CreatedAt,
		CompletedAt: run.CompletedAt,
		Items:       make([]api.CvSuggestion, 0, len(run.Items)),
		Dropped: api.CvSuggestionsDropped{
			UnknownField: int32(run.Dropped.UnknownField), //nolint:gosec // small counts
			NewNumbers:   int32(run.Dropped.NewNumbers),   //nolint:gosec // small counts
		},
	}
	if run.AIError != "" {
		e := run.AIError
		out.AiError = &e
	}
	for i, s := range run.Items {
		out.Items = append(out.Items, api.CvSuggestion{
			N:      int32(i),
			Source: api.CvSuggestionSource(s.Source), ItemId: s.ItemID, Section: s.Section, Field: s.Field,
			Kind: api.CvSuggestionKind(s.Kind), MessageCode: api.CvSuggestionMessageCode(s.MessageCode), Original: s.Original,
			Proposed: s.Proposed, Rationale: s.Rationale, Applicable: s.Applicable, State: api.CvSuggestionState(s.State),
			FinalText: s.FinalText, DecidedAt: s.DecidedAt,
		})
	}
	return out
}
