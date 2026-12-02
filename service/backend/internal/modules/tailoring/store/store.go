// Package store is the tailoring module's storage, shared by its slices and its background job:
// tailorings, cover letters and their earlier texts, and interview preparations in schema
// `tailoring`, and the audit records of its commands. Store is implemented by Postgres
// (production) and storetest.Memory (handler tests).
package store

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// ErrNotFound is returned when a looked-up record does not exist (or is not the owner's).
var ErrNotFound = errors.New("not found")

// Store reads outside a transaction, claims the job's work and opens transactions for commands.
type Store interface {
	// Tailoring returns one of the owner's tailorings; ErrNotFound when it is not theirs.
	Tailoring(ctx context.Context, ownerID, id uuid.UUID) (domain.Tailoring, error)
	// CoverLetter returns the cover letter of one of the owner's tailorings; ErrNotFound without one.
	CoverLetter(ctx context.Context, ownerID, tailoringID uuid.UUID) (domain.CoverLetter, error)
	// ListTailorings returns up to limit of the owner's tailorings (of one listing when listingID is
	// set), newest first (created_at, id), after the cursor when one is given.
	ListTailorings(ctx context.Context, ownerID uuid.UUID, listingID *uuid.UUID, before *paging.Cursor, limit int) ([]domain.Summary, error)
	// LatestReady returns the newest ready tailoring of one of the owner's listings; ErrNotFound
	// when it has none.
	LatestReady(ctx context.Context, ownerID, listingID uuid.UUID) (domain.Tailoring, error)
	// ClaimTailorings reserves up to limit due tailorings for one run until leaseUntil: pending ones
	// whose next attempt is due, and running ones whose lease ran out (their run died). Each comes
	// back running, with its attempts counted up. Rows another run holds are skipped (SKIP LOCKED).
	ClaimTailorings(ctx context.Context, now, leaseUntil time.Time, limit int) ([]domain.Tailoring, error)
	// ClaimCoverLetters does the same for cover letters.
	ClaimCoverLetters(ctx context.Context, now, leaseUntil time.Time, limit int) ([]domain.CoverLetter, error)
	// LatestPrep returns the newest interview preparation of one of the owner's tailorings;
	// ErrNotFound when it has none.
	LatestPrep(ctx context.Context, ownerID, tailoringID uuid.UUID) (domain.InterviewPrep, error)
	// PrepVersion returns one version of a tailoring's interview preparation; ErrNotFound without it.
	PrepVersion(ctx context.Context, ownerID, tailoringID uuid.UUID, version int) (domain.InterviewPrep, error)
	// LatestReadyPrep returns the newest ready interview preparation of a tailoring; ErrNotFound
	// when none is ready.
	LatestReadyPrep(ctx context.Context, ownerID, tailoringID uuid.UUID) (domain.InterviewPrep, error)
	// ListPrepVersions returns up to limit versions of a tailoring's interview preparation, newest
	// first (created_at, id), after the cursor when one is given.
	ListPrepVersions(ctx context.Context, ownerID, tailoringID uuid.UUID, before *paging.Cursor, limit int) ([]domain.PrepVersion, error)
	// ClaimPreps reserves due interview preparations for one run, like ClaimTailorings.
	ClaimPreps(ctx context.Context, now, leaseUntil time.Time, limit int) ([]domain.InterviewPrep, error)
	// InTx runs fn in one transaction: commit when it returns nil, roll back otherwise.
	InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
}

// Tx is a command's (or the job's) transaction: its changes and its audit record commit together.
type Tx interface {
	// InsertTailoring stores a new tailoring.
	InsertTailoring(ctx context.Context, t domain.Tailoring) error
	// TailoringForUpdate returns a tailoring, locked until the transaction ends; ErrNotFound when
	// there is none with this id (ownerID uuid.Nil: any owner, for the job).
	TailoringForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Tailoring, error)
	// UpdateTailoring writes every changeable field of a tailoring.
	UpdateTailoring(ctx context.Context, t domain.Tailoring) error
	// CoverLetterForUpdate returns a tailoring's cover letter, locked; ErrNotFound without one.
	CoverLetterForUpdate(ctx context.Context, tailoringID uuid.UUID) (domain.CoverLetter, error)
	// SaveCoverLetter inserts or replaces a tailoring's cover letter.
	SaveCoverLetter(ctx context.Context, c domain.CoverLetter) error
	// InsertLetterRevision keeps an earlier text of a cover letter.
	InsertLetterRevision(ctx context.Context, r domain.LetterRevision) error
	// LatestPrepForUpdate returns a tailoring's newest interview preparation, locked; ErrNotFound
	// without one.
	LatestPrepForUpdate(ctx context.Context, tailoringID uuid.UUID) (domain.InterviewPrep, error)
	// PrepForUpdate returns an interview preparation by id, locked; ErrNotFound when the tailoring
	// has none with this id (ownerID uuid.Nil and tailoringID uuid.Nil: any, for the job).
	PrepForUpdate(ctx context.Context, ownerID, tailoringID, id uuid.UUID) (domain.InterviewPrep, error)
	// PrepWithQuestionForUpdate returns the interview preparation of a tailoring that has the
	// question, locked; ErrNotFound when none has it.
	PrepWithQuestionForUpdate(ctx context.Context, ownerID, tailoringID, questionID uuid.UUID) (domain.InterviewPrep, error)
	// InsertPrep stores a new interview preparation.
	InsertPrep(ctx context.Context, p domain.InterviewPrep) error
	// UpdatePrep writes every changeable field of an interview preparation.
	UpdatePrep(ctx context.Context, p domain.InterviewPrep) error
	// Audit writes the command's audit record in this transaction.
	Audit(ctx context.Context, entry audit.Entry) error
}

// Audit actions and target types of the tailoring module.
const (
	ActionCreate         = "tailoring.tailoring.create"
	ActionRetry          = "tailoring.tailoring.retry"
	ActionComplete       = "tailoring.tailoring.complete"
	ActionDocumentSave   = "tailoring.document.save"
	ActionLetterCreate   = "tailoring.cover_letter.create"
	ActionLetterComplete = "tailoring.cover_letter.complete"
	ActionLetterSave     = "tailoring.cover_letter.save"
	TargetTailoring      = "tailoring.tailoring"
	TargetCoverLetter    = "tailoring.cover_letter"

	ActionPrepCreate        = "tailoring.interview_prep.create"
	ActionPrepComplete      = "tailoring.interview_prep.complete"
	ActionPrepNotesSave     = "tailoring.interview_prep.notes.save"
	ActionPrepChecklistSave = "tailoring.interview_prep.checklist.save"
	TargetInterviewPrep     = "tailoring.interview_prep"
)
