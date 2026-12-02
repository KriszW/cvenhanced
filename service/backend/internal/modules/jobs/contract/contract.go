// Package contract is the jobs module's read contract for the other modules: what the tailoring
// module needs of a listing. Modules never import each other, so the composition root
// (internal/app) adapts Reader to the port the consuming module declares; only internal/app
// imports this package.
package contract

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// ExtraInfo is a labelled fact of the listing (labels as the page or JSON-LD gave them).
type ExtraInfo struct {
	Label string
	Value string
}

// Listing is what tailoring reads of a job listing: what it asks for and in which language.
// Empty strings mean unknown; lists are never nil.
type Listing struct {
	ID               uuid.UUID
	Title            string
	Company          string
	Location         string
	EmploymentType   string
	WorkplaceType    string
	SalaryText       string
	DescriptionText  string
	Requirements     []string
	NiceToHave       []string
	Responsibilities []string
	Benefits         []string
	ExtraInfo        []ExtraInfo
	// Language is the BCP 47 tag of the listing's language (D-12: a tailored CV defaults to it).
	Language string
	URL      string
	ApplyURL string
	// Status is the tracker status (saved, applied, …).
	Status string
}

// Reader answers the contract.
type Reader struct {
	query cqrs.Handler[key, Listing]
}

type key struct{ ownerID, listingID uuid.UUID }

// NewReader returns the reader over the module's store.
func NewReader(s store.Store) *Reader {
	return &Reader{query: cqrs.Query("jobs.listing_for_tailoring", func(ctx context.Context, k key) (Listing, error) {
		l, err := s.Listing(ctx, k.ownerID, k.listingID)
		if errors.Is(err, store.ErrNotFound) {
			return Listing{}, apierrors.ListingNotFound.Err()
		}
		if err != nil {
			return Listing{}, err
		}
		return fromDomain(l), nil
	})}
}

// Listing returns one of the owner's listings. A listing that does not exist or is not the
// owner's is the catalogue error LISTING_NOT_FOUND (*apierrors.Error), which a slice may return
// as it is.
func (r *Reader) Listing(ctx context.Context, ownerID, listingID uuid.UUID) (Listing, error) {
	return r.query(ctx, key{ownerID: ownerID, listingID: listingID})
}

func fromDomain(l domain.Listing) Listing {
	out := Listing{
		ID: l.ID, Title: l.Title, Company: l.Company, Location: l.Location, EmploymentType: l.EmploymentType,
		WorkplaceType: l.WorkplaceType, SalaryText: l.SalaryText, DescriptionText: l.DescriptionText,
		Requirements: list(l.Requirements), NiceToHave: list(l.NiceToHave), Responsibilities: list(l.Responsibilities),
		Benefits: list(l.Benefits), ExtraInfo: make([]ExtraInfo, 0, len(l.ExtraInfo)), Language: l.Language,
		URL: l.URL, ApplyURL: l.ApplyURL, Status: string(l.Status),
	}
	for _, e := range l.ExtraInfo {
		out.ExtraInfo = append(out.ExtraInfo, ExtraInfo{Label: e.Label, Value: e.Value})
	}
	return out
}

func list(items []string) []string {
	out := make([]string, len(items))
	copy(out, items)
	return out
}
