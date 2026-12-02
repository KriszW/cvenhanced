// Package store is the autofill module's storage, shared by its slices: fill plans and the answer
// library in schema `autofill`, and the audit records of its commands. Store is implemented by
// Postgres (production) and storetest.Memory (handler tests).
package store

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Errors of the store.
var (
	// ErrNotFound: the record does not exist or is not the owner's.
	ErrNotFound = errors.New("not found")
	// ErrDuplicate: another active answer of the owner has the same question key.
	ErrDuplicate = errors.New("duplicate question")
)

// MaxPlanningAnswers bounds how many saved answers a plan compares the questions with.
const MaxPlanningAnswers = 5000

// Store reads outside a transaction and opens transactions for commands.
type Store interface {
	// ActiveAnswers returns the owner's active answers (at most MaxPlanningAnswers, newest first).
	ActiveAnswers(ctx context.Context, ownerID uuid.UUID) ([]domain.Answer, error)
	// ListAnswers returns up to limit of the owner's active answers, newest first (created_at,
	// id), after the cursor when one is given, whose question or answer contains every word
	// (folded).
	ListAnswers(ctx context.Context, ownerID uuid.UUID, words []string, before *paging.Cursor, limit int) ([]domain.Answer, error)
	// InTx runs fn in one transaction: commit when it returns nil, roll back otherwise.
	InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
}

// Tx is a command's transaction: its changes and its audit record commit together.
type Tx interface {
	// InsertPlan stores a fill plan.
	InsertPlan(ctx context.Context, p domain.Plan) error
	// MarkAnswersUsed counts one more use of each of the owner's answers.
	MarkAnswersUsed(ctx context.Context, ownerID uuid.UUID, ids []uuid.UUID, at time.Time) error
	// AnswerForUpdate returns one of the owner's answers (active or retired), locked;
	// ErrNotFound when it is not theirs.
	AnswerForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Answer, error)
	// ActiveAnswerByKeyForUpdate returns the owner's active answer with a question key, locked;
	// ErrNotFound when there is none.
	ActiveAnswerByKeyForUpdate(ctx context.Context, ownerID uuid.UUID, key string) (domain.Answer, error)
	// InsertAnswer stores a new answer; ErrDuplicate when an active one has its key.
	InsertAnswer(ctx context.Context, a domain.Answer) error
	// UpdateAnswer writes every changeable field of an answer; ErrDuplicate when another active
	// one has its key.
	UpdateAnswer(ctx context.Context, a domain.Answer) error
	// Audit writes the command's audit record in this transaction.
	Audit(ctx context.Context, entry audit.Entry) error
}

// Audit actions and target types of the autofill module.
const (
	ActionPlanCreate   = "autofill.plan.create"
	ActionAnswerCreate = "autofill.answer.create"
	ActionAnswerUpdate = "autofill.answer.update"
	ActionAnswerRetire = "autofill.answer.retire"
	ActionAnswersLearn = "autofill.answers.learn"
	TargetPlan         = "autofill.plan"
	TargetAnswer       = "autofill.answer"
)
