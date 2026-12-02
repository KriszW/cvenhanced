// Package extractlisting is the query behind POST /api/v1/jobs/extract: the AI reads a job listing
// from a page's text and the answer is checked against that text (extraction). Nothing is stored:
// the client saves the result with createListing or createManualListing. It is the deliberate
// exception to "POST changes data": a computation whose input (up to 60 000 characters of page
// text) is too large for a GET.
package extractlisting

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/extraction"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

// Input is the query's input: the request as it arrived.
type Input struct {
	URL       *string
	PageTitle *string
	PageText  string
	HTMLLang  *string
	Partial   *domain.RawCapture
}

// Output is the extracted listing and what the check dropped.
type Output struct {
	Listing domain.Capture
	Dropped extraction.Dropped
}

// Deps are the query's dependencies.
type Deps struct {
	AI      ai.Client
	Clock   func() time.Time
	Metrics metrics.Metrics
}

// Handler answers extractListing.
type Handler struct {
	query cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{query: cqrs.Query("jobs.extract_listing", func(ctx context.Context, in Input) (Output, error) {
		req, partial, err := parse(in)
		if err != nil {
			return Output{}, apimap.Error(err)
		}
		var detected *domain.Content
		trusted := false
		if partial != nil {
			detected = &partial.Content
			trusted = partial.Detection == domain.DetectionSite || partial.Detection == domain.DetectionJSONLD
		}
		res, err := extraction.Extract(ctx, d.AI, extraction.Input{
			URL: req.url, PageTitle: req.pageTitle, PageText: req.pageText, HTMLLang: req.htmlLang, Partial: detected,
		})
		if err != nil {
			d.Metrics.Extracted(ctx, metrics.FailureOutcome(err), 0)
			return Output{}, err
		}
		out := Output{Dropped: res.Dropped}
		out.Listing.Content = extraction.OverPartial(res, detected, trusted, req.htmlLang)
		out.Listing.URL = req.url
		if partial != nil {
			out.Listing.CanonicalURL = partial.CanonicalURL
			out.Listing.Source, out.Listing.Detection = partial.Source, partial.Detection
			out.Listing.Confidence, out.Listing.CapturedAt = partial.Confidence, partial.CapturedAt
		} else {
			out.Listing.Source, out.Listing.Detection = domain.SourceGeneric, domain.DetectionHeuristic
			out.Listing.Confidence, out.Listing.CapturedAt = res.Confidence, domain.Now(d.Clock)
		}
		if out.Listing.DescriptionText == "" {
			out.Listing.DescriptionText = req.pageText
		}
		d.Metrics.Extracted(ctx, metrics.SuccessOutcome(res.Dropped.Total()+len(res.Dropped.Fields)), res.Dropped.Total())
		return out, nil
	})}
}

type request struct {
	url, pageTitle, pageText, htmlLang string
}

// parse checks the request: addresses, the page text's length, and the partial capture as
// createListing would check it.
func parse(in Input) (request, *domain.Capture, error) {
	var problems domain.Problems
	var req request
	if in.URL != nil {
		if !domain.IsHTTPURL(*in.URL) || domain.Len(*in.URL) > domain.MaxURL {
			problems = append(problems, domain.Problem{Field: "/url", Reason: "is not an http or https address"})
		} else {
			req.url = *in.URL
		}
	}
	if in.PageTitle != nil {
		req.pageTitle = domain.CleanLine(*in.PageTitle, domain.MaxField)
	}
	if in.HTMLLang != nil {
		req.htmlLang = domain.CleanLine(*in.HTMLLang, domain.MaxLanguage)
	}
	if len(problems) > 0 {
		return request{}, nil, problems
	}
	var partial *domain.Capture
	if in.Partial != nil {
		c, err := domain.ParseCapture(*in.Partial, "/partial")
		if err != nil {
			return request{}, nil, err
		}
		partial = &c
	}
	text, err := domain.Description("/page_text", in.PageText)
	if err != nil {
		return request{}, nil, err
	}
	if text == "" {
		return request{}, nil, domain.Problems{{Field: "/page_text", Reason: "must not be blank"}}
	}
	req.pageText = text
	return req, partial, nil
}

func optional(s string) *string { return apimap.Optional(s) }

// Handle implements the extractListing operation.
func (h *Handler) Handle(ctx context.Context, req api.ExtractListingRequestObject) (api.ExtractListingResponseObject, error) {
	if _, ok := domain.OwnerIDFrom(ctx); !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	in := Input{URL: req.Body.Url, PageTitle: req.Body.PageTitle, PageText: req.Body.PageText, HTMLLang: req.Body.HtmlLang}
	if req.Body.Partial != nil {
		raw := apimap.RawCapture(*req.Body.Partial)
		in.Partial = &raw
	}
	out, err := h.query(ctx, in)
	if err != nil {
		return nil, err
	}
	l := out.Listing
	listing := api.ExtractedListing{
		Source:           api.ListingCaptureSource(l.Source),
		Detection:        api.ListingCaptureDetection(l.Detection),
		Title:            optional(l.Title),
		Company:          optional(l.Company),
		Location:         optional(l.Location),
		EmploymentType:   optional(l.EmploymentType),
		SalaryText:       optional(l.SalaryText),
		DescriptionText:  l.DescriptionText,
		Requirements:     apimap.Items(l.Requirements),
		NiceToHave:       apimap.Items(l.NiceToHave),
		Responsibilities: apimap.Items(l.Responsibilities),
		Benefits:         apimap.Items(l.Benefits),
		ExtraInfo:        apimap.ExtraInfoOut(l.ExtraInfo),
		Language:         optional(l.Language),
		ApplyUrl:         optional(l.ApplyURL),
		Confidence:       l.Confidence,
		CapturedAt:       l.CapturedAt.Format(time.RFC3339Nano),
		Url:              optional(l.URL),
		CanonicalUrl:     optional(l.CanonicalURL),
	}
	if l.WorkplaceType != "" {
		w := api.ListingWorkplace(l.WorkplaceType)
		listing.WorkplaceType = &w
	}
	if l.PostedAt != nil {
		posted := l.PostedAt.Format(time.RFC3339Nano)
		listing.PostedAt = &posted
	}
	return api.ExtractListing200JSONResponse{Listing: listing, Dropped: apimap.Dropped(out.Dropped)}, nil
}
