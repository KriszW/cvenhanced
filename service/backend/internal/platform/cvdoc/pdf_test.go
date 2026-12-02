package cvdoc

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

type gotenbergCall struct {
	path   string
	fields map[string]string
	files  map[string]string
}

// fakeGotenberg answers like Gotenberg's HTML route and records the form.
func fakeGotenberg(t *testing.T, answer func(w http.ResponseWriter)) (*httptest.Server, *[]gotenbergCall) {
	t.Helper()
	var calls []gotenbergCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			t.Error(err)
			return
		}
		call := gotenbergCall{path: r.URL.Path, fields: map[string]string{}, files: map[string]string{}}
		mr := multipart.NewReader(r.Body, params["boundary"])
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Error(err)
				return
			}
			data, _ := io.ReadAll(p)
			if p.FileName() != "" {
				call.files[p.FileName()] = string(data)
			} else {
				call.fields[p.FormName()] = string(data)
			}
		}
		calls = append(calls, call)
		answer(w)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func newTestRenderer(t *testing.T, url string, timeout time.Duration) (*Renderer, *sdkmetric.ManualReader) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	r, err := NewRenderer(Settings{
		Config: config.Render{GotenbergURL: url, Timeout: timeout},
		Meter:  sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, reader
}

func TestPDFSendsTheHTMLAndThePage(t *testing.T) {
	srv, calls := fakeGotenberg(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.7 fake"))
	})
	r, reader := newTestRenderer(t, srv.URL+"/", time.Second)
	d := Sample()
	d.Layout.PageSize = PageLetter
	f, err := r.PDF(context.Background(), d, RenderOptions{Template: TemplateCompact})
	if err != nil {
		t.Fatal(err)
	}
	if string(f.Data) != "%PDF-1.7 fake" || f.ContentType != ContentTypePDF || f.Filename != "Jordan Sample - CV.pdf" {
		t.Errorf("file %q %s %s", f.Data, f.ContentType, f.Filename)
	}
	if len(*calls) != 1 {
		t.Fatalf("%d calls", len(*calls))
	}
	c := (*calls)[0]
	if c.path != "/forms/chromium/convert/html" || !strings.Contains(c.files["index.html"], "Jordan Sample") || len(c.files) != 1 {
		t.Errorf("call %s, files %d", c.path, len(c.files))
	}
	want := map[string]string{"paperWidth": "8.5000", "paperHeight": "11.0000", "marginTop": "0.4331", "preferCssPageSize": "true", "printBackground": "true"}
	for k, v := range want {
		if c.fields[k] != v {
			t.Errorf("%s = %q, want %q", k, c.fields[k], v)
		}
	}
	if !hasMetric(t, reader, "cvenhanced_cvdoc_render_duration", "") && !hasMetric(t, reader, "cvdoc_render_duration", "") {
		t.Error("no render duration recorded")
	}
}

func TestPDFFailuresAreCatalogueErrors(t *testing.T) {
	closed := func() string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		_ = l.Close()
		return "http://" + addr
	}
	tests := []struct {
		name   string
		answer func(w http.ResponseWriter)
		url    string
		want   apierrors.Entry
		reason string
	}{
		{"busy", func(w http.ResponseWriter) { w.WriteHeader(http.StatusServiceUnavailable) }, "", apierrors.RenderUnavailable, "unavailable"},
		{"too many", func(w http.ResponseWriter) { w.WriteHeader(http.StatusTooManyRequests) }, "", apierrors.RenderUnavailable, "unavailable"},
		{"bad request", func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadRequest) }, "", apierrors.RenderFailed, "renderer_error"},
		{"not a PDF", func(w http.ResponseWriter) { _, _ = w.Write([]byte("<html>")) }, "", apierrors.RenderFailed, "not_pdf"},
		{"slow", func(http.ResponseWriter) { time.Sleep(300 * time.Millisecond) }, "", apierrors.RenderTimeout, "timeout"},
		{"down", nil, closed(), apierrors.RenderUnavailable, "unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := tt.url
			if url == "" {
				srv, _ := fakeGotenberg(t, tt.answer)
				url = srv.URL
			}
			r, reader := newTestRenderer(t, url, 100*time.Millisecond)
			_, err := r.PDF(context.Background(), Sample(), RenderOptions{})
			var apiErr *apierrors.Error
			if !errors.As(err, &apiErr) || apiErr.Entry != tt.want {
				t.Fatalf("got %v, want %s", err, tt.want.Name)
			}
			if !hasMetric(t, reader, "cvdoc_render_failures", tt.reason) {
				t.Errorf("failure %s not counted", tt.reason)
			}
		})
	}
}

func TestTheRendererNeedsAnHTTPAddress(t *testing.T) {
	for _, bad := range []string{"", "gotenberg:3000", "ftp://g", "http://g/?x=1", "http://u:p@g"} {
		if _, err := NewRenderer(Settings{Config: config.Render{GotenbergURL: bad}}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDOCXThroughTheRenderer(t *testing.T) {
	r, reader := newTestRenderer(t, "http://127.0.0.1:1", time.Second)
	f, err := r.DOCX(context.Background(), Sample(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if f.ContentType != ContentTypeDOCX || f.Filename != "Jordan Sample - CV.docx" || len(f.Data) < 1000 {
		t.Errorf("file %s %s %d", f.ContentType, f.Filename, len(f.Data))
	}
	if !hasMetric(t, reader, "cvdoc_render_duration", "") {
		t.Error("no duration")
	}
}

// hasMetric reports whether a metric whose name ends with suffix was recorded (with the reason
// label, when given).
func hasMetric(t *testing.T, reader *sdkmetric.ManualReader, suffix, reason string) bool {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if !strings.HasSuffix(m.Name, suffix) {
				continue
			}
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, dp := range data.DataPoints {
					if v, ok := dp.Attributes.Value("reason"); reason == "" || (ok && v.AsString() == reason) {
						return true
					}
				}
			case metricdata.Histogram[float64]:
				return len(data.DataPoints) > 0
			}
		}
	}
	return false
}
