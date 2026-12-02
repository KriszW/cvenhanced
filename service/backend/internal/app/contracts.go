package app

import (
	"context"

	jobscontract "github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/contract"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
	"go.uber.org/fx"
)

// The cross-module query contracts (D-29): contracts.Candidate and contracts.Tailoring are
// provided by their modules; the jobs module predates internal/platform/contracts, so its reader
// (jobs/contract.Reader) and tracker (jobs/contract.Tracker) are adapted here, the only place
// that imports them. Tailoring reads Candidate and Jobs; autofill reads all three; listings reads
// Candidate and JobsTracker.
var contractAdapters = fx.Provide(JobsContract, JobsTrackerContract)

// JobsTrackerContract adapts the jobs module's Discover importer to contracts.JobsTracker.
func JobsTrackerContract(t *jobscontract.Tracker) contracts.JobsTracker { return t }

// JobsContract adapts the jobs module's reader to contracts.Jobs (tailoring and autofill read
// listings through it).
func JobsContract(r *jobscontract.Reader) contracts.Jobs { return jobsAdapter{r: r} }

type jobsAdapter struct{ r *jobscontract.Reader }

func (a jobsAdapter) Listing(ctx context.Context, ownerID, listingID uuid.UUID) (contracts.JobListing, error) {
	l, err := a.r.Listing(ctx, ownerID, listingID)
	if err != nil {
		return contracts.JobListing{}, err
	}
	out := contracts.JobListing{
		ID: l.ID, Title: l.Title, Company: l.Company, Location: l.Location, EmploymentType: l.EmploymentType,
		WorkplaceType: l.WorkplaceType, SalaryText: l.SalaryText, DescriptionText: l.DescriptionText,
		Requirements: l.Requirements, NiceToHave: l.NiceToHave, Responsibilities: l.Responsibilities, Benefits: l.Benefits,
		ExtraInfo: make([]contracts.JobListingFact, 0, len(l.ExtraInfo)), Language: l.Language, URL: l.URL, ApplyURL: l.ApplyURL,
		Status: l.Status,
	}
	for _, f := range l.ExtraInfo {
		out.ExtraInfo = append(out.ExtraInfo, contracts.JobListingFact{Label: f.Label, Value: f.Value})
	}
	return out, nil
}
