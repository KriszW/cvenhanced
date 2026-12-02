//go:build integration

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"go.uber.org/fx"
)

// holdingAI answers no AI call: each one waits until its context ends (the service stops), as a
// slow provider would. started receives each call's task.
type holdingAI struct {
	ai.Client
	started chan string
}

func (h holdingAI) Generate(ctx context.Context, req ai.Request) (ai.Result, error) {
	select {
	case h.started <- req.Task:
	default:
	}
	<-ctx.Done()
	return ai.Result{}, ctx.Err()
}

// Work that a shutdown interrupts is given back and done by the next start: the tailoring job and
// the CV import worker are stopped, with the configured stop timeout, while their AI calls run;
// their rows go back to pending without counting the attempt, and a new instance on the same
// database finishes both.
func TestWorkInterruptedByAShutdownIsPickedUpAgain(t *testing.T) {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()
	fixtures := t.TempDir()
	tailored, err := json.Marshal(aitask.Echo(cvdoc.Sample()))
	if err != nil {
		t.Fatal(err)
	}
	imported, err := os.ReadFile("../modules/candidate/testdata/import_structure.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{aitask.TaskTailor + ".json": tailored, "candidate.import_structure.json": imported} {
		if err := os.WriteFile(filepath.Join(fixtures, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SERVICE_AI_FIXTURESDIR", fixtures)
	db, storage := dbtest.New(t), t.TempDir()

	held := holdingAI{started: make(chan string, 8)}
	first, h, cfg := newApp(t, db, storage, fx.Decorate(func(c ai.Client) ai.Client { held.Client = c; return held }))
	first.RequireStart()
	if status, body := sendJSON(t, h, "PUT", "/api/v1/cv", map[string]any{"revision": 0, "document": cvdoc.Sample()}); status != 200 {
		t.Fatalf("save CV %d %s", status, body)
	}
	status, body := sendJSON(t, h, "POST", "/api/v1/jobs/listings/manual", map[string]any{"title": "Senior Go Developer",
		"company": "Example Systems Kft.", "description_text": "Senior Go Developer\nRequirements: PostgreSQL"})
	if status != 201 {
		t.Fatalf("listing %d %s", status, body)
	}
	var saved struct {
		Listing struct {
			ID string `json:"id"`
		} `json:"listing"`
	}
	_ = json.Unmarshal([]byte(body), &saved)
	status, body = sendJSON(t, h, "POST", "/api/v1/tailorings", map[string]any{"listing_id": saved.Listing.ID})
	if status != 202 {
		t.Fatalf("tailoring %d %s", status, body)
	}
	tailoringID := idOf(body)
	status, body = uploadImport(t, h, "../modules/candidate/importing/testdata/sample-cv.pdf")
	if status != 202 {
		t.Fatalf("import %d %s", status, body)
	}
	importID := idOf(body)

	// Both workers are in their AI call; then the service stops.
	waiting := map[string]bool{aitask.TaskTailor: true, "candidate.import_structure": true}
	for deadline := time.After(20 * time.Second); len(waiting) > 0; {
		select {
		case task := <-held.started:
			delete(waiting, task)
		case <-deadline:
			t.Fatalf("the workers did not start: %v", waiting)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Shutdown.Timeout)
	defer cancel()
	begin := time.Now()
	if err := first.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if elapsed := time.Since(begin); elapsed > 10*time.Second {
		t.Errorf("the stop took %s", elapsed)
	}
	for _, q := range []struct{ table, id string }{{"tailoring.tailoring", tailoringID}, {"candidate.cv_import", importID}} {
		var state string
		var attempts int
		err := db.Pool.QueryRow(context.Background(), `SELECT status || ':' || (lease_until IS NULL)::text, attempts FROM `+q.table+
			` WHERE id = $1`, q.id).Scan(&state, &attempts)
		if err != nil || state != "pending:true" || attempts != 0 {
			t.Errorf("%s after the stop: %s, %d attempts, %v", q.table, state, attempts, err)
		}
	}

	// The next start takes both and finishes them.
	second, h2, _ := newApp(t, db, storage)
	second.RequireStart()
	t.Cleanup(second.RequireStop)
	for _, path := range []string{"/api/v1/tailorings/" + tailoringID, "/api/v1/cv/imports/" + importID} {
		var status int
		var body string
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			status, body = get(t, h2, path)
			if strings.Contains(body, `"status":"ready"`) || strings.Contains(body, `"status":"failed"`) {
				break
			}
		}
		if status != 200 || !strings.Contains(body, `"status":"ready"`) {
			t.Errorf("%s was not finished by the next start: %d %.300s", path, status, body)
		}
	}
}

func sendJSON(t *testing.T, h http.Handler, method, path string, body any) (int, string) {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func uploadImport(t *testing.T, h http.Handler, file string) (int, string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", filepath.Base(file))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = form.Close()
	req := httptest.NewRequestWithContext(context.Background(), "POST", "/api/v1/cv/imports", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func idOf(body string) string {
	var v struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &v)
	return v.ID
}
