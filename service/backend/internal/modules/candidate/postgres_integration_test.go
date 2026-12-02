//go:build integration

package candidate_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type pgEnv struct {
	t     *testing.T
	db    *dbtest.DB
	store *store.Postgres
	owner uuid.UUID
	w     candidate.Wiring
	h     http.Handler
	blobs *blobstore.FS
}

func newPG(t *testing.T) *pgEnv { return newPGWith(t, nil) }

// newPGWith is newPG with an AI gateway (nil: not configured).
func newPGWith(t *testing.T, client ai.Client) *pgEnv {
	t.Helper()
	db := dbtest.New(t, database.MigrationSource{Name: candidate.Name, FS: migrations.FS})
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "cvenhanced-test", Environment: "test"},
		func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	e := &pgEnv{t: t, db: db, owner: uuid.Must(uuid.NewV7())}
	e.store = store.NewPostgres(db.Pool, audit.NewWriter(telemetry.Info{Environment: "test"}, zap.NewNop(), tel))
	blobs, err := blobstore.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	renderer, err := cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: "http://127.0.0.1:1", Timeout: time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	e.blobs = blobs
	e.w = candidate.New(candidate.Params{Store: e.store, Blobs: blobs, Renderer: renderer, Clock: time.Now, AI: client,
		NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) }})
	hooks := access.Hooks{
		BeforeAuthentication: func(next http.Handler) http.Handler { return next },
		AfterAuthentication: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				id := &auth.TokenIdentity{Id: e.owner.String(), UserName: "owner", Roles: []string{permissions.RoleOwner}}
				next.ServeHTTP(w, r.WithContext(auth.NewContext(r.Context(), auth.AuthState{LoggedIn: true, Identity: id})))
			})
		},
	}
	e.h = apptest.Handler(t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{e.w.Routes},
		BodyLimits: []middlewares.BodyLimit{candidate.PhotoBodyLimit, candidate.ImportBodyLimit, candidate.ProfileImportBodyLimit}})
	return e
}

func (e *pgEnv) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (e *pgEnv) put(revision int32, name string) (int, string) {
	doc := cvdoc.Sample()
	doc.Basics.Name = name
	rec := apptest.Do(e.t, e.h, apptest.Request{Method: "PUT", Path: "/api/v1/cv", Body: api.SaveMainCv{Revision: revision, Document: doc}})
	return rec.Code, rec.Body.String()
}

func TestTheCVOnPostgres(t *testing.T) {
	e := newPG(t)
	if code, body := e.put(0, "First"); code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	if code, body := e.put(1, "Second"); code != 200 {
		t.Fatalf("second: %d %s", code, body)
	}
	if code, _ := e.put(1, "Stale"); code != http.StatusConflict {
		t.Errorf("stale save: %d", code)
	}
	if n := e.count(`SELECT count(*) FROM candidate.cv_revision WHERE owner_id = $1`, e.owner); n != 1 {
		t.Errorf("%d revisions", n)
	}
	// The stored JSON is the document; it reads back the same.
	cv, err := e.store.MainCV(context.Background(), e.owner)
	if err != nil || cv.Revision != 2 || cv.Document.Basics.Name != "Second" || len(cv.Document.Work) != 3 {
		t.Fatalf("main CV %+v %v", cv.Revision, err)
	}
	var name string
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT document->'basics'->>'name' FROM candidate.main_cv`).Scan(&name); err != nil || name != "Second" {
		t.Errorf("stored JSON: %q %v", name, err)
	}

	// Audit records in the same transaction, with revision numbers only.
	rows, err := e.db.Pool.Query(context.Background(), `SELECT action, target_type, target_id, coalesce(after::text, '') FROM audit_log ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for rows.Next() {
		var action, targetType, targetID, after string
		if err := rows.Scan(&action, &targetType, &targetID, &after); err != nil {
			t.Fatal(err)
		}
		if targetType != store.TargetMainCV || targetID != e.owner.String() || strings.Contains(after, "Second") {
			t.Errorf("audit %s %s %s %s", action, targetType, targetID, after)
		}
		actions = append(actions, action)
	}
	rows.Close()
	if strings.Join(actions, ",") != "candidate.cv.save,candidate.cv.save" {
		t.Errorf("audit actions %v", actions)
	}

	// Restore through the list.
	rec := apptest.Do(t, e.h, apptest.Request{Method: "GET", Path: "/api/v1/cv/revisions"})
	var page api.CvRevisionPage
	apptest.Decode(t, rec, &page)
	if len(page.Items) != 1 || page.Items[0].Name != "First" || page.Items[0].Revision != 1 {
		t.Fatalf("revisions %+v", page)
	}
	rec = apptest.Do(t, e.h, apptest.Request{Method: "POST", Path: "/api/v1/cv/revisions/" + page.Items[0].Id.String() + "/restore"})
	if rec.Code != 200 {
		t.Fatalf("restore %d %s", rec.Code, rec.Body.String())
	}
	if cv, _ := e.store.MainCV(context.Background(), e.owner); cv.Revision != 3 || cv.Document.Basics.Name != "First" {
		t.Errorf("after restore %d %s", cv.Revision, cv.Document.Basics.Name)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'candidate.cv.restore'`); n != 1 {
		t.Errorf("%d restore audits", n)
	}
	apptest.ExpectError(t, apptest.Do(t, e.h, apptest.Request{Method: "POST", Path: "/api/v1/cv/revisions/" + uuid.Must(uuid.NewV7()).String() + "/restore"}),
		apierrors.CvRevisionNotFound)
}

// Two editors creating the CV at the same moment: one wins, the other is told to reload.
func TestTwoFirstSavesAtOnce(t *testing.T) {
	e := newPG(t)
	codes := make([]int, 6)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = e.put(0, "Racer")
		}()
	}
	wg.Wait()
	ok, conflict := 0, 0
	for _, c := range codes {
		switch c {
		case 200:
			ok++
		case http.StatusConflict:
			conflict++
		}
	}
	if ok != 1 || conflict != len(codes)-1 {
		t.Errorf("codes %v", codes)
	}
	if n := e.count(`SELECT count(*) FROM candidate.main_cv`); n != 1 {
		t.Errorf("%d main CVs", n)
	}
}

func TestPhotosAndProfileOnPostgres(t *testing.T) {
	e := newPG(t)
	for range 2 {
		if rec := uploadRequest(t, e.h, photoJPEG(t, 40, 50)); rec.Code != 200 {
			t.Fatalf("upload %d %s", rec.Code, rec.Body.String())
		}
	}
	if n := e.count(`SELECT count(*) FROM candidate.cv_photo WHERE retired_at IS NULL`); n != 1 {
		t.Errorf("%d current photos", n)
	}
	if n := e.count(`SELECT count(*) FROM candidate.cv_photo WHERE retired_at IS NOT NULL`); n != 1 {
		t.Errorf("%d retired photos", n)
	}
	if rec := apptest.Do(t, e.h, apptest.Request{Method: "GET", Path: "/api/v1/cv/photo"}); rec.Code != 200 || rec.Body.Len() == 0 {
		t.Errorf("get photo %d", rec.Code)
	}
	cv, _ := e.w.Candidate.CurrentCV(context.Background(), e.owner)
	if _, err := e.w.Candidate.CVPhoto(context.Background(), e.owner, *cv.Document.Basics.PhotoID); err != nil {
		t.Errorf("contract photo: %v", err)
	}

	profile := map[string]any{
		"contact":            map[string]any{"given_name": "Kim", "family_name": "Example", "email": "kim@example.com", "phone": "", "address": map[string]any{}},
		"links":              map[string]any{"other": []any{}},
		"work_authorisation": map[string]any{"authorised_regions": []any{"EU"}, "needs_sponsorship": false, "visa_status": ""},
		"salary":             map[string]any{"amount": map[string]any{"amount_minor": 9_000_000_000_000, "currency": "EUR"}, "period": "year", "negotiable": false},
		"notice_period_text": "",
		"relocation":         map[string]any{"willing": true, "regions": []any{"AT"}},
		"remote_preference":  "remote",
		"driving_licence":    map[string]any{"has": false, "categories": []any{}},
		"references":         []any{map[string]any{"name": "Sam", "relation": "Lead", "contact": "sam@example.com"}},
	}
	if rec := apptest.Do(t, e.h, apptest.Request{Method: "PUT", Path: "/api/v1/profile", Body: profile}); rec.Code != 204 {
		t.Fatalf("save profile %d %s", rec.Code, rec.Body.String())
	}
	v, err := e.w.Candidate.Profile(context.Background(), e.owner)
	if err != nil || v.IsDefault || v.Profile.Salary.Amount.AmountMinor != 9_000_000_000_000 || v.Profile.RemotePreference != contracts.RemoteRemote {
		t.Errorf("profile %+v %v", v, err)
	}
	var amount int64
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT (profile->'salary'->'amount'->>'amount_minor')::bigint FROM candidate.application_profile`).Scan(&amount); err != nil || amount != 9_000_000_000_000 {
		t.Errorf("stored amount %d %v (an integer, never a float)", amount, err)
	}
	var after string
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT after::text FROM audit_log WHERE action = 'candidate.profile.save'`).Scan(&after)
	if !strings.Contains(after, "changed_fields") || strings.Contains(after, "Sam") || strings.Contains(after, "kim@") {
		t.Errorf("profile audit %s", after)
	}
}

// The app role may never delete history: revisions, photos, the CV or the profile.
func TestTheAppRoleCannotDelete(t *testing.T) {
	e := newPG(t)
	if code, _ := e.put(0, "Kept"); code != 200 {
		t.Fatal("save")
	}
	for _, table := range []string{"candidate.main_cv", "candidate.cv_revision", "candidate.cv_photo", "candidate.application_profile"} {
		_, err := e.db.Pool.Exec(context.Background(), "DELETE FROM "+table)
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: delete gave %v", table, err)
		}
	}
	var raw json.RawMessage
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT document FROM candidate.main_cv`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
}
