// Package createtailoring is the command behind POST /api/v1/tailorings: start tailoring the saved
// main CV to one of the owner's listings. It stores a pending tailoring and answers at once (202);
// the background job (worker) does the AI work. Audited as tailoring.tailoring.create.
package createtailoring

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Deps are what the command needs.
type Deps struct {
	Store     store.Store
	AI        ai.Client
	Candidate contracts.Candidate
	Jobs      contracts.Jobs
	Clock     func() time.Time
	NewID     func() uuid.UUID
	// Kick wakes the background job.
	Kick func()
}

// Input is the command's input.
type Input struct {
	OwnerID            uuid.UUID
	ListingID          uuid.UUID
	Language           string
	Template           cvdoc.TemplateID
	TargetPages        int
	IncludeCoverLetter bool
}

// Handler answers createTailoring.
type Handler struct {
	command cqrs.Handler[Input, domain.Tailoring]
	kick    func()
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{kick: d.Kick, command: cqrs.Command("tailoring.create_tailoring", func(ctx context.Context, in Input) (domain.Tailoring, error) {
		if !domain.ValidTargetPages(in.TargetPages) {
			return domain.Tailoring{}, apierrors.Validation(apierrors.FieldError{
				Location: "body", Field: "/target_pages", Reason: "must be between 1 and 4",
			})
		}
		// Without a provider nothing is stored: the owner learns it at once, not from a failed job.
		if !d.AI.Configured() {
			return domain.Tailoring{}, apierrors.AINotConfigured.Err()
		}
		listing, err := d.Jobs.Listing(ctx, in.OwnerID, in.ListingID)
		if err != nil {
			return domain.Tailoring{}, err
		}
		cv, err := d.Candidate.CurrentCV(ctx, in.OwnerID)
		if errors.Is(err, contracts.ErrNoMainCV) {
			return domain.Tailoring{}, apierrors.TailoringMainCvMissing.Err()
		}
		if err != nil {
			return domain.Tailoring{}, err
		}
		language := in.Language
		if language == "" && cvdoc.ValidLanguage(listing.Language) {
			language = listing.Language // D-12: the listing's language by default
		}
		if language == "" {
			language = cv.Document.Layout.Language
		}
		template := in.Template
		if !template.Valid() {
			template = cv.Document.Layout.TemplateID
		}
		now := domain.Now(d.Clock)
		t := domain.Tailoring{
			ID: d.NewID(), OwnerID: in.OwnerID, ListingID: in.ListingID, ListingTitle: listing.Title, ListingCompany: listing.Company,
			Status: domain.StatusPending, Language: language, TemplateID: template, TargetPages: in.TargetPages,
			IncludeCoverLetter: in.IncludeCoverLetter,
			ChangeLog:          []domain.Change{}, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now,
		}
		err = d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if err := tx.InsertTailoring(ctx, t); err != nil {
				return err
			}
			after := map[string]any{"listing_id": t.ListingID.String(), "language": t.Language, "template_id": t.TemplateID,
				"include_cover_letter": t.IncludeCoverLetter, "status": t.Status}
			if t.TargetPages > 0 {
				after["target_pages"] = t.TargetPages
			}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionCreate, TargetType: store.TargetTailoring, TargetID: t.ID.String(),
				After: after})
		})
		return t, err
	})}
}

// Handle implements the createTailoring operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateTailoringRequestObject) (api.CreateTailoringResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "a listing is required"})
	}
	in := Input{OwnerID: ownerID, ListingID: req.Body.ListingId}
	if req.Body.Language != nil {
		in.Language = *req.Body.Language
	}
	if req.Body.TemplateId != nil {
		in.Template = *req.Body.TemplateId
	}
	if req.Body.TargetPages != nil {
		in.TargetPages = int(*req.Body.TargetPages)
	}
	if req.Body.IncludeCoverLetter != nil {
		in.IncludeCoverLetter = *req.Body.IncludeCoverLetter
	}
	t, err := h.command(ctx, in)
	if err != nil {
		return nil, err
	}
	if h.kick != nil {
		h.kick()
	}
	return api.CreateTailoring202JSONResponse(apimap.Tailoring(t, nil)), nil
}
