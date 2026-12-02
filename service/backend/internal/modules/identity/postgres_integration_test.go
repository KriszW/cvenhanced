//go:build integration

package identity_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/bootstrap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/zap"
)

type pgEnv struct {
	db    *dbtest.DB
	store *store.Postgres
}

func newPG(t *testing.T) pgEnv {
	t.Helper()
	db := dbtest.New(t, database.MigrationSource{Name: identity.Name, FS: migrations.FS})
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "cvenhanced-test", Environment: "test"},
		func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	writer := audit.NewWriter(telemetry.Info{Environment: "test"}, zap.NewNop(), tel)
	return pgEnv{db: db, store: store.NewPostgres(db.Pool, writer)}
}

func (e pgEnv) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

// Two instances bootstrapping at once, and again later, leave one owner and one audit record.
func TestOwnerBootstrapIsSafeToRunTwice(t *testing.T) {
	e := newPG(t)
	ids := make([]uuid.UUID, 6)
	var wg sync.WaitGroup
	errs := make(chan error, len(ids))
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			owner, err := bootstrap.EnsureOwner(context.Background(), e.store, time.Now, newID)
			ids[i] = owner.ID
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	again, err := bootstrap.EnsureOwner(context.Background(), e.store, time.Now, newID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if id != again.ID {
			t.Fatalf("owners %v and %v", ids, again.ID)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM identity.owner`); n != 1 {
		t.Errorf("%d owners", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action = $1 AND target_id = $2`, store.ActionOwnerCreate, again.ID.String()); n != 1 {
		t.Errorf("%d owner.create audit records", n)
	}
	if again.Locale != domain.LocaleEN || again.DisplayName != "" {
		t.Errorf("owner %+v", again)
	}
}

func TestTokenStore(t *testing.T) {
	e := newPG(t)
	ctx := context.Background()
	owner, err := bootstrap.EnsureOwner(ctx, e.store, time.Now, newID)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	var tokens []domain.Token
	err = e.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		for i := range 5 {
			s, err := domain.GenerateToken(nil)
			if err != nil {
				return err
			}
			// Two tokens share a creation time: paging falls back to the id.
			created := base.Add(time.Duration(min(i, 3)) * time.Second)
			tok := domain.Token{ID: newID(), OwnerID: owner.ID, Name: "t" + string(rune('0'+i)), Hash: s.Hash, DisplayPrefix: s.DisplayPrefix, CreatedAt: created}
			if err := tx.InsertToken(ctx, tok); err != nil {
				return err
			}
			tokens = append(tokens, tok)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := e.store.TokenByHash(ctx, tokens[2].Hash)
	if err != nil || got.ID != tokens[2].ID || !got.CreatedAt.Equal(tokens[2].CreatedAt) || got.LastUsedAt != nil {
		t.Fatalf("by hash: %+v %v", got, err)
	}
	if _, err := e.store.TokenByHash(ctx, strings.Repeat("0", 64)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown hash: %v", err)
	}

	// Pages of two, newest first, each token once.
	var names []string
	var before *paging.Cursor
	for range 5 {
		page, err := e.store.ListTokens(ctx, owner.ID, before, 3)
		if err != nil {
			t.Fatal(err)
		}
		items, next := paging.Page(page, 2, func(t domain.Token) paging.Cursor { return paging.Cursor{Time: t.CreatedAt, ID: t.ID} })
		for _, tok := range items {
			names = append(names, tok.Name)
		}
		if next == nil {
			break
		}
		c, _ := paging.Decode(*next)
		before = &c
	}
	if strings.Join(names, ",") != "t4,t3,t2,t1,t0" {
		t.Errorf("pages %v", names)
	}

	// last_used_at is written at most once a minute.
	at := base.Add(time.Hour)
	for _, step := range []struct {
		at   time.Time
		want time.Time
	}{{at, at}, {at.Add(30 * time.Second), at}, {at.Add(time.Minute), at.Add(time.Minute)}} {
		if err := e.store.TouchToken(ctx, tokens[0].ID, step.at); err != nil {
			t.Fatal(err)
		}
		got, _ := e.store.TokenByHash(ctx, tokens[0].Hash)
		if got.LastUsedAt == nil || !got.LastUsedAt.Equal(step.want) {
			t.Errorf("touch at %v: last used %v, want %v", step.at, got.LastUsedAt, step.want)
		}
	}

	// The app role never deletes identity rows, and never changes the audit log.
	if _, err := e.db.Pool.Exec(ctx, `DELETE FROM identity.personal_access_token WHERE id = $1`, tokens[0].ID); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("the app role deleted a token: %v", err)
	}
	if _, err := e.db.Pool.Exec(ctx, `UPDATE audit_log SET action = 'x'`); err == nil {
		t.Error("the app role changed the audit log")
	}
}

// The HTTP flow on the real store: every command writes its audit record in its transaction,
// and no table or audit record ever holds a token's secret.
func TestIdentityOnPostgres(t *testing.T) {
	e := newPG(t)
	w, err := identity.New(context.Background(), identity.Params{
		Store:  e.store,
		Config: config.Identity{LocalOwner: true, AllowedOrigins: []string{"http://localhost:8480"}},
		Clock:  time.Now,
		NewID:  newID,
		Meter:  noop.NewMeterProvider().Meter(""),
	})
	if err != nil {
		t.Fatal(err)
	}
	h := apptest.Handler(t, apptest.Options{Hooks: &w.Hooks, Routes: []hosting.RouteRegistrar{w.Routes}})
	do := func(method, path string, body any, headers map[string]string) (int, string) {
		rec := apptest.Do(t, h, apptest.Request{Method: method, Path: path, Body: body, Headers: headers})
		return rec.Code, rec.Body.String()
	}

	if status, body := do("PATCH", "/api/v1/me", map[string]string{"display_name": "Alex Example", "locale": "hu"}, nil); status != 204 {
		t.Fatalf("patch: %d %s", status, body)
	}
	status, body := do("POST", "/api/v1/tokens", map[string]string{"name": "laptop"}, nil)
	if status != 201 {
		t.Fatalf("create: %d %s", status, body)
	}
	var created api.CreatedToken
	_ = json.Unmarshal([]byte(body), &created)
	auth := map[string]string{"Authorization": "Bearer " + created.Token, "Origin": "chrome-extension://abcdef"}

	status, body = do("GET", "/api/v1/me", nil, auth)
	if status != 200 || !strings.Contains(body, `"auth_method":"token"`) || !strings.Contains(body, `"display_name":"Alex Example"`) {
		t.Fatalf("me with the token: %d %s", status, body)
	}
	if n := e.count(t, `SELECT count(*) FROM identity.personal_access_token WHERE id = $1 AND last_used_at IS NOT NULL`, created.Id); n != 1 {
		t.Error("the token's use was not recorded")
	}
	if status, body = do("DELETE", "/api/v1/tokens/"+created.Id.String(), nil, auth); status != 204 {
		t.Fatalf("revoke: %d %s", status, body)
	}
	status, body = do("GET", "/api/v1/me", nil, auth)
	if status != http.StatusUnauthorized || !strings.Contains(body, apierrors.AccessTokenInvalid.Name) {
		t.Fatalf("revoked token: %d %s", status, body)
	}

	rows, err := e.db.Pool.Query(context.Background(),
		`SELECT action, target_id, COALESCE(actor_id, ''), env, COALESCE(after::text, ''), COALESCE(trace_id, '') FROM audit_log ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for rows.Next() {
		var action, target, actor, env, after, trace string
		if err := rows.Scan(&action, &target, &actor, &env, &after, &trace); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, action)
		if action != store.ActionOwnerCreate && (actor != w.Owner.ID.String() || trace == "") {
			t.Errorf("%s: actor %q trace %q", action, actor, trace)
		}
		if action == store.ActionTokenCreate && (target != created.Id.String() || !strings.Contains(after, `"display_prefix": "`+created.DisplayPrefix+`"`)) {
			t.Errorf("token.create audit: %s %s", target, after)
		}
	}
	rows.Close()
	want := "identity.owner.create identity.owner.update identity.token.create identity.token.revoke"
	if got := strings.Join(actions, " "); got != want {
		t.Errorf("audit %s", got)
	}

	secret := created.Token[len(domain.TokenPrefix):]
	for _, table := range []string{"identity.personal_access_token", "identity.owner", "audit_log"} {
		if n := e.count(t, `SELECT count(*) FROM `+table+` r WHERE r::text LIKE '%' || $1 || '%'`, secret); n != 0 {
			t.Errorf("%s holds the token's secret", table)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log r WHERE r::text LIKE '%' || $1 || '%'`, domain.HashToken(created.Token)); n != 0 {
		t.Error("the audit log holds the token's hash")
	}
}

// The owner of an earlier release counts as having chosen a language when it shows what the web
// app took for a choice until then: a display name or another language than the default.
func TestLocaleSavedIsFilledForAnExistingOwner(t *testing.T) {
	for _, tt := range []struct {
		name, displayName, locale string
		saved                     bool
	}{
		{"fresh", "", "en", false},
		{"named", "Alex Example", "en", true},
		{"hungarian", "", "hu", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := fstest.MapFS{}
			for _, name := range []string{"00001_create_schema.sql", "00002_owner_and_tokens.sql"} {
				data, err := fs.ReadFile(migrations.FS, name)
				if err != nil {
					t.Fatal(err)
				}
				before[name] = &fstest.MapFile{Data: data}
			}
			db := dbtest.New(t, database.MigrationSource{Name: identity.Name, FS: before})
			now := time.Now().UTC()
			if _, err := db.Pool.Exec(context.Background(), `INSERT INTO identity.owner (id, display_name, locale, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $4)`, newID(), tt.displayName, tt.locale, now); err != nil {
				t.Fatal(err)
			}
			if err := database.Migrate(context.Background(), db.OwnerURL,
				[]database.MigrationSource{{Name: identity.Name, FS: migrations.FS}}, zap.NewNop()); err != nil {
				t.Fatal(err)
			}
			owner, err := store.NewPostgres(db.Pool, nil).Owner(context.Background())
			if err != nil || owner.LocaleSaved != tt.saved || owner.DisplayName != tt.displayName || string(owner.Locale) != tt.locale {
				t.Errorf("after the migration: %+v %v", owner, err)
			}
		})
	}
}

func TestSessionStoreOnPostgres(t *testing.T) {
	e := newPG(t)
	ctx := context.Background()
	sessions := store.NewSessions(e.db.Pool)

	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	hash := oidclogin.HashRefreshToken("refresh-cookie-value")
	s := oidclogin.Session{
		ID:                   newID().String(),
		Subject:              "sub-123",
		Username:             "krisz",
		DisplayName:          "Krisz",
		Roles:                []string{"owner"},
		RefreshTokenHash:     hash,
		ProviderRefreshToken: "provider-rt-1",
		CreatedAt:            now,
		LastRefreshedAt:      now,
		IdleExpiresAt:        now.Add(7 * 24 * time.Hour),
		AbsoluteExpiresAt:    now.Add(30 * 24 * time.Hour),
	}
	if err := sessions.CreateSession(ctx, s); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	got, found, err := sessions.SessionByID(ctx, s.ID)
	if err != nil || !found || got.Subject != "sub-123" || len(got.Roles) != 1 || got.Roles[0] != "owner" {
		t.Fatalf("SessionByID: found=%v err=%v got=%+v", found, err, got)
	}
	byHash, found, err := sessions.SessionByRefreshHash(ctx, hash)
	if err != nil || !found || byHash.ID != s.ID {
		t.Fatalf("SessionByRefreshHash: found=%v err=%v got=%+v", found, err, byHash)
	}
	if _, found, err := sessions.SessionByID(ctx, "not-a-uuid"); err != nil || found {
		t.Fatalf("malformed id: found=%v err=%v", found, err)
	}

	s.DisplayName = "Krisz Updated"
	s.LastRefreshedAt = now.Add(time.Hour)
	s.IdleExpiresAt = now.Add(8 * 24 * time.Hour)
	if err := sessions.UpdateSession(ctx, s); err != nil {
		t.Fatalf("UpdateSession: %v", err)
	}
	got, _, _ = sessions.SessionByID(ctx, s.ID)
	if got.DisplayName != "Krisz Updated" || !got.LastRefreshedAt.Equal(s.LastRefreshedAt) {
		t.Errorf("after update: %+v", got)
	}

	revokedAt := now.Add(2 * time.Hour)
	if err := sessions.RevokeSession(ctx, s.ID, oidclogin.RevokedLogout, revokedAt); err != nil {
		t.Fatalf("RevokeSession: %v", err)
	}
	// Idempotent and blocks subsequent updates.
	if err := sessions.RevokeSession(ctx, s.ID, oidclogin.RevokedNotMember, revokedAt.Add(time.Minute)); err != nil {
		t.Fatalf("second RevokeSession: %v", err)
	}
	s.DisplayName = "Should Not Apply"
	if err := sessions.UpdateSession(ctx, s); err != nil {
		t.Fatalf("UpdateSession after revoke: %v", err)
	}
	got, _, _ = sessions.SessionByID(ctx, s.ID)
	if got.RevokedAt == nil || !got.RevokedAt.Equal(revokedAt) || got.RevokeReason != oidclogin.RevokedLogout || got.DisplayName != "Krisz Updated" {
		t.Errorf("after revoke: %+v", got)
	}
	if _, err := e.db.Pool.Exec(ctx, `DELETE FROM identity.session WHERE id = $1`, s.ID); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("app_runtime must not delete identity.session: %v", err)
	}
}
