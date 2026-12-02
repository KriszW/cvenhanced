// Package profile is the search profile's logic (D-26): a list of terms, each a role (a job title
// phrase) or a skill (a technology of the extraction dictionary), classified automatically and
// overridable; seeded from config until the user saves another list (D-09).
package profile

import (
	"context"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits of a profile.
const (
	MaxTerms     = 50
	MaxTermRunes = 100
)

// Input is a term as the user sends it; Kind is empty for "classify it".
type Input struct {
	Term string
	Kind string
}

// Classify returns the term's kind: the given one, or skill when the tech dictionary knows the
// term, otherwise role.
func Classify(term, kind string) string {
	switch kind {
	case store.KindRole, store.KindSkill:
		return kind
	}
	if _, ok := extract.SkillName(term); ok {
		return store.KindSkill
	}
	return store.KindRole
}

// Normalize trims the terms, collapses their spaces, drops empty ones and repeats (without
// regard to case; the first wins) and classifies each.
func Normalize(in []Input) []store.Term {
	var out []store.Term
	seen := map[string]bool{}
	for _, t := range in {
		term := strings.Join(strings.Fields(t.Term), " ")
		key := strings.ToLower(term)
		if term == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, store.Term{Term: term, Kind: Classify(term, t.Kind)})
	}
	return out
}

// Seed stores the config's terms when the profile was never stored.
func Seed(ctx context.Context, pool *pgxpool.Pool, terms []string, now time.Time) error {
	in := make([]Input, 0, len(terms))
	for _, t := range terms {
		in = append(in, Input{Term: t})
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		existed, err := store.LockSearchProfile(ctx, tx)
		if err != nil || existed {
			return err
		}
		return store.ReplaceSearchTerms(ctx, tx, Normalize(in), now)
	})
}

// ForAdapters turns the stored terms into what adapters search with: the roles as written, the
// skills as the dictionary's canonical names.
func ForAdapters(terms []store.Term) sources.Profile {
	var p sources.Profile
	for _, t := range terms {
		if t.Kind == store.KindSkill {
			name, ok := extract.SkillName(t.Term)
			if !ok {
				name = t.Term
			}
			p.Skills = append(p.Skills, name)
			continue
		}
		p.Roles = append(p.Roles, t.Term)
	}
	return p
}
