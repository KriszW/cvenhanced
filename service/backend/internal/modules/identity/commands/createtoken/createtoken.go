// Package createtoken is the command behind POST /api/v1/tokens: a new personal access token for
// the browser extension. The answer carries the token's secret, the only time it is shown; only its
// hash is stored. Audited as identity.token.create (name and display prefix, never the secret).
package createtoken

import (
	"context"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	Name    string
}

// Output is the stored token and its secret.
type Output struct {
	Token     domain.Token
	Plaintext domain.Plaintext
}

// Deps are the command's dependencies.
type Deps struct {
	Store   store.Store
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
	// Random is the token's randomness; nil = crypto/rand.
	Random io.Reader
}

// Handler answers createToken.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{command: cqrs.Command("identity.create_token", func(ctx context.Context, in Input) (Output, error) {
		name := strings.TrimSpace(in.Name)
		switch {
		case name == "":
			return Output{}, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/name", Reason: "must not be blank"})
		case utf8.RuneCountInString(name) > domain.MaxTokenNameLength:
			return Output{}, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/name", Reason: "is longer than 100 characters"})
		}
		secret, err := domain.GenerateToken(d.Random)
		if err != nil {
			return Output{}, err
		}
		tok := domain.Token{
			ID: d.NewID(), OwnerID: in.OwnerID, Name: name,
			Hash: secret.Hash, DisplayPrefix: secret.DisplayPrefix, CreatedAt: domain.Now(d.Clock),
		}
		err = d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if err := tx.InsertToken(ctx, tok); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionTokenCreate, TargetType: store.TargetToken, TargetID: tok.ID.String(),
				After: tok.Snapshot(),
			})
		})
		if err != nil {
			return Output{}, err
		}
		d.Metrics.TokensCreated.Add(ctx, 1)
		return Output{Token: tok, Plaintext: secret.Plaintext}, nil
	})}
}

// noStore keeps the one answer with the secret out of every cache.
var noStore = "no-store"

// Handle implements the createToken operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateTokenRequestObject) (api.CreateTokenResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID}
	if req.Body != nil {
		in.Name = req.Body.Name
	}
	out, err := h.command(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateToken201JSONResponse{
		Body: api.CreatedToken{
			Id:            out.Token.ID,
			Name:          out.Token.Name,
			Token:         out.Plaintext.Reveal(),
			DisplayPrefix: out.Token.DisplayPrefix,
			CreatedAt:     out.Token.CreatedAt,
		},
		Headers: api.CreateToken201ResponseHeaders{CacheControl: &noStore},
	}, nil
}
