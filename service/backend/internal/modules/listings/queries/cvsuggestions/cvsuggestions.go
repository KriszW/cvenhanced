// Package cvsuggestions is the query slice behind POST /api/v1/search-profile/cv-suggestions
// (A-14, D-27): it reads one uploaded CV (PDF, DOCX or UTF-8 text, at most 5 MB) in memory and
// answers the roles and skills it names, with how often each appears and whether the search
// profile has it already. Nothing is stored and nothing is audited: the file is never written,
// cached or logged; the log line and the metrics carry only its size, type, page count, the
// duration and the number of suggestions. The user saves the chosen terms through
// PUT /api/v1/search-profile. Guarded by sources.manage.
package cvsuggestions

//go:generate go run ./testdata/gen

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

// Path is the operation's path (for its body limit).
const Path = "/api/v1/search-profile/cv-suggestions"

// MaxBodyBytes is the request body limit of the operation: the largest CV plus room for the
// multipart framing. Anything larger is refused before it is read (PAYLOAD_TOO_LARGE).
const MaxBodyBytes = MaxFileBytes + 64<<10

// Reader reads the search profile's terms (store.SearchTerms on the pool).
type Reader func(ctx context.Context) ([]store.Term, error)

// Handler implements the suggestSearchTermsFromCv operation.
type Handler struct {
	query cqrs.Handler[[]byte, api.SearchCvSuggestions]
}

// New builds the slice.
func New(read Reader, logger *zap.Logger) Handler {
	logger = logger.Named("listings.cvsuggestions")
	m := newMetrics()
	return Handler{query: cqrs.Query("listings.cvsuggestions", func(ctx context.Context, data []byte) (api.SearchCvSuggestions, error) {
		start := time.Now()
		out, doc, err := suggest(ctx, data, read)
		m.record(ctx, logger, len(data), doc, len(out.Roles), len(out.Skills), time.Since(start), err)
		return out, err
	})}
}

func suggest(ctx context.Context, data []byte, read Reader) (api.SearchCvSuggestions, Document, error) {
	doc, err := Read(ctx, data)
	if err != nil {
		return api.SearchCvSuggestions{}, Document{Type: doc.Type, Pages: doc.Pages}, err
	}
	terms, err := read(ctx)
	if err != nil {
		return api.SearchCvSuggestions{}, Document{Type: doc.Type, Pages: doc.Pages}, err
	}
	return BuildSuggestions(doc.Text, terms, api.SearchCvDocumentType(doc.Type)), Document{Type: doc.Type, Pages: doc.Pages}, nil
}

// SuggestSearchTermsFromCv answers the operation.
func (h Handler) SuggestSearchTermsFromCv(ctx context.Context, req api.SuggestSearchTermsFromCvRequestObject) (api.SuggestSearchTermsFromCvResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	data, err := upload(req.Body)
	if err != nil {
		return nil, err
	}
	out, err := h.query(ctx, data)
	if err != nil {
		return nil, err
	}
	return api.SuggestSearchTermsFromCv200JSONResponse(out), nil
}

// upload reads the "file" part into memory, at most one byte over MaxFileBytes (the contract
// validator has checked the parts already). Never a temporary file: multipart.Reader streams.
func upload(body *multipart.Reader) ([]byte, error) {
	if body == nil {
		return nil, missingFile()
	}
	for {
		part, err := body.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, missingFile()
		}
		if err != nil {
			return nil, bodyError(err)
		}
		if part.FormName() != "file" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, MaxFileBytes+1))
		if err != nil {
			return nil, bodyError(err)
		}
		if len(data) > MaxFileBytes {
			return nil, errTooLarge
		}
		return data, nil
	}
}

func missingFile() error {
	return apierrors.Validation(apierrors.FieldError{Location: "body", Field: "file", Reason: "a file is required"})
}

func bodyError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return apierrors.PayloadTooLarge.Err()
	}
	return apierrors.BadRequest.Err()
}

type metrics struct {
	imports  metric.Int64Counter
	duration metric.Float64Histogram
}

func newMetrics() *metrics {
	meter := otel.Meter("github.com/KriszW/cvenhanced/listings")
	m := &metrics{}
	m.imports, _ = meter.Int64Counter(telemetry.MetricName("listings_cv_imports"),
		metric.WithDescription("CVs read for search term suggestions, by document type (pdf, docx, text, unknown) and outcome (ok or the error's status name)"))
	m.duration, _ = meter.Float64Histogram(telemetry.MetricName("listings_cv_import_duration"), metric.WithUnit("s"),
		metric.WithDescription("Time spent reading a CV and finding its suggestions, by document type"))
	return m
}

// record writes the one log line of an import and its metrics: the size, type, page count,
// duration and the number of suggestions, never anything from the file.
func (m *metrics) record(ctx context.Context, logger *zap.Logger, size int, doc Document, roles, skills int, took time.Duration, err error) {
	docType := doc.Type
	if docType == "" {
		docType = "unknown"
	}
	outcome := "ok"
	var apiErr *apierrors.Error
	switch {
	case errors.As(err, &apiErr):
		outcome = apiErr.Entry.Name
	case err != nil:
		outcome = apierrors.Internal.Name
	}
	fields := []zap.Field{zap.Int("size_bytes", size), zap.String("document_type", docType), zap.Int("pages", doc.Pages),
		zap.Duration("duration", took), zap.Int("roles", roles), zap.Int("skills", skills), zap.String("outcome", outcome)}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		fields = append(fields, zap.String("trace_id", sc.TraceID().String()), zap.String("span_id", sc.SpanID().String()))
	}
	logger.Info("cv read for suggestions", fields...)
	attrs := attribute.String("document_type", docType)
	m.imports.Add(ctx, 1, metric.WithAttributes(attrs, attribute.String("outcome", outcome)))
	m.duration.Record(ctx, took.Seconds(), metric.WithAttributes(attrs))
}
