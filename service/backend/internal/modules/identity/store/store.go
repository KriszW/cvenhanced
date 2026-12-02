// Package store is the identity module's storage, shared by its slices: the owner and personal
// access tokens in schema `identity`, and the audit records of its commands. Store is implemented
// by Postgres (production) and by storetest.Memory (handler tests).
package store

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// ErrNotFound is returned when a looked-up record does not exist.
var ErrNotFound = errors.New("not found")

// Store reads outside a transaction and opens transactions for commands.
type Store interface {
	// Owner returns the owner; ErrNotFound before the bootstrap.
	Owner(ctx context.Context) (domain.Owner, error)
	// TokenByHash finds a token, revoked or not, by its hash; ErrNotFound when none.
	TokenByHash(ctx context.Context, hash string) (domain.Token, error)
	// TouchToken writes last_used_at = at, unless it was written less than
	// domain.LastUsedResolution before at.
	TouchToken(ctx context.Context, id uuid.UUID, at time.Time) error
	// ListTokens returns up to limit tokens of the owner, newest first (created_at, id), after
	// the cursor when one is given.
	ListTokens(ctx context.Context, ownerID uuid.UUID, before *paging.Cursor, limit int) ([]domain.Token, error)
	// InTx runs fn in one transaction: commit when it returns nil, roll back otherwise.
	InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
}

// Tx is a command's transaction: its changes and its audit record commit together.
type Tx interface {
	// InsertOwnerIfMissing inserts o unless an owner exists; created tells which happened. Safe
	// when two instances start at once: the singleton key lets only one row in.
	InsertOwnerIfMissing(ctx context.Context, o domain.Owner) (created bool, err error)
	// OwnerForUpdate returns the owner, locked until the transaction ends.
	OwnerForUpdate(ctx context.Context) (domain.Owner, error)
	// UpdateOwner writes display name, locale and updated_at.
	UpdateOwner(ctx context.Context, o domain.Owner) error
	// InsertToken stores a new token.
	InsertToken(ctx context.Context, t domain.Token) error
	// TokenForUpdate returns one of the owner's tokens, locked; ErrNotFound when it is not theirs.
	TokenForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Token, error)
	// RevokeToken sets revoked_at.
	RevokeToken(ctx context.Context, id uuid.UUID, at time.Time) error
	// Audit writes the command's audit record in this transaction.
	Audit(ctx context.Context, entry audit.Entry) error
}

// Audit actions and target types of the identity module.
const (
	ActionOwnerCreate = "identity.owner.create"
	ActionOwnerUpdate = "identity.owner.update"
	ActionTokenCreate = "identity.token.create"
	ActionTokenRevoke = "identity.token.revoke"

	TargetOwner = "identity.owner"
	TargetToken = "identity.personal_access_token"
)
