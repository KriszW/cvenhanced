// Package tracklisting is the command slice behind POST /api/v1/discover/listings/{id}/track:
// it imports a discovered job listing into CVEnhanced's application tracker through
// contracts.JobsTracker, marks unmarked listings as saved, and audits the action.
package tracklisting

import (
	"context"
	"errors"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
)

// Action is the audit action recorded when a discovered listing is sent to the tracker.
const Action = "listings.listing.track"

// Reader reads one discovered listing (store.GetListing on the pool).
type Reader func(ctx context.Context, id uuid.UUID, user string) (store.Listing, error)

// MarkSaved marks an unmarked discovered listing as saved and audits the track action.
type MarkSaved func(ctx context.Context, user string, id, jobsID uuid.UUID, created bool, status string) error

type input struct {
	ownerID uuid.UUID
	id      uuid.UUID
}

// Handler implements the trackDiscoverListing operation.
type Handler struct {
	command cqrs.Handler[input, api.DiscoverTrackResult]
}

// New builds the slice over read, tracker and saveMark.
func New(read Reader, cat views.Catalog, tracker contracts.JobsTracker, saveMark MarkSaved) Handler {
	return Handler{command: cqrs.Command("listings.tracklisting", func(ctx context.Context, in input) (api.DiscoverTrackResult, error) {
		l, err := read(ctx, in.id, in.ownerID.String())
		if errors.Is(err, store.ErrNotFound) {
			return api.DiscoverTrackResult{}, apierrors.DiscoverListingNotFound.Err()
		}
		if err != nil {
			return api.DiscoverTrackResult{}, err
		}
		if tracker == nil {
			return api.DiscoverTrackResult{}, apierrors.Internal.Err()
		}
		res, err := tracker.TrackFromDiscover(ctx, in.ownerID, ToTrackedInput(l, cat))
		if err != nil {
			return api.DiscoverTrackResult{}, err
		}
		if saveMark != nil {
			if err := saveMark(ctx, in.ownerID.String(), in.id, res.JobsListingID, res.Created, res.Status); err != nil {
				return api.DiscoverTrackResult{}, err
			}
		}
		return api.DiscoverTrackResult{
			Created:       res.Created,
			JobsListingId: res.JobsListingID,
			Status:        api.ListingStatus(res.Status),
		}, nil
	})}
}

// TrackDiscoverListing answers the operation.
func (h Handler) TrackDiscoverListing(ctx context.Context, req api.TrackDiscoverListingRequestObject) (api.TrackDiscoverListingResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	u := auth.Current(ctx)
	if u == nil {
		return nil, apierrors.LoginRequired.Err()
	}
	ownerID, err := uuid.Parse(u.Id)
	if err != nil {
		return nil, apierrors.LoginRequired.Err()
	}
	res, err := h.command(ctx, input{ownerID: ownerID, id: req.Id})
	if err != nil {
		return nil, err
	}
	if res.Created {
		return api.TrackDiscoverListing201JSONResponse(res), nil
	}
	return api.TrackDiscoverListing200JSONResponse(res), nil
}

// ToTrackedInput translates a discovered listing into the clean jobs tracker import contract.
func ToTrackedInput(l store.Listing, cat views.Catalog) contracts.TrackedListingInput {
	var pageURL string
	if len(l.Postings) > 0 {
		pageURL = l.Postings[0].URL
	}
	location := strings.TrimSpace(l.LocationText)
	if location == "" && len(l.Cities) > 0 {
		names := make([]string, 0, len(l.Cities))
		for _, c := range l.Cities {
			if c.Name != "" {
				names = append(names, c.Name)
			}
		}
		location = strings.Join(names, ", ")
	}
	var workplace string
	switch l.WorkMode {
	case extract.Remote, extract.Hybrid, extract.Onsite:
		workplace = string(l.WorkMode)
	}
	var employment string
	if l.EmploymentType != "" && l.EmploymentType != extract.EmploymentUnknown {
		employment = string(l.EmploymentType)
	}
	var language string
	if len(l.RequiredLanguages) == 1 {
		language = l.RequiredLanguages[0]
	}
	var postedAt *string
	_ = postedAt
	var extra []contracts.JobListingFact
	for _, p := range l.Postings {
		extra = append(extra, contracts.JobListingFact{Label: "Source", Value: cat.Name(p.Source)})
	}
	if len(l.Tech) > 0 {
		extra = append(extra, contracts.JobListingFact{Label: "Tech", Value: strings.Join(l.Tech, ", ")})
	}
	if l.Seniority != "" && l.Seniority != extract.SeniorityUnknown {
		extra = append(extra, contracts.JobListingFact{Label: "Seniority", Value: string(l.Seniority)})
	}
	in := contracts.TrackedListingInput{
		DiscoverID:      l.ID,
		URL:             pageURL,
		Title:           l.Title,
		Company:         l.Company,
		Location:        location,
		EmploymentType:  employment,
		WorkplaceType:   workplace,
		SalaryText:      l.SalaryText,
		DescriptionText: l.Description,
		ExtraInfo:       extra,
		Language:        language,
	}
	if !l.PostedAt.IsZero() {
		t := l.PostedAt.UTC()
		in.PostedAt = &t
	}
	return in
}
