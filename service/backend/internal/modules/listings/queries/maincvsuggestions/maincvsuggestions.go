// Package maincvsuggestions is the query slice behind GET /api/v1/search-profile/main-cv-suggestions:
// it reads the signed-in owner's stored Main CV through contracts.Candidate and extracts role and
// skill search-term suggestions without requiring the user to re-upload a CV file.
package maincvsuggestions

import (
	"context"
	"errors"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/cvsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Handler implements the suggestSearchTermsFromMainCv operation.
type Handler struct {
	query cqrs.Handler[uuid.UUID, api.SearchCvSuggestions]
}

// New builds the slice over the Candidate contract and the search-profile reader.
func New(candidate contracts.Candidate, read cvsuggestions.Reader) Handler {
	return Handler{query: cqrs.Query("listings.maincvsuggestions", func(ctx context.Context, ownerID uuid.UUID) (api.SearchCvSuggestions, error) {
		if candidate == nil {
			return api.SearchCvSuggestions{}, apierrors.DiscoverMainCvMissing.Err()
		}
		cv, err := candidate.CurrentCV(ctx, ownerID)
		if errors.Is(err, contracts.ErrNoMainCV) {
			return api.SearchCvSuggestions{}, apierrors.DiscoverMainCvMissing.Err()
		}
		if err != nil {
			return api.SearchCvSuggestions{}, err
		}
		terms, err := read(ctx)
		if err != nil {
			return api.SearchCvSuggestions{}, err
		}
		return cvsuggestions.BuildSuggestions(DocumentText(cv.Document), terms, api.MainCv), nil
	})}
}

// SuggestSearchTermsFromMainCv answers the operation.
func (h Handler) SuggestSearchTermsFromMainCv(ctx context.Context, _ api.SuggestSearchTermsFromMainCvRequestObject) (api.SuggestSearchTermsFromMainCvResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	u := auth.Current(ctx)
	if u == nil {
		return nil, apierrors.LoginRequired.Err()
	}
	ownerID, err := uuid.Parse(u.Id)
	if err != nil {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.query(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return api.SuggestSearchTermsFromMainCv200JSONResponse(out), nil
}

// DocumentText collects role and skill relevant sections of a structured CV document as plain text.
func DocumentText(doc cvdoc.Document) string {
	var b strings.Builder
	add := func(parts ...string) {
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				b.WriteString(p)
				b.WriteByte('\n')
			}
		}
	}
	add(doc.Basics.Headline, doc.Basics.Summary)
	for _, w := range doc.Work {
		add(w.Position, w.Summary)
		add(w.Highlights...)
		add(strings.Join(w.Keywords, ", "))
	}
	for _, s := range doc.Skills {
		add(s.Name, s.Category, strings.Join(s.Keywords, ", "))
	}
	for _, p := range doc.Projects {
		add(p.Name, p.Description)
		add(p.Highlights...)
		add(strings.Join(p.Keywords, ", "))
	}
	for _, c := range doc.Certifications {
		add(c.Name, c.Issuer)
	}
	for _, e := range doc.Education {
		add(e.StudyType, e.Area, strings.Join(e.Courses, ", "))
		add(e.Highlights...)
	}
	for _, v := range doc.Volunteer {
		add(v.Position, v.Summary)
		add(v.Highlights...)
	}
	for _, a := range doc.Awards {
		add(a.Title, a.Summary)
	}
	for _, p := range doc.Publications {
		add(p.Name, p.Summary)
	}
	for _, i := range doc.Interests {
		add(i.Name, strings.Join(i.Keywords, ", "))
	}
	for _, cs := range doc.CustomSections {
		add(cs.Title)
		for _, item := range cs.Items {
			add(item.Title, item.Subtitle, item.Description)
			add(item.Highlights...)
		}
	}
	return b.String()
}
