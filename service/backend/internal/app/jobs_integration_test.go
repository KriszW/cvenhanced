//go:build integration

package app

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
)

// The jobs module registers a larger body limit for its routes (a capture at the extension's
// limits can pass 1 MiB); every other route keeps the default.
func TestTheJobsRoutesTakeLargerBodies(t *testing.T) {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()
	h := startApp(t, dbtest.New(t))
	post := func(path, body string) (int, string) {
		req := httptest.NewRequestWithContext(context.Background(), "POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	big := strings.Repeat("a", 1_500_000)

	// Past the body limit, the jobs module itself refuses the text as too long.
	if status, body := post("/api/v1/jobs/extract", `{"page_text":"`+big+`"}`); status != 413 || !strings.Contains(body, "LISTING_TEXT_TOO_LONG") {
		t.Errorf("jobs, 1.5 MB: %d %.200s", status, body)
	}
	if status, body := post("/api/v1/tokens", `{"name":"`+big+`"}`); status != 413 || !strings.Contains(body, "PAYLOAD_TOO_LARGE") {
		t.Errorf("tokens, 1.5 MB: %d %.200s", status, body)
	}
	if status, body := post("/api/v1/jobs/extract", `{"page_text":"`+strings.Repeat("a", 5<<20)+`"}`); status != 413 || !strings.Contains(body, "PAYLOAD_TOO_LARGE") {
		t.Errorf("jobs, 5 MB: %d %.200s", status, body)
	}
}
