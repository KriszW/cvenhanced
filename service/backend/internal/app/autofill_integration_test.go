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

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
)

// The autofill module in the whole app: it reads the profile and the main CV (candidate's
// contract), the listing (the jobs reader through its adapter) and the listing's tailored CV
// (tailoring's contract), drafts on the fake provider's fixtures, and serves the CV file.
func TestAutofillThroughTheWholeApp(t *testing.T) {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()
	fixtures := t.TempDir()
	draft := `{"answers":[{"id":"q1","answer":"I build payment services in Go.","option_ids":[],"checked":null,"confidence":0.8}]}`
	if err := os.WriteFile(filepath.Join(fixtures, "autofill.draft.json"), []byte(draft), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVICE_AI_FIXTURESDIR", fixtures)
	gotenberg := os.Getenv("TEST_GOTENBERG_URL")
	if gotenberg != "" {
		t.Setenv("SERVICE_RENDER_GOTENBERGURL", gotenberg)
	}
	h := startApp(t, dbtest.New(t))
	send := func(method, path string, body any) (int, string) {
		b, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	if status, body := send("PUT", "/api/v1/cv", map[string]any{"revision": 0, "document": cvdoc.Sample()}); status != 200 {
		t.Fatalf("save CV %d %s", status, body)
	}
	status, body := send("POST", "/api/v1/jobs/listings/manual", map[string]any{"title": "Senior Go Developer", "company": "Example Systems Kft.",
		"description_text": "Senior Go Developer in Budapest", "location": "Budapest, Hungary"})
	if status != 201 {
		t.Fatalf("listing %d %s", status, body)
	}
	var saved struct {
		Listing struct {
			ID string `json:"id"`
		} `json:"listing"`
	}
	_ = json.Unmarshal([]byte(body), &saved)

	status, body = send("POST", "/api/v1/autofill/plans", map[string]any{"page_url": "https://jobs.example.com/apply/1", "page_title": "Apply",
		"listing_id": saved.Listing.ID, "language": "en", "fields": []map[string]any{
			{"key": "name", "label": "Full name", "type": "text", "required": true},
			{"key": "email", "label": "Email", "type": "email", "required": true},
			{"key": "gender", "label": "Gender", "type": "select", "required": false,
				"options": []map[string]string{{"value": "f", "label": "Female"}, {"value": "m", "label": "Male"}}},
			{"key": "why", "label": "Why do you want this job?", "type": "textarea", "required": true},
			{"key": "cv", "label": "Resume", "type": "file", "required": true},
		}})
	if status != 201 {
		t.Fatalf("plan %d %s", status, body)
	}
	for _, want := range []string{`"value":"Jordan Sample"`, `"value":"jordan.sample@example.com"`, `"sensitive_category":"gender"`,
		`"source":"ai_draft"`, `"kind":"main_cv"`, `"ai_status":"used"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the plan has no %s: %s", want, body)
		}
	}
	if gotenberg != "" {
		status, body = get(t, h, "/api/v1/autofill/files/main_cv")
		if status != 200 || !strings.HasPrefix(body, "%PDF") {
			t.Errorf("main CV file %d %.40q", status, body)
		}
	}
	status, body = get(t, h, "/api/v1/autofill/files/tailored_cv?listing_id="+saved.Listing.ID)
	if status != 404 || !strings.Contains(body, "AUTOFILL_FILE_NOT_FOUND") {
		t.Errorf("no tailoring %d %s", status, body)
	}
	_, metrics := get(t, h, "/metrics")
	for _, name := range []string{"cvenhanced_autofill_plans_total", "cvenhanced_autofill_fills_total", "cvenhanced_autofill_sensitive_skipped_total"} {
		if !strings.Contains(metrics, name) {
			t.Errorf("/metrics has no %s", name)
		}
	}
}
