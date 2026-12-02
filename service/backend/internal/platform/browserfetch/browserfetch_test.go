package browserfetch_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch/browserfetchtest"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// sidecar answers every /render with status and body, and keeps the last request body.
func sidecar(t *testing.T, status int, body string) (*httptest.Server, *map[string]any) {
	t.Helper()
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/render" || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "unexpected call", http.StatusTeapot)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestRenderSendsTheRequestAndReturnsThePage(t *testing.T) {
	srv, got := sidecar(t, 200, `{"status":200,"finalUrl":"https://jobs.example/list?p=1","html":"<ul><li>job</li></ul>",
		"selectorFound":true,"timings":{"queueMs":5,"navigationMs":300,"renderMs":900,"totalMs":905}}`)
	page, err := browserfetch.New(srv.URL+"/", nil).Render(context.Background(), browserfetch.Request{
		URL: "https://jobs.example/list", WaitForSelector: "li", WaitForNetworkIdle: true, Timeout: 20 * time.Second,
		ScrollTimes: 2, ScrollDelay: 700 * time.Millisecond, BlockResources: []browserfetch.Resource{browserfetch.ResourceImage},
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if page.Status != 200 || page.FinalURL != "https://jobs.example/list?p=1" || page.HTML != "<ul><li>job</li></ul>" {
		t.Errorf("page = %+v", page)
	}
	if page.SelectorFound == nil || !*page.SelectorFound {
		t.Errorf("SelectorFound = %v", page.SelectorFound)
	}
	if page.Timings.Total != 905*time.Millisecond || page.Timings.Queue != 5*time.Millisecond {
		t.Errorf("timings = %+v", page.Timings)
	}
	want := `{"blockResources":["image"],"scroll":{"delayMs":700,"times":2},"timeoutMs":20000,"url":"https://jobs.example/list","waitFor":{"networkIdle":true,"selector":"li"}}`
	if b, _ := json.Marshal(*got); string(b) != want {
		t.Errorf("sent %s\nwant %s", b, want)
	}
}

func TestRenderErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   error
		page   bool
	}{
		{"sidecar busy", 503, `{"error":"busy","message":"render queue is full"}`, browserfetch.ErrUnavailable, false},
		{"browser down", 503, `{"error":"browser_unavailable","message":"browser did not start"}`, browserfetch.ErrUnavailable, false},
		{"render timeout", 504, `{"error":"timeout","message":"navigation timed out"}`, browserfetch.ErrTimeout, false},
		{"refused request", 400, `{"error":"invalid_request","message":"url must not point to a local or private address"}`, browserfetch.ErrInvalid, false},
		{"navigation failed", 502, `{"error":"navigation_failed","message":"net::ERR_NAME_NOT_RESOLVED"}`, browserfetch.ErrFailed, false},
		{"not the sidecar", 502, `<html>bad gateway</html>`, browserfetch.ErrUnavailable, false},
		{"HTTP 403", 200, `{"status":403,"finalUrl":"https://jobs.example/","html":"<p>no</p>"}`, browserfetch.ErrBlocked, true},
		{"HTTP 429", 200, `{"status":429,"finalUrl":"https://jobs.example/","html":""}`, browserfetch.ErrBlocked, true},
		{"LinkedIn 999", 200, `{"status":999,"finalUrl":"https://jobs.example/","html":""}`, browserfetch.ErrBlocked, true},
		{"block page", 200, `{"status":500,"finalUrl":"https://jobs.example/","html":"<h1>The URL you requested has been blocked</h1>"}`, browserfetch.ErrBlocked, true},
		{"auth wall", 200, `{"status":200,"finalUrl":"https://jobs.example/authwall?trk=x","html":"<p>sign in</p>"}`, browserfetch.ErrBlocked, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := sidecar(t, tc.status, tc.body)
			page, err := browserfetch.New(srv.URL, nil).Render(context.Background(), browserfetch.Request{URL: "https://jobs.example/"})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			var e *browserfetch.Error
			if !errors.As(err, &e) || e.Host != "jobs.example" {
				t.Errorf("err = %#v, want *Error for jobs.example", err)
			}
			if tc.page != (page.FinalURL != "") {
				t.Errorf("page returned = %v, want %v", page.FinalURL != "", tc.page)
			}
		})
	}
}

func TestRenderWithoutSidecar(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for name, base := range map[string]string{"not configured": "", "not reachable": closed.URL} {
		t.Run(name, func(t *testing.T) {
			_, err := browserfetch.New(base, nil).Render(context.Background(), browserfetch.Request{URL: "https://jobs.example/"})
			if !errors.Is(err, browserfetch.ErrUnavailable) {
				t.Fatalf("err = %v, want ErrUnavailable", err)
			}
		})
	}
}

func TestRenderRefusesBadRequestsWithoutCalling(t *testing.T) {
	srv, got := sidecar(t, 200, `{}`)
	for _, req := range []browserfetch.Request{
		{URL: "file:///etc/passwd"},
		{URL: "/relative"},
		{URL: "https://jobs.example/", Timeout: 5 * time.Minute},
		{URL: "https://jobs.example/", ScrollTimes: 100},
	} {
		_, err := browserfetch.New(srv.URL, nil).Render(context.Background(), req)
		if !errors.Is(err, browserfetch.ErrInvalid) {
			t.Errorf("%+v: err = %v, want ErrInvalid", req, err)
		}
	}
	if *got != nil {
		t.Errorf("the sidecar was called: %v", *got)
	}
}

func TestRenderHonoursTheContext(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := browserfetch.New(srv.URL, nil).Render(ctx, browserfetch.Request{URL: "https://jobs.example/"})
	if !errors.Is(err, browserfetch.ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
}

func TestRenderCountsByHostAndResult(t *testing.T) {
	telemetry.SetMetricPrefix("cvenhanced")
	reader := sdkmetric.NewManualReader()
	prev := otel.GetMeterProvider()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(prev) })

	ok, _ := sidecar(t, 200, `{"status":200,"finalUrl":"https://a.example/","html":"<p>ok</p>"}`)
	blocked, _ := sidecar(t, 200, `{"status":999,"finalUrl":"https://b.example/","html":""}`)
	_, _ = browserfetch.New(ok.URL, nil).Render(context.Background(), browserfetch.Request{URL: "https://a.example/"})
	_, _ = browserfetch.New(blocked.URL, nil).Render(context.Background(), browserfetch.Request{URL: "https://b.example/"})

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	var histograms int
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				if m.Name != "cvenhanced_browser_renders" {
					continue
				}
				for _, dp := range data.DataPoints {
					host, _ := dp.Attributes.Value(attribute.Key("host"))
					result, _ := dp.Attributes.Value(attribute.Key("result"))
					counts[host.AsString()+"/"+result.AsString()] += dp.Value
				}
			case metricdata.Histogram[float64]:
				histograms += len(data.DataPoints)
			}
		}
	}
	if counts["a.example/ok"] != 1 || counts["b.example/blocked"] != 1 || len(counts) != 2 {
		t.Errorf("renders = %v", counts)
	}
	if histograms != 2 {
		t.Errorf("duration data points = %d, want 2", histograms)
	}
}

func TestFake(t *testing.T) {
	fake := browserfetchtest.New().
		Page("https://jobs.example/1", browserfetch.Page{HTML: "<p>one</p>"}).
		Page("https://jobs.example/wall", browserfetch.Page{Status: 999}).
		Error("https://jobs.example/down", &browserfetch.Error{Kind: browserfetch.ErrUnavailable, Host: "jobs.example"})
	var f browserfetch.Fetcher = fake

	page, err := f.Render(context.Background(), browserfetch.Request{URL: "https://jobs.example/1"})
	if err != nil || page.HTML != "<p>one</p>" || page.Status != 200 || page.FinalURL != "https://jobs.example/1" {
		t.Errorf("page = %+v, err = %v", page, err)
	}
	if _, err := f.Render(context.Background(), browserfetch.Request{URL: "https://jobs.example/wall"}); !errors.Is(err, browserfetch.ErrBlocked) {
		t.Errorf("wall: err = %v", err)
	}
	if _, err := f.Render(context.Background(), browserfetch.Request{URL: "https://jobs.example/down"}); !errors.Is(err, browserfetch.ErrUnavailable) {
		t.Errorf("down: err = %v", err)
	}
	if _, err := f.Render(context.Background(), browserfetch.Request{URL: "https://jobs.example/none"}); !errors.Is(err, browserfetch.ErrFailed) {
		t.Errorf("unknown: err = %v", err)
	}
	if n := len(fake.Requests()); n != 4 {
		t.Errorf("requests = %d", n)
	}
}
