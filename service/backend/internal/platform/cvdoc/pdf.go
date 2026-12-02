package cvdoc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// maxPDFBytes caps the renderer's answer: a CV is a few hundred kilobytes.
const maxPDFBytes = 20 << 20

// gotenbergRoute is Gotenberg's Chromium HTML route (the only one the local stack leaves on).
const gotenbergRoute = "/forms/chromium/convert/html"

// pdfFailure is why a PDF could not be made (the metric's reason label).
type pdfFailure string

const (
	failUnavailable pdfFailure = "unavailable"
	failTimeout     pdfFailure = "timeout"
	failRenderer    pdfFailure = "renderer_error"
	failNotPDF      pdfFailure = "not_pdf"
	failCanceled    pdfFailure = "canceled"
)

// renderError carries the catalogue error and the metric's reason.
type renderError struct {
	reason pdfFailure
	api    *apierrors.Error
	cause  error
}

func (e *renderError) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("render PDF: %s: %v", e.reason, e.cause)
	}
	return "render PDF: " + string(e.reason)
}

// Unwrap gives errors.As the catalogue error, so handlers return it as it is.
func (e *renderError) Unwrap() error { return e.api }

// printPDF sends the HTML to Gotenberg's Chromium route and returns the PDF. The page size comes
// from the layout (also as the CSS @page rule, which Chromium prefers); backgrounds are printed.
// Failures are catalogue errors: RENDER_UNAVAILABLE (cannot connect, busy), RENDER_TIMEOUT,
// RENDER_FAILED (an error answer, or something that is not a PDF).
func (r *Renderer) printPDF(ctx context.Context, rendered Rendered) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	ctx, span := r.tracer.Start(ctx, "cvdoc gotenberg POST "+gotenbergRoute, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("http.request.method", http.MethodPost), attribute.String("url.path", gotenbergRoute),
			attribute.String("server.address", r.gotenberg.Host)))
	defer span.End()

	body, contentType, err := gotenbergForm(rendered)
	if err != nil {
		return nil, err
	}
	endpoint := r.gotenberg.JoinPath(gotenbergRoute)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), body)
	if err != nil {
		return nil, fmt.Errorf("render PDF: build request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	// The output file name Gotenberg answers with; the download name is set by the API.
	req.Header.Set("Gotenberg-Output-Filename", "cv")

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, spanFail(span, classifyTransport(ctx, err))
	}
	defer func() { _ = resp.Body.Close() }()
	span.SetAttributes(attribute.Int("http.response.status_code", resp.StatusCode))
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPDFBytes+1))
	if err != nil {
		return nil, spanFail(span, classifyTransport(ctx, err))
	}
	switch {
	case resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests:
		// Gotenberg answers 503 when its queue is full or Chromium timed out.
		return nil, spanFail(span, &renderError{reason: failUnavailable, api: apierrors.RenderUnavailable.Err(),
			cause: fmt.Errorf("renderer status %d", resp.StatusCode)})
	case resp.StatusCode != http.StatusOK:
		return nil, spanFail(span, &renderError{reason: failRenderer, api: apierrors.RenderFailed.Err(),
			cause: fmt.Errorf("renderer status %d", resp.StatusCode)})
	case len(data) > maxPDFBytes || !bytes.HasPrefix(data, []byte("%PDF-")):
		return nil, spanFail(span, &renderError{reason: failNotPDF, api: apierrors.RenderFailed.Err(),
			cause: errors.New("the answer is not a PDF")})
	}
	return data, nil
}

func spanFail(span trace.Span, err error) error {
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
	return err
}

// classifyTransport maps a failed request to its catalogue error.
func classifyTransport(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &renderError{reason: failTimeout, api: apierrors.RenderTimeout.Err(), cause: err}
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return &renderError{reason: failCanceled, api: apierrors.RenderUnavailable.Err(), cause: err}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &renderError{reason: failTimeout, api: apierrors.RenderTimeout.Err(), cause: err}
	}
	return &renderError{reason: failUnavailable, api: apierrors.RenderUnavailable.Err(), cause: err}
}

// gotenbergForm is the multipart form of the HTML route: index.html (everything inline) and the
// print settings.
func gotenbergForm(rendered Rendered) (io.Reader, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("files", "index.html")
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(rendered.HTML); err != nil {
		return nil, "", err
	}
	marginIn := inches(rendered.MarginMM / 25.4)
	fields := [][2]string{
		{"paperWidth", inches(rendered.Page.WidthIn)},
		{"paperHeight", inches(rendered.Page.HeightIn)},
		{"marginTop", marginIn},
		{"marginBottom", marginIn},
		{"marginLeft", marginIn},
		{"marginRight", marginIn},
		{"preferCssPageSize", "true"},
		{"printBackground", "true"},
		{"emulatedMediaType", "print"},
	}
	for _, f := range fields {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}

func inches(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

// parseGotenbergURL checks the renderer's address: http(s), no query, no credentials.
func parseGotenbergURL(s string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSuffix(s, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.User != nil {
		return nil, fmt.Errorf("cvdoc: render.gotenbergUrl %q is not an http(s) URL without query", s)
	}
	return u, nil
}

// failureReason is the metric label of an error of printPDF.
func failureReason(err error) string {
	var re *renderError
	if errors.As(err, &re) {
		return string(re.reason)
	}
	return "error"
}
