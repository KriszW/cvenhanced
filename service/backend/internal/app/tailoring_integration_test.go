//go:build integration

package app

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
)

// The tailoring module in the whole app: it reads the main CV and the listing through the
// contracts the composition root wires (candidate's own, and the adapter of the jobs reader), its
// job runs with the app on the fake provider's fixtures, and the result is downloadable.
func TestTailoringThroughTheWholeApp(t *testing.T) {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()
	fixtures := t.TempDir()
	data, err := json.Marshal(aitask.Echo(cvdoc.Sample()))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixtures, aitask.TaskTailor+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVICE_AI_FIXTURESDIR", fixtures)
	h := startApp(t, dbtest.New(t))
	send := func(method, path string, body any) (int, string) {
		var reader *strings.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			reader = strings.NewReader(string(b))
		} else {
			reader = strings.NewReader("")
		}
		req := httptest.NewRequestWithContext(context.Background(), method, path, reader)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	if status, body := send("PUT", "/api/v1/cv", map[string]any{"revision": 0, "document": cvdoc.Sample()}); status != 200 {
		t.Fatalf("save CV %d %s", status, body)
	}
	status, body := send("POST", "/api/v1/jobs/listings/manual", map[string]any{"title": "Senior Go Developer", "company": "Example Systems Kft.",
		"description_text": "Senior Go Developer\nRequirements: PostgreSQL, Rust", "requirements": []string{"PostgreSQL", "Rust"}})
	if status != 201 {
		t.Fatalf("listing %d %s", status, body)
	}
	var saved struct {
		Listing struct {
			ID string `json:"id"`
		} `json:"listing"`
	}
	_ = json.Unmarshal([]byte(body), &saved)

	status, body = get(t, h, "/api/v1/tailorings/match-preview?listing_id="+saved.Listing.ID)
	if status != 200 || !strings.Contains(body, `"matched_keywords":["PostgreSQL"]`) || !strings.Contains(body, `"missing_keywords":["Rust"]`) {
		t.Errorf("match preview %d %s", status, body)
	}

	status, body = send("POST", "/api/v1/tailorings", map[string]any{"listing_id": saved.Listing.ID})
	if status != 202 {
		t.Fatalf("create %d %s", status, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &created)
	deadline := time.Now().Add(20 * time.Second)
	for {
		status, body = get(t, h, "/api/v1/tailorings/"+created.ID)
		if strings.Contains(body, `"status":"ready"`) || strings.Contains(body, `"status":"failed"`) || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if status != 200 || !strings.Contains(body, `"status":"ready"`) || !strings.Contains(body, `"source_cv_revision":1`) {
		t.Fatalf("the job did not finish: %d %.400s", status, body)
	}
	if status, _ := get(t, h, "/api/v1/tailorings/"+created.ID+"/export?format=docx"); status != 200 {
		t.Errorf("docx %d", status)
	}
	_, metrics := get(t, h, "/metrics")
	for _, name := range []string{"cvenhanced_tailoring_runs_total", "cvenhanced_tailoring_duration_seconds", "cvenhanced_job_runs_total"} {
		if !strings.Contains(metrics, name) {
			t.Errorf("/metrics has no %s", name)
		}
	}
}
