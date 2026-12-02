// Package store is the candidate module's storage, shared by its slices: the main CV, its
// revisions and photos and the application profile in schema `candidate`, and the audit records of
// its commands. Store is implemented by Postgres (production) and storetest.Memory (handler tests).
package store

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// ErrNotFound is returned when a looked-up record does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when another writer got there first (the main CV was created meanwhile).
var ErrConflict = errors.New("conflict")

// Store reads outside a transaction and opens transactions for commands.
type Store interface {
	// MainCV returns the owner's main CV; ErrNotFound while none is saved.
	MainCV(ctx context.Context, ownerID uuid.UUID) (domain.MainCV, error)
	// Photo returns one of the owner's photos, retired or not; ErrNotFound when it is not theirs.
	Photo(ctx context.Context, ownerID, photoID uuid.UUID) (domain.Photo, error)
	// ListRevisions returns up to limit revisions of the owner, most recently replaced first
	// (replaced_at, id), after the cursor when one is given.
	ListRevisions(ctx context.Context, ownerID uuid.UUID, before *paging.Cursor, limit int) ([]domain.RevisionSummary, error)
	// Profile returns the owner's application profile; ErrNotFound while none is saved.
	Profile(ctx context.Context, ownerID uuid.UUID) (domain.Profile, error)
	// Import returns one of the owner's CV imports; ErrNotFound when it is not theirs.
	Import(ctx context.Context, ownerID, id uuid.UUID) (domain.Import, error)
	// ListImports returns up to limit imports of the owner, newest first (created_at, id), after
	// the cursor when one is given.
	ListImports(ctx context.Context, ownerID uuid.UUID, before *paging.Cursor, limit int) ([]domain.ImportSummary, error)
	// LatestSuggestionRun returns the owner's most recent analysis; ErrNotFound before the first.
	LatestSuggestionRun(ctx context.Context, ownerID uuid.UUID) (domain.SuggestionRun, error)
	// InTx runs fn in one transaction: commit when it returns nil, roll back otherwise.
	InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
}

// Tx is a command's transaction: its changes and its audit record commit together.
type Tx interface {
	// MainCVForUpdate returns the owner's main CV, locked until the transaction ends;
	// ErrNotFound while none is saved.
	MainCVForUpdate(ctx context.Context, ownerID uuid.UUID) (domain.MainCV, error)
	// InsertMainCV stores the first main CV; ErrConflict when one exists already.
	InsertMainCV(ctx context.Context, cv domain.MainCV) error
	// UpdateMainCV writes document, revision and updated_at.
	UpdateMainCV(ctx context.Context, cv domain.MainCV) error
	// InsertRevision keeps an earlier version.
	InsertRevision(ctx context.Context, r domain.Revision) error
	// Revision returns one of the owner's revisions; ErrNotFound when it is not theirs.
	Revision(ctx context.Context, ownerID, id uuid.UUID) (domain.Revision, error)
	// PhotoExists reports whether the owner has a photo with this id (retired or not).
	PhotoExists(ctx context.Context, ownerID, photoID uuid.UUID) (bool, error)
	// InsertPhoto stores a new photo's record.
	InsertPhoto(ctx context.Context, p domain.Photo) error
	// RetirePhotos retires the owner's photos that are not retired, except keep.
	RetirePhotos(ctx context.Context, ownerID, keep uuid.UUID, at time.Time) error
	// ProfileForUpdate returns the owner's profile, locked; ErrNotFound while none is saved.
	ProfileForUpdate(ctx context.Context, ownerID uuid.UUID) (domain.Profile, error)
	// UpsertProfile inserts or replaces the profile.
	UpsertProfile(ctx context.Context, p domain.Profile) error
	// InsertImport stores a new CV import.
	InsertImport(ctx context.Context, imp domain.Import) error
	// ImportForUpdate returns one of the owner's imports, locked; ErrNotFound when it is not theirs.
	ImportForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Import, error)
	// UpdateImport writes an import's mutable fields.
	UpdateImport(ctx context.Context, imp domain.Import) error
	// ClaimImport locks the oldest pending import whose lease is free or ran out (others' locked
	// rows are skipped) and leases it until `until` (attempts + 1); ErrNotFound when there is none.
	ClaimImport(ctx context.Context, now, until time.Time) (domain.Import, error)
	// ClaimImportFile locks an import uploaded before `before` whose file is still kept (others'
	// locked rows are skipped); ErrNotFound when there is none.
	ClaimImportFile(ctx context.Context, before time.Time) (domain.Import, error)
	// InsertSuggestionRun stores a new analysis.
	InsertSuggestionRun(ctx context.Context, run domain.SuggestionRun) error
	// SuggestionRunForUpdate returns one of the owner's analyses, locked; ErrNotFound when it is not
	// theirs.
	SuggestionRunForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.SuggestionRun, error)
	// UpdateSuggestionRun writes an analysis's mutable fields.
	UpdateSuggestionRun(ctx context.Context, run domain.SuggestionRun) error
	// ClaimSuggestionRun locks the oldest analysis whose AI part is pending and whose lease is free
	// or ran out (others' locked rows are skipped) and leases it until `until` (attempts + 1);
	// ErrNotFound when there is none.
	ClaimSuggestionRun(ctx context.Context, now, until time.Time) (domain.SuggestionRun, error)
	// Audit writes the command's audit record in this transaction.
	Audit(ctx context.Context, entry audit.Entry) error
}

// Audit actions and target types of the candidate module.
const (
	ActionCVSave      = "candidate.cv.save"
	ActionCVRestore   = "candidate.cv.restore"
	ActionPhotoUpload = "candidate.cv.photo.upload"
	ActionPhotoRemove = "candidate.cv.photo.remove"
	ActionProfileSave = "candidate.profile.save"
	TargetMainCV      = "candidate.main_cv"
	TargetProfile     = "candidate.application_profile"

	ActionImportCreate     = "candidate.cv.import.create"
	ActionImportProcess    = "candidate.cv.import.process"
	ActionImportApply      = "candidate.cv.import.apply"
	ActionImportDiscard    = "candidate.cv.import.discard"
	ActionImportFileDelete = "candidate.cv.import.file_delete"
	TargetImport           = "candidate.cv_import"

	ActionSuggestionsCreate  = "candidate.cv.suggestions.create"
	ActionSuggestionsProcess = "candidate.cv.suggestions.process"
	ActionSuggestionAccept   = "candidate.cv.suggestion.accept"
	ActionSuggestionDismiss  = "candidate.cv.suggestion.dismiss"
	TargetSuggestionRun      = "candidate.cv_suggestion_run"
)

// Change is a new main CV document and how it came to be.
type Change struct {
	OwnerID  uuid.UUID
	Document cvdoc.Document
	// Expected is the revision the caller loaded (0: none saved); nil skips the check.
	Expected *int
	Now      time.Time
	NewID    func() uuid.UUID
}

// Replaced is the outcome of Replace.
type Replaced struct {
	CV domain.MainCV
	// Previous is the revision the CV had before (0 when it was created).
	Previous int
	// RevisionID is the id of the revision row that keeps the previous document (Nil when created).
	RevisionID uuid.UUID
}

// ErrStale is returned by Replace when the stored revision is not the expected one; Current is
// the stored revision.
type ErrStale struct{ Current int }

func (e ErrStale) Error() string { return "the main CV has another revision" }

// Replace makes c.Document the owner's main CV in tx: the current one (when there is one) is
// kept as a revision, the revision increases by one. With an expected revision it fails with
// ErrStale when another one is stored.
func Replace(ctx context.Context, tx Tx, c Change) (Replaced, error) {
	cur, err := tx.MainCVForUpdate(ctx, c.OwnerID)
	switch {
	case errors.Is(err, ErrNotFound):
		if c.Expected != nil && *c.Expected != 0 {
			return Replaced{}, ErrStale{Current: 0}
		}
		cv := domain.MainCV{OwnerID: c.OwnerID, Document: c.Document, Revision: 1, CreatedAt: c.Now, UpdatedAt: c.Now}
		if err := tx.InsertMainCV(ctx, cv); err != nil {
			if errors.Is(err, ErrConflict) {
				return Replaced{}, ErrStale{Current: -1}
			}
			return Replaced{}, err
		}
		return Replaced{CV: cv}, nil
	case err != nil:
		return Replaced{}, err
	}
	if c.Expected != nil && *c.Expected != cur.Revision {
		return Replaced{}, ErrStale{Current: cur.Revision}
	}
	rev := domain.Revision{ID: c.NewID(), OwnerID: c.OwnerID, Revision: cur.Revision, Document: cur.Document,
		SavedAt: cur.UpdatedAt, ReplacedAt: c.Now}
	if err := tx.InsertRevision(ctx, rev); err != nil {
		return Replaced{}, err
	}
	cv := domain.MainCV{OwnerID: c.OwnerID, Document: c.Document, Revision: cur.Revision + 1, CreatedAt: cur.CreatedAt, UpdatedAt: c.Now}
	if err := tx.UpdateMainCV(ctx, cv); err != nil {
		return Replaced{}, err
	}
	return Replaced{CV: cv, Previous: cur.Revision, RevisionID: rev.ID}, nil
}
