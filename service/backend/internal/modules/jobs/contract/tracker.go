package contract

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
)

// Tracker imports discovered listings into the jobs module's tracker for internal/app's
// contracts.JobsTracker adapter.
type Tracker struct {
	command cqrs.Handler[trackInput, contracts.TrackedListingResult]
}

type trackInput struct {
	ownerID uuid.UUID
	listing contracts.TrackedListingInput
}

// NewTracker builds a Discover-to-Jobs importer over store.
func NewTracker(s store.Store, clock func() time.Time, newID func() uuid.UUID, m metrics.Metrics) *Tracker {
	return &Tracker{command: cqrs.Command("jobs.track_from_discover", func(ctx context.Context, in trackInput) (contracts.TrackedListingResult, error) {
		var out contracts.TrackedListingResult
		var err error
		for attempt := range 2 {
			out, err = trackOnce(ctx, s, clock, newID, in.ownerID, in.listing)
			if !errors.Is(err, store.ErrDuplicate) || attempt == 1 {
				break
			}
		}
		if err != nil {
			return contracts.TrackedListingResult{}, err
		}
		m.Captured(ctx, domain.SourceDiscover, out.Created)
		return out, nil
	})}
}

// TrackFromDiscover idempotently imports a discovered listing into the owner's job tracker.
func (t *Tracker) TrackFromDiscover(ctx context.Context, ownerID uuid.UUID, in contracts.TrackedListingInput) (contracts.TrackedListingResult, error) {
	return t.command(ctx, trackInput{ownerID: ownerID, listing: in})
}

func trackOnce(ctx context.Context, s store.Store, clock func() time.Time, newID func() uuid.UUID, ownerID uuid.UUID, in contracts.TrackedListingInput) (contracts.TrackedListingResult, error) {
	now := domain.Now(clock)
	c := toCapture(in, now)
	var out contracts.TrackedListingResult
	err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		keys := domain.AddressKeys(c.URL, "")
		if len(keys) > 0 {
			existing, err := tx.FindByKeysForUpdate(ctx, ownerID, keys, domain.DedupeKey(c.URL, ""), uuid.Nil)
			switch {
			case err == nil:
				out = contracts.TrackedListingResult{
					JobsListingID: existing.ID,
					Created:       false,
					Status:        string(existing.Status),
				}
				merged, changed := domain.Merge(existing, c)
				if len(changed) == 0 {
					return nil
				}
				merged.UpdatedAt = now
				if err := tx.UpdateListing(ctx, merged); err != nil {
					return err
				}
				return tx.Audit(ctx, audit.Entry{
					Action:     store.ActionListingMerge,
					TargetType: store.TargetListing,
					TargetID:   merged.ID.String(),
					After:      map[string]any{"snapshot": merged.Snapshot(), "changed_fields": changed, "discover_id": in.DiscoverID.String()},
				})
			case !errors.Is(err, store.ErrNotFound):
				return err
			}
		}

		l := domain.NewFromCapture(c, domain.Listing{
			ID:        newID(),
			OwnerID:   ownerID,
			CreatedAt: now,
			UpdatedAt: now,
		})
		if err := tx.InsertListing(ctx, l); err != nil {
			return err
		}
		first := domain.StatusChange{
			ID:         newID(),
			ListingID:  l.ID,
			OwnerID:    ownerID,
			To:         l.Status,
			At:         now,
			RecordedAt: now,
			Origin:     domain.OriginManual,
		}
		if err := tx.InsertStatusChange(ctx, first); err != nil {
			return err
		}
		out = contracts.TrackedListingResult{
			JobsListingID: l.ID,
			Created:       true,
			Status:        string(l.Status),
		}
		return tx.Audit(ctx, audit.Entry{
			Action:     store.ActionListingCreate,
			TargetType: store.TargetListing,
			TargetID:   l.ID.String(),
			After:      map[string]any{"snapshot": l.Snapshot(), "discover_id": in.DiscoverID.String()},
		})
	})
	return out, err
}

func toCapture(in contracts.TrackedListingInput, now time.Time) domain.Capture {
	pageURL := strings.TrimSpace(in.URL)
	if !domain.IsHTTPURL(pageURL) || domain.Len(pageURL) > domain.MaxURL {
		pageURL = ""
	}
	extra := make([]domain.ExtraInfo, 0, len(in.ExtraInfo))
	for _, item := range in.ExtraInfo {
		extra = append(extra, domain.ExtraInfo{Label: item.Label, Value: item.Value})
	}
	desc := domain.UncappedText(in.DescriptionText)
	if domain.Len(desc) > domain.MaxDescription {
		desc = domain.CleanText(desc, domain.MaxDescription)
	}
	lang := domain.CleanLine(in.Language, domain.MaxLanguage)
	if lang != "" && !domain.ValidLanguage(lang) {
		lang = ""
	}
	workplace := domain.CleanLine(in.WorkplaceType, domain.MaxField)
	switch workplace {
	case "onsite", "hybrid", "remote":
	default:
		workplace = ""
	}
	return domain.Capture{
		URL:        pageURL,
		Source:     domain.SourceDiscover,
		Detection:  domain.DetectionDiscover,
		Confidence: 1,
		CapturedAt: now,
		Content: domain.Content{
			Title:            domain.CleanLine(in.Title, domain.MaxField),
			Company:          domain.CleanLine(in.Company, domain.MaxField),
			Location:         domain.CleanLine(in.Location, domain.MaxField),
			EmploymentType:   domain.CleanLine(in.EmploymentType, domain.MaxField),
			WorkplaceType:    workplace,
			SalaryText:       domain.CleanLine(in.SalaryText, domain.MaxField),
			DescriptionText:  desc,
			Requirements:     []string{},
			NiceToHave:       []string{},
			Responsibilities: []string{},
			Benefits:         []string{},
			ExtraInfo:        domain.CleanExtraInfo(extra),
			Language:         lang,
			PostedAt:         in.PostedAt,
		},
	}
}
