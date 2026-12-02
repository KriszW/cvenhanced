//go:build integration

package inbox_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

// The inbox on the shared base's real tables: notifications a producer wrote with Notify are listed
// (both the base's list and the module's unread-only query), counted, read and read all, with the
// audit records in the same transactions.
func TestTheInboxOnPostgres(t *testing.T) {
	db := dbtest.New(t, notifications.Migrations())
	ctx := context.Background()
	tel, err := telemetry.New(ctx, telemetry.Info{Service: "cvenhanced-test", Environment: "test"}, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(ctx) })
	notifier, err := notifications.NewNotifier([]notifications.Type{{Name: "jobs.reminder.deadline"}, {Name: "alerts.listing_matched"}}, nil, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	s := store.NewPostgres(db.Pool, notifications.NewInbox(notifier), audit.NewWriter(telemetry.Info{Environment: "test"}, zap.NewNop(), tel))
	hooks := access.Hooks{BeforeAuthentication: func(next http.Handler) http.Handler { return next }, AfterAuthentication: asOwner}
	h := apptest.Handler(t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{inbox.New(inbox.Params{Store: s}).Routes}})
	do := func(method, path string, headers ...string) (int, string) {
		hs := map[string]string{}
		for i := 0; i+1 < len(headers); i += 2 {
			hs[headers[i]] = headers[i+1]
		}
		rec := apptest.Do(t, h, apptest.Request{Method: method, Path: path, Headers: hs})
		return rec.Code, rec.Body.String()
	}
	page := func(path string) api.InboxPage {
		code, raw := do("GET", path)
		if code != 200 {
			t.Fatalf("%s: %d %s", path, code, raw)
		}
		var p api.InboxPage
		_ = json.Unmarshal([]byte(raw), &p)
		return p
	}

	listing := uuid.Must(uuid.NewV7())
	var ids []uuid.UUID
	var alertID uuid.UUID
	err = database.InTx(ctx, db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		for i := range 5 {
			got, err := notifier.Notify(ctx, tx, notifications.Notification{UserID: owner.String(), Type: "jobs.reminder.deadline",
				Title: "jobs.reminder.deadline", Link: "/jobs?listing=" + listing.String(),
				Data: map[string]any{"listing_id": listing.String(), "title": "Listing", "company": "", "deadline": "2026-12-15", "days": i}})
			if err != nil {
				return err
			}
			ids = append(ids, got...)
		}
		gotAlert, err := notifier.Notify(ctx, tx, notifications.Notification{UserID: owner.String(), Type: "alerts.listing_matched",
			Title: "alerts.listing_matched", Link: "/discover?listing=" + listing.String()})
		if err != nil {
			return err
		}
		alertID = gotAlert[0]
		_, err = notifier.Notify(ctx, tx, notifications.Notification{UserID: otherOwner.String(), Type: "jobs.reminder.deadline", Title: "x"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	first := page("/api/v1/inbox?limit=3")
	if len(first.Items) != 3 || first.NextCursor == nil || first.Items[0].Id != ids[4] || *first.Items[0].Params.Days != 4 ||
		first.Items[0].Params.Deadline.String() != "2026-12-15" || *first.Items[0].Link != "/jobs?listing="+listing.String() {
		t.Fatalf("first page %+v", first)
	}
	second := page("/api/v1/inbox?limit=3&before=" + *first.NextCursor)
	if len(second.Items) != 2 || second.NextCursor != nil || second.Items[1].Id != ids[0] {
		t.Fatalf("second page %+v", second)
	}

	for _, id := range []uuid.UUID{ids[3], ids[1]} {
		if code, raw := do("POST", "/api/v1/inbox/"+id.String()+"/read"); code != 204 {
			t.Fatalf("read: %d %s", code, raw)
		}
	}
	code, raw := do("POST", "/api/v1/inbox/"+uuid.Must(uuid.NewV7()).String()+"/read")
	if code != 404 || !strings.Contains(raw, apierrors.NotificationNotFound.Name) {
		t.Errorf("unknown id: %d %s", code, raw)
	}
	unread := page("/api/v1/inbox?unread=true&limit=2")
	if len(unread.Items) != 2 || unread.Items[0].Id != ids[4] || unread.Items[1].Id != ids[2] || unread.NextCursor == nil || unread.Items[0].ReadAt != nil {
		t.Fatalf("unread page %+v", unread)
	}
	rest := page("/api/v1/inbox?unread=true&limit=2&before=" + *unread.NextCursor)
	if len(rest.Items) != 1 || rest.Items[0].Id != ids[0] || rest.NextCursor != nil {
		t.Fatalf("unread rest %+v", rest)
	}
	if _, raw := do("GET", "/api/v1/inbox/unread-count"); strings.TrimSpace(raw) != `{"count":3}` {
		t.Errorf("count %s", raw)
	}
	if code, raw := do("POST", "/api/v1/inbox/read-all"); code != 204 {
		t.Fatalf("read all: %d %s", code, raw)
	}
	if _, raw := do("GET", "/api/v1/inbox/unread-count"); strings.TrimSpace(raw) != `{"count":0}` {
		t.Errorf("count after reading all %s", raw)
	}
	if _, raw := do("GET", "/api/v1/inbox/unread-count", ownerHeader, otherOwner.String()); strings.TrimSpace(raw) != `{"count":1}` {
		t.Errorf("the other owner's count %s", raw)
	}

	var actions []string
	rows, err := db.Pool.Query(ctx, `SELECT action || ':' || COALESCE(after::text, '') FROM audit_log WHERE actor_id = $1 ORDER BY id`, owner.String())
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var a string
		_ = rows.Scan(&a)
		actions = append(actions, a)
	}
	rows.Close()
	want := []string{`inbox.notification.read:{"read": true}`, `inbox.notification.read:{"read": true}`, `inbox.notification.read_all:{"marked_read": 3}`}
	if strings.Join(actions, " | ") != strings.Join(want, " | ") {
		t.Errorf("audit %v", actions)
	}
	var alertUnread bool
	if err := db.Pool.QueryRow(ctx, `SELECT read_at IS NULL FROM notification WHERE id = $1`, alertID).Scan(&alertUnread); err != nil || !alertUnread {
		t.Errorf("alert notification should stay unread after inbox read-all: unread=%v err=%v", alertUnread, err)
	}
	if code, raw := do("POST", "/api/v1/inbox/"+alertID.String()+"/read"); code != 404 {
		t.Errorf("marking an alert notification via /inbox must 404: %d %s", code, raw)
	}
}
