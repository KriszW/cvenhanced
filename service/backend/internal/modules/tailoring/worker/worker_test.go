package worker_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/worker"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
)

type stubCandidate struct{ cv contracts.MainCV }

func (s stubCandidate) CurrentCV(context.Context, uuid.UUID) (contracts.MainCV, error) {
	return s.cv, nil
}
func (s stubCandidate) CVPhoto(context.Context, uuid.UUID, uuid.UUID) (cvdoc.Photo, error) {
	return cvdoc.Photo{}, contracts.ErrPhotoNotFound
}
func (s stubCandidate) Profile(context.Context, uuid.UUID) (contracts.ProfileView, error) {
	return contracts.ProfileView{}, nil
}

type stubJobs struct{ listing contracts.JobListing }

func (s stubJobs) Listing(context.Context, uuid.UUID, uuid.UUID) (contracts.JobListing, error) {
	return s.listing, nil
}
func (s stubJobs) ListingByURL(context.Context, uuid.UUID, string) (contracts.JobListing, error) {
	return s.listing, nil
}

func makePending(ownerID, listingID uuid.UUID, targetPages int, now time.Time) domain.Tailoring {
	return domain.Tailoring{
		ID:            uuid.Must(uuid.NewV7()),
		OwnerID:       ownerID,
		ListingID:     listingID,
		Status:        domain.StatusPending,
		Language:      "en",
		TemplateID:    cvdoc.TemplateATSClassic,
		TargetPages:   targetPages,
		ChangeLog:     []domain.Change{},
		NextAttemptAt: now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

func testListing() contracts.JobListing {
	return contracts.JobListing{
		ID: uuid.Must(uuid.NewV7()), Title: "Senior Go Engineer", Company: "Example Systems Kft.", Language: "en",
		Requirements: []string{"Go", "PostgreSQL", "Rust"}, DescriptionText: "Senior Go Engineer building payment services.",
	}
}

func TestWorkerCondensesWhenPDFExceedsTargetPages(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	main := cvdoc.Sample()
	listing := testListing()
	ownerID := uuid.Must(uuid.NewV7())

	// Pass 1 keeps all 3 work items (measured as 4 pages).
	pass1 := aitask.Echo(main)
	pass1.Match = aitask.MatchOut{
		Score:           82,
		MatchedKeywords: []string{"Go", "PostgreSQL"},
		MissingKeywords: []string{"Rust"},
		RequirementCoverage: []aitask.CoverageOut{{
			Requirement:     "Go",
			Covered:         true,
			EvidenceItemIDs: []string{main.Work[0].ID.String()},
		}},
		Notes: []string{"Strong Go match."},
	}
	// Pass 2 trims to 1 work item (measured as 2 pages), and tries to sneak in an invented number
	// (99%) that the honesty check must revert against the original main CV.
	pass2 := aitask.Echo(main)
	pass2.Work = pass2.Work[:1]
	pass2.Work[0].Highlights = []string{"Introduced contract-first APIs, cutting latency by 99%."}
	pass2.Match = aitask.MatchOut{Score: 50, MatchedKeywords: []string{"Go"}, MissingKeywords: []string{"Rust"}, RequirementCoverage: []aitask.CoverageOut{}, Notes: []string{}}

	fake := aitest.NewFake().Script(aitask.TaskTailor, aitest.JSON(pass1), aitest.JSON(pass2))

	mem := storetest.New()
	tl := makePending(ownerID, listing.ID, 2, now)
	mem.Put(tl)

	var measureCalls atomic.Int32
	w := worker.New(worker.Deps{
		Store:     mem,
		AI:        fake,
		Candidate: stubCandidate{cv: contracts.MainCV{Document: main, Revision: 3}},
		Jobs:      stubJobs{listing: listing},
		PageCounter: func(_ context.Context, _ domain.Tailoring, d cvdoc.Document) (int, error) {
			measureCalls.Add(1)
			if len(d.Work) > 1 {
				return 4, nil
			}
			return 2, nil
		},
		Clock:   func() time.Time { return now },
		NewID:   func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
		Metrics: metrics.New(noop.NewMeterProvider().Meter("")),
	})

	if err := w.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got, err := mem.Tailoring(context.Background(), ownerID, tl.ID)
	if err != nil {
		t.Fatalf("Tailoring: %v", err)
	}
	if got.Status != domain.StatusReady {
		t.Fatalf("status = %s, want ready", got.Status)
	}
	if got.PageCount != 2 || got.TargetPages != 2 {
		t.Fatalf("pageCount=%d targetPages=%d, want 2/2", got.PageCount, got.TargetPages)
	}
	if got.Document == nil || len(got.Document.Work) != 1 {
		t.Fatalf("expected condensed 1-role document, got %d work items", len(got.Document.Work))
	}
	// Pass 1 match score is preserved so trimming to fit 2 pages never lowers the candidate's match score.
	if got.Match == nil || got.Match.Score != 82 {
		t.Fatalf("match = %+v, want score 82 preserved from pass 1", got.Match)
	}
	// Honesty check still enforced on the condensed output against the original main CV.
	if got.Honesty == nil || len(got.Honesty.RejectedChanges) != 1 || got.Honesty.RejectedChanges[0].Rule != domain.RuleNewNumber {
		t.Fatalf("honesty = %+v, want 1 new_number rejection on condensed pass", got.Honesty)
	}
	calls := fake.CallsFor(aitask.TaskTailor)
	if len(calls) != 2 || measureCalls.Load() != 2 {
		t.Fatalf("ai calls=%d measure calls=%d, want 2/2", len(calls), measureCalls.Load())
	}
	if len(calls[1].Messages) == 0 || !strings.Contains(calls[1].Messages[0].Text, `"current_draft"`) ||
		!strings.Contains(calls[1].Messages[0].Text, `"current_pages":4`) {
		t.Errorf("second AI call did not include condensation context: %+v", calls[1].Messages)
	}
}

func TestWorkerKeepsValidFirstPassIfCondensationFails(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	main := cvdoc.Sample()
	listing := testListing()
	ownerID := uuid.Must(uuid.NewV7())

	pass1 := aitask.Echo(main)
	pass1.Match = aitask.MatchOut{Score: 75, MatchedKeywords: []string{"Go"}, MissingKeywords: []string{"Rust"}, RequirementCoverage: []aitask.CoverageOut{}, Notes: []string{}}

	fake := aitest.NewFake().Script(aitask.TaskTailor, aitest.JSON(pass1), aitest.Refused())

	mem := storetest.New()
	tl := makePending(ownerID, listing.ID, 2, now)
	mem.Put(tl)

	w := worker.New(worker.Deps{
		Store:     mem,
		AI:        fake,
		Candidate: stubCandidate{cv: contracts.MainCV{Document: main, Revision: 1}},
		Jobs:      stubJobs{listing: listing},
		PageCounter: func(_ context.Context, _ domain.Tailoring, _ cvdoc.Document) (int, error) {
			return 4, nil
		},
		Clock:   func() time.Time { return now },
		NewID:   func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
		Metrics: metrics.New(noop.NewMeterProvider().Meter("")),
	})

	if err := w.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got, err := mem.Tailoring(context.Background(), ownerID, tl.ID)
	if err != nil {
		t.Fatalf("Tailoring: %v", err)
	}
	if got.Status != domain.StatusReady || got.PageCount != 4 || got.Document == nil {
		t.Fatalf("expected graceful fallback to ready 4-page draft, got status=%s pageCount=%d", got.Status, got.PageCount)
	}
}

func TestWorkerSkipsCondensationWhenPageCounterErrors(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	main := cvdoc.Sample()
	listing := testListing()
	ownerID := uuid.Must(uuid.NewV7())

	pass1 := aitask.Echo(main)
	pass1.Match = aitask.MatchOut{Score: 70, MatchedKeywords: []string{"Go"}, MissingKeywords: []string{"Rust"}, RequirementCoverage: []aitask.CoverageOut{}, Notes: []string{}}
	fake := aitest.NewFake().Script(aitask.TaskTailor, aitest.JSON(pass1))

	mem := storetest.New()
	tl := makePending(ownerID, listing.ID, 2, now)
	mem.Put(tl)

	w := worker.New(worker.Deps{
		Store:     mem,
		AI:        fake,
		Candidate: stubCandidate{cv: contracts.MainCV{Document: main, Revision: 1}},
		Jobs:      stubJobs{listing: listing},
		PageCounter: func(_ context.Context, _ domain.Tailoring, _ cvdoc.Document) (int, error) {
			return 0, errors.New("gotenberg busy")
		},
		Clock:   func() time.Time { return now },
		NewID:   func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
		Metrics: metrics.New(noop.NewMeterProvider().Meter("")),
	})

	if err := w.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got, err := mem.Tailoring(context.Background(), ownerID, tl.ID)
	if err != nil {
		t.Fatalf("Tailoring: %v", err)
	}
	if got.Status != domain.StatusReady || got.PageCount != 0 {
		t.Fatalf("status=%s pageCount=%d, want ready/0", got.Status, got.PageCount)
	}
	if len(fake.CallsFor(aitask.TaskTailor)) != 1 {
		t.Fatalf("ai calls=%d, want 1", len(fake.CallsFor(aitask.TaskTailor)))
	}
}
