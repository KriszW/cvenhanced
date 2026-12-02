// Package deleteimportfiles is the background command that deletes uploaded CV files 7 days after
// their upload (they are personal data; domain.ImportFileRetention). The import and its draft stay,
// marked file_deleted_at. Safe to run twice and alongside another instance: each import is claimed
// with a lock that others skip, and a file that is gone already counts as deleted (a run that
// deleted the file but could not record it is finished by the next one). Audited as
// candidate.cv.import.file_delete (no actor: the service did it).
package deleteimportfiles

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
)

// Deps are what the command needs.
type Deps struct {
	Store   store.Store
	Blobs   blobstore.Store
	Clock   func() time.Time
	Metrics metrics.Metrics
}

// Cleaner deletes expired files.
type Cleaner struct {
	next cqrs.Handler[struct{}, bool]
}

// New returns the cleaner.
func New(d Deps) *Cleaner {
	return &Cleaner{next: cqrs.Command("candidate.delete_import_files", func(ctx context.Context, _ struct{}) (bool, error) {
		now := domain.Now(d.Clock)
		deleted := false
		err := d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			imp, err := tx.ClaimImportFile(ctx, now.Add(-domain.ImportFileRetention))
			if err != nil {
				return err
			}
			if err := d.Blobs.Delete(ctx, imp.BlobKey); err != nil && !errors.Is(err, blobstore.ErrNotFound) {
				return err
			}
			imp.FileDeletedAt = &now
			if err := tx.UpdateImport(ctx, imp); err != nil {
				return err
			}
			deleted = true
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionImportFileDelete, TargetType: store.TargetImport, TargetID: imp.ID.String(),
				After: map[string]any{"file_deleted": true, "uploaded_at": imp.CreatedAt},
			})
		})
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if deleted {
			d.Metrics.ImportFileDeleted(ctx)
		}
		return true, nil
	})}
}

// Next deletes the oldest expired file; false when there was none.
func (c *Cleaner) Next(ctx context.Context) (bool, error) { return c.next(ctx, struct{}{}) }

// Run deletes every expired file.
func (c *Cleaner) Run(ctx context.Context) error {
	for {
		ok, err := c.Next(ctx)
		if err != nil || !ok {
			return err
		}
	}
}
