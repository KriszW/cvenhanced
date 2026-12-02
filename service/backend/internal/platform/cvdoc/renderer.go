package cvdoc

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// InstrumentationName names the package's meter and tracer.
const InstrumentationName = "github.com/KriszW/cvenhanced/cvdoc"

// The download formats and their content types.
const (
	FormatHTML = "html"
	FormatPDF  = "pdf"
	FormatDOCX = "docx"

	ContentTypeHTML = "text/html; charset=utf-8"
	ContentTypePDF  = "application/pdf"
	ContentTypeDOCX = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
)

// File is a rendered CV to download.
type File struct {
	Data        []byte
	ContentType string
	// Filename is "<name> - CV.<ext>", safe for every file system.
	Filename string
}

// Settings build a Renderer.
type Settings struct {
	Config config.Render
	Meter  metric.Meter
	Tracer trace.Tracer
	Logger *zap.Logger
	// HTTPClient talks to Gotenberg; nil = a client that follows no redirects.
	HTTPClient *http.Client
}

// Renderer renders CV documents as HTML, PDF (through Gotenberg) and DOCX, and measures it:
// cvenhanced_cvdoc_render_duration_seconds{format,template} and
// cvenhanced_cvdoc_render_failures_total{format,reason}.
type Renderer struct {
	gotenberg *url.URL
	timeout   time.Duration
	client    *http.Client
	tracer    trace.Tracer
	logger    *zap.Logger
	duration  metric.Float64Histogram
	failures  metric.Int64Counter
}

// NewRenderer builds the renderer; the Gotenberg address must be an http(s) URL.
func NewRenderer(s Settings) (*Renderer, error) {
	u, err := parseGotenbergURL(s.Config.GotenbergURL)
	if err != nil {
		return nil, err
	}
	meter := s.Meter
	if meter == nil {
		meter = noop.NewMeterProvider().Meter("")
	}
	tracer := s.Tracer
	if tracer == nil {
		tracer = otel.Tracer(InstrumentationName)
	}
	logger := s.Logger
	if logger == nil {
		logger = zap.NewNop()
	}
	client := s.HTTPClient
	if client == nil {
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	timeout := s.Config.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	duration, _ := meter.Float64Histogram(telemetry.MetricName("cvdoc_render_duration"), metric.WithUnit("s"),
		metric.WithDescription("Time to render a CV, by format and template"))
	failures, _ := meter.Int64Counter(telemetry.MetricName("cvdoc_render_failures"),
		metric.WithDescription("CV renderings that failed, by format and reason"))
	return &Renderer{gotenberg: u, timeout: timeout, client: client, tracer: tracer, logger: logger,
		duration: duration, failures: failures}, nil
}

// HTML renders the document as the self-contained HTML page (the web preview).
func (r *Renderer) HTML(ctx context.Context, d Document, o RenderOptions) (Rendered, error) {
	start := time.Now()
	rendered, err := RenderHTML(d, o)
	r.observe(ctx, FormatHTML, rendered.Template, start, err)
	return rendered, err
}

// PDF prints the document's HTML through Gotenberg.
func (r *Renderer) PDF(ctx context.Context, d Document, o RenderOptions) (File, error) {
	start := time.Now()
	rendered, err := RenderHTML(d, o)
	var data []byte
	if err == nil {
		data, err = r.printPDF(ctx, rendered)
	}
	r.observe(ctx, FormatPDF, rendered.Template, start, err)
	if err != nil {
		return File{}, err
	}
	return File{Data: data, ContentType: ContentTypePDF, Filename: Filename(d.Basics.Name, FormatPDF)}, nil
}

// DOCX writes the document as Office Open XML.
func (r *Renderer) DOCX(ctx context.Context, d Document, o RenderOptions) (File, error) {
	start := time.Now()
	data, template, err := WriteDOCX(d, o)
	r.observe(ctx, FormatDOCX, template, start, err)
	if err != nil {
		return File{}, err
	}
	return File{Data: data, ContentType: ContentTypeDOCX, Filename: Filename(d.Basics.Name, FormatDOCX)}, nil
}

func (r *Renderer) observe(ctx context.Context, format string, template TemplateID, start time.Time, err error) {
	attrs := metric.WithAttributes(attribute.String("format", format), attribute.String("template", string(template)))
	if err != nil {
		reason := failureReason(err)
		r.failures.Add(ctx, 1, metric.WithAttributes(attribute.String("format", format), attribute.String("reason", reason)))
		r.logger.Warn("CV rendering failed", zap.String("format", format), zap.String("template", string(template)),
			zap.String("reason", reason), zap.Error(err))
		return
	}
	r.duration.Record(ctx, time.Since(start).Seconds(), attrs)
}

// Filename is "<name> - CV.<ext>" with every character a file system or a header could choke on
// replaced; "CV.<ext>" without a name.
func Filename(name, ext string) string {
	clean := CleanFilenamePart(name, 80)
	if clean == "" {
		return "CV." + ext
	}
	return clean + " - CV." + ext
}

// CleanFilenamePart makes one part of a download's file name safe: characters file systems or
// headers refuse become spaces, runs of spaces one space, leading and trailing dots and spaces go,
// and it is cut to at most maxRunes characters.
func CleanFilenamePart(s string, maxRunes int) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case unicode.IsControl(r), strings.ContainsRune(`/\:*?"<>|;%`, r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	clean = strings.Trim(clean, ". ")
	if runes := []rune(clean); len(runes) > maxRunes {
		clean = strings.Trim(strings.TrimSpace(string(runes[:maxRunes])), ". ")
	}
	return clean
}

// ContentDisposition is the attachment header for a file name: an ASCII fallback in filename and
// the exact name in filename* (RFC 6266, RFC 5987).
func ContentDisposition(filename string) string {
	var ascii strings.Builder
	for _, r := range filename {
		if r >= 0x20 && r < 0x7f && r != '"' && r != '\\' {
			ascii.WriteRune(r)
		} else {
			ascii.WriteRune('_')
		}
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii.String(), extValue(filename))
}

// extValue percent-encodes a value for an RFC 5987 ext-value: every byte but attr-char.
func extValue(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', strings.IndexByte("!#$&+-.^_`|~", c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// Module provides the Renderer to the app (internal/app) from config.Config.
var Module = fx.Module("cvdoc", fx.Provide(newFromApp))

type fxParams struct {
	fx.In
	Config    config.Config
	Telemetry *telemetry.Telemetry
	Logger    *zap.Logger
}

func newFromApp(p fxParams) (*Renderer, error) {
	return NewRenderer(Settings{
		Config: p.Config.Render,
		Meter:  p.Telemetry.Meter(InstrumentationName),
		Tracer: p.Telemetry.Tracer(InstrumentationName),
		Logger: p.Logger.Named("cvdoc"),
	})
}
