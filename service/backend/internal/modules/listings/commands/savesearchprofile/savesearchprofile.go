// Package savesearchprofile is the command slice behind PUT /api/v1/search-profile: replace the
// search terms (D-26). Terms are trimmed, empty ones and repeats dropped, and a term without a
// kind is classified (a technology the dictionary knows is a skill, anything else a role). One
// transaction with its audit record (listings.search_profile.save, before and after). Answers the
// stored profile. Guarded by sources.manage.
package savesearchprofile

import (
	"context"
	"slices"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/profile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/jackc/pgx/v5"
)

// Action is the audit action.
const Action = "listings.search_profile.save"

// Handler implements the saveSearchProfile operation.
type Handler struct {
	command cqrs.Handler[api.SearchProfileUpdate, []store.Term]
}

// New builds the slice on w.
func New(w store.Writer) Handler {
	return Handler{command: cqrs.Command("listings.savesearchprofile", func(ctx context.Context, body api.SearchProfileUpdate) ([]store.Term, error) {
		if len(body.Terms) > profile.MaxTerms {
			return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "terms", Reason: "too many terms"})
		}
		in := make([]profile.Input, 0, len(body.Terms))
		for _, t := range body.Terms {
			kind := ""
			if t.Kind != nil {
				kind = string(*t.Kind)
			}
			in = append(in, profile.Input{Term: t.Term, Kind: kind})
		}
		terms := profile.Normalize(in)
		for _, t := range terms {
			if len([]rune(t.Term)) > profile.MaxTermRunes {
				return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "terms", Reason: "a term is too long"})
			}
		}
		err := w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := store.LockSearchProfile(ctx, tx); err != nil {
				return err
			}
			before, _, err := store.SearchTerms(ctx, tx)
			if err != nil {
				return err
			}
			if slices.Equal(before, terms) {
				return nil
			}
			if err := store.ReplaceSearchTerms(ctx, tx, terms, w.Now()); err != nil {
				return err
			}
			return w.Record(ctx, tx, audit.Entry{Action: Action, TargetType: "search_profile", TargetID: "1",
				Before: snapshot(before), After: snapshot(terms)})
		})
		return terms, err
	})}
}

type term struct {
	Term string `json:"term"`
	Kind string `json:"kind"`
}

func snapshot(terms []store.Term) []term {
	out := make([]term, 0, len(terms))
	for _, t := range terms {
		out = append(out, term{Term: t.Term, Kind: t.Kind})
	}
	return out
}

// SaveSearchProfile answers the operation.
func (h Handler) SaveSearchProfile(ctx context.Context, req api.SaveSearchProfileRequestObject) (api.SaveSearchProfileResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	terms, err := h.command(ctx, *req.Body)
	if err != nil {
		return nil, err
	}
	out := api.SearchProfile{Terms: make([]api.SearchTerm, 0, len(terms))}
	for _, t := range terms {
		out.Terms = append(out.Terms, api.SearchTerm{Term: t.Term, Kind: api.SearchTermKind(t.Kind)})
	}
	return api.SaveSearchProfile200JSONResponse(out), nil
}
