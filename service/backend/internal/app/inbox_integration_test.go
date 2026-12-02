//go:build integration

package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
)

func send(t *testing.T, h http.Handler, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// The shared base's notifications are wired once into the whole app (inbox only): their tables
// and version table exist, Notify writes in the producer's transaction (a rolled-back command
// leaves nothing), and a listing whose deadline is tomorrow is in the inbox at once (the deadline
// change wakes the reminder job), listed, counted and read through the inbox module's routes.
func TestTheInboxInTheWholeApp(t *testing.T) {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()
	db := dbtest.New(t)
	var notifier *notifications.Notifier
	app, h, _ := newApp(t, db, t.TempDir(), fx.Populate(&notifier))
	app.RequireStart()
	t.Cleanup(app.RequireStop)
	ctx := context.Background()

	for _, table := range []string{"notification", "notification_delivery", "notification_preference", "goose_notifications"} {
		var n int
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name = $1`, table).Scan(&n); err != nil || n != 1 {
			t.Errorf("table %s: %d (%v)", table, n, err)
		}
	}

	_, me := get(t, h, "/api/v1/me")
	var owner struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(me), &owner)

	// A command that notifies and then fails leaves nothing behind.
	err := database.InTx(ctx, db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := notifier.Notify(ctx, tx, notifications.Notification{UserID: owner.ID, Type: "jobs.reminder.deadline", Title: "jobs.reminder.deadline"}); err != nil {
			return err
		}
		return errors.New("the command fails after notifying")
	})
	if err == nil || strings.Contains(err.Error(), "notifications:") {
		t.Fatalf("got %v", err)
	}
	if _, raw := get(t, h, "/api/v1/inbox/unread-count"); strings.TrimSpace(raw) != `{"count":0}` {
		t.Fatalf("a rolled-back command notified: %s", raw)
	}

	code, raw := send(t, h, "POST", "/api/v1/jobs/listings/manual", `{"title":"Site Reliability Engineer","company":"Példa Kft.","description_text":"A fictional listing."}`)
	if code != 201 {
		t.Fatalf("listing: %d %s", code, raw)
	}
	var saved struct {
		Listing struct {
			ID string `json:"id"`
		} `json:"listing"`
	}
	_ = json.Unmarshal([]byte(raw), &saved)
	budapest, _ := time.LoadLocation("Europe/Budapest")
	tomorrow := time.Now().In(budapest).AddDate(0, 0, 1).Format(time.DateOnly)
	if code, raw := send(t, h, "PATCH", "/api/v1/jobs/listings/"+saved.Listing.ID, `{"deadline":"`+tomorrow+`"}`); code != 204 {
		t.Fatalf("deadline: %d %s", code, raw)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, raw := get(t, h, "/api/v1/inbox/unread-count"); strings.TrimSpace(raw) == `{"count":1}` {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no reminder in the inbox")
		}
		time.Sleep(50 * time.Millisecond)
	}

	_, raw = get(t, h, "/api/v1/inbox")
	var page struct {
		Items []struct {
			ID     string         `json:"id"`
			Type   string         `json:"type"`
			Link   string         `json:"link"`
			Params map[string]any `json:"params"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &page); err != nil || len(page.Items) != 1 {
		t.Fatalf("inbox %s", raw)
	}
	item := page.Items[0]
	if item.Type != "jobs.reminder.deadline" || item.Link != "/jobs?listing="+saved.Listing.ID || item.Params["title"] != "Site Reliability Engineer" ||
		item.Params["company"] != "Példa Kft." || item.Params["deadline"] != tomorrow || item.Params["listing_id"] != saved.Listing.ID {
		t.Errorf("item %+v", item)
	}
	if code, raw := send(t, h, "POST", "/api/v1/inbox/"+item.ID+"/read", ""); code != 204 {
		t.Fatalf("read: %d %s", code, raw)
	}
	if _, raw := get(t, h, "/api/v1/inbox/unread-count"); strings.TrimSpace(raw) != `{"count":0}` {
		t.Errorf("after reading: %s", raw)
	}

	var outbox int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM notification_delivery`).Scan(&outbox); err != nil || outbox != 0 {
		t.Errorf("%d outbox rows (%v): no external channel is wired", outbox, err)
	}
	_, metrics := get(t, h, "/metrics")
	for _, name := range []string{`cvenhanced_jobs_reminders_created_total{kind="deadline"`, `cvenhanced_notifications_created_total{type="jobs.reminder.deadline"`,
		`job="jobs.create_reminders"`} {
		if !strings.Contains(metrics, name) {
			t.Errorf("/metrics has no %s", name)
		}
	}
}
