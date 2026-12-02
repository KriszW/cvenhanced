package resolve

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
)

type fixture struct {
	store   *storetest.Memory
	owner   domain.Owner
	active  string
	revoked string
	now     time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{store: storetest.New(), now: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)}
	f.owner = domain.Owner{ID: uuid.Must(uuid.NewV7()), Locale: domain.LocaleEN, CreatedAt: f.now, UpdatedAt: f.now}
	other := uuid.Must(uuid.NewV7())
	revokedAt := f.now.Add(-time.Hour)
	err := f.store.InTx(context.Background(), func(ctx context.Context, tx store.Tx) error {
		if _, err := tx.InsertOwnerIfMissing(ctx, f.owner); err != nil {
			return err
		}
		for _, tc := range []struct {
			plaintext *string
			owner     uuid.UUID
			revoked   *time.Time
		}{{&f.active, f.owner.ID, nil}, {&f.revoked, f.owner.ID, &revokedAt}, {new(string), other, nil}} {
			s, err := domain.GenerateToken(nil)
			if err != nil {
				return err
			}
			*tc.plaintext = s.Plaintext.Reveal()
			tok := domain.Token{ID: uuid.Must(uuid.NewV7()), OwnerID: tc.owner, Name: "t", Hash: s.Hash, DisplayPrefix: s.DisplayPrefix, CreatedAt: f.now, RevokedAt: tc.revoked}
			if err := tx.InsertToken(ctx, tok); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) handler(localOwner bool) http.Handler {
	r := New(Params{
		Store:   f.store,
		Owner:   f.owner,
		Config:  config.Identity{LocalOwner: localOwner, AllowedOrigins: []string{"http://localhost:8480"}},
		Clock:   func() time.Time { return f.now },
		Metrics: metrics.New(noop.NewMeterProvider().Meter("")),
	})
	hooks := r.Hooks()
	// What the routes see: the identity and how it was found, and whether the base would still
	// have seen an Authorization header.
	inner := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		method, _ := domain.AuthMethodFrom(req.Context())
		who := "anonymous"
		if id := auth.Current(req.Context()); id != nil {
			who = id.Id
		}
		w.Header().Set("X-Who", who)
		w.Header().Set("X-Method", string(method))
		w.Header().Set("X-Authorization", req.Header.Get("Authorization"))
		w.WriteHeader(http.StatusNoContent)
	})
	h := hooks.BeforeAuthentication(hooks.AfterAuthentication(inner))
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		h.ServeHTTP(w, req.WithContext(httpx.WithErrorWriter(req.Context(), apierrors.Writer)))
	})
}

func TestResolve(t *testing.T) {
	f := newFixture(t)
	ownerID := f.owner.ID.String()
	unknown, _ := domain.GenerateToken(nil)
	tests := []struct {
		name       string
		localOwner bool
		method     string
		origin     string
		authz      string
		status     int
		who        string
		how        domain.AuthMethod
		errName    string
	}{
		{"owner mode, no origin", true, "GET", "", "", 204, ownerID, domain.AuthOwnerMode, ""},
		{"owner mode, own origin", true, "POST", "http://localhost:8480", "", 204, ownerID, domain.AuthOwnerMode, ""},
		{"owner mode, own origin in other case", true, "DELETE", "HTTP://LOCALHOST:8480", "", 204, ownerID, domain.AuthOwnerMode, ""},
		{"owner mode, foreign origin reads anonymously", true, "GET", "http://evil.test", "", 204, "anonymous", "", ""},
		{"owner mode, null origin reads anonymously", true, "GET", "null", "", 204, "anonymous", "", ""},
		{"owner mode, foreign origin may not write", true, "POST", "http://evil.test", "", 403, "", "", apierrors.OriginNotAllowed.Name},
		{"owner mode, null origin may not write", true, "PATCH", "null", "", 403, "", "", apierrors.OriginNotAllowed.Name},
		{"owner mode, foreign origin may not delete", true, "DELETE", "http://localhost:8481", "", 403, "", "", apierrors.OriginNotAllowed.Name},
		{"owner mode off, no origin", false, "GET", "", "", 204, "anonymous", "", ""},
		{"owner mode off, own origin", false, "POST", "http://localhost:8480", "", 204, "anonymous", "", ""},
		{"owner mode off, foreign origin may not write", false, "PUT", "http://evil.test", "", 403, "", "", apierrors.OriginNotAllowed.Name},
		{"token", false, "GET", "", "Bearer " + f.active, 204, ownerID, domain.AuthToken, ""},
		{"token, lower-case scheme", false, "GET", "", "bearer " + f.active, 204, ownerID, domain.AuthToken, ""},
		{"token from a foreign origin may write", false, "POST", "chrome-extension://abc", "Bearer " + f.active, 204, ownerID, domain.AuthToken, ""},
		{"token wins over owner mode", true, "GET", "", "Bearer " + f.active, 204, ownerID, domain.AuthToken, ""},
		{"revoked token", true, "GET", "", "Bearer " + f.revoked, 401, "", "", apierrors.AccessTokenInvalid.Name},
		{"unknown token", true, "GET", "", "Bearer " + unknown.Plaintext.Reveal(), 401, "", "", apierrors.AccessTokenInvalid.Name},
		{"malformed token", true, "GET", "", "Bearer cve_short", 401, "", "", apierrors.AccessTokenInvalid.Name},
		{"other bearer tokens, owner mode off", false, "GET", "", "Bearer x", 204, "anonymous", "", ""},
		{"other bearer tokens are left to the base", true, "GET", "", "Bearer eyJhbGciOiJSUzI1NiJ9.e30.sig", 204, ownerID, domain.AuthOwnerMode, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/api/v1/me", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.authz != "" {
				req.Header.Set("Authorization", tt.authz)
			}
			rec := httptest.NewRecorder()
			f.handler(tt.localOwner).ServeHTTP(rec, req)
			if rec.Code != tt.status {
				t.Fatalf("got %d %s", rec.Code, rec.Body.String())
			}
			if tt.errName != "" {
				if !strings.Contains(rec.Body.String(), `"status_name":"`+tt.errName+`"`) {
					t.Errorf("got %s", rec.Body.String())
				}
				return
			}
			if rec.Header().Get("X-Who") != tt.who || domain.AuthMethod(rec.Header().Get("X-Method")) != tt.how {
				t.Errorf("identity %q via %q", rec.Header().Get("X-Who"), rec.Header().Get("X-Method"))
			}
			// A personal access token never reaches the base, which would refuse it with login off.
			if tt.how == domain.AuthToken && rec.Header().Get("X-Authorization") != "" {
				t.Error("the token header was passed on")
			}
			if strings.Contains(tt.authz, "eyJ") && rec.Header().Get("X-Authorization") == "" {
				t.Error("other Authorization headers are the base's")
			}
		})
	}
}

func TestAnotherOwnersTokenIsRefused(t *testing.T) {
	f := newFixture(t)
	s, _ := domain.GenerateToken(nil)
	other := domain.Token{ID: uuid.Must(uuid.NewV7()), OwnerID: uuid.Must(uuid.NewV7()), Name: "x", Hash: s.Hash, DisplayPrefix: s.DisplayPrefix, CreatedAt: f.now}
	if err := f.store.InTx(context.Background(), func(ctx context.Context, tx store.Tx) error { return tx.InsertToken(ctx, other) }); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+s.Plaintext.Reveal())
	rec := httptest.NewRecorder()
	f.handler(true).ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Errorf("got %d", rec.Code)
	}
}

func TestTheBasesSignInWins(t *testing.T) {
	f := newFixture(t)
	r := New(Params{
		Store:        f.store,
		Owner:        f.owner,
		Config:       config.Identity{LocalOwner: true, AllowedOrigins: []string{"https://cvenhanced.example"}},
		AuthBasePath: "/api/auth",
		Clock:        time.Now,
		Metrics:      metrics.New(noop.NewMeterProvider().Meter("")),
	})
	user := &auth.TokenIdentity{Id: "keycloak-user", UserName: "krisz", Roles: []string{"owner"}, SessionId: "sess-1"}
	run := func(path string) (*auth.TokenIdentity, domain.AuthMethod) {
		var gotID *auth.TokenIdentity
		var gotMethod domain.AuthMethod
		h := r.Hooks().BeforeAuthentication(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			// The base's authentication signed this request in (login on).
			ctx := auth.NewContext(req.Context(), auth.AuthState{LoggedIn: true, Identity: user})
			r.Hooks().AfterAuthentication(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
				gotID = auth.Current(req.Context())
				gotMethod, _ = domain.AuthMethodFrom(req.Context())
			})).ServeHTTP(w, req.WithContext(ctx))
		}))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
		return gotID, gotMethod
	}

	// On /api/v1/* the OIDC session maps to the single owner id and sets auth_method=session.
	gotID, gotMethod := run("/api/v1/me")
	if gotID == nil || gotID.Id != f.owner.ID.String() || gotID.SessionId != "sess-1" || gotID.UserName != "krisz" || gotMethod != domain.AuthSession {
		t.Errorf("/api/v1/me: id=%+v method=%q", gotID, gotMethod)
	}
	// On /api/auth/* the provider subject stays untouched so oidclogin /me and /logout see it.
	authID, _ := run("/api/auth/me")
	if authID == nil || authID.Id != "keycloak-user" || authID.SessionId != "sess-1" {
		t.Errorf("/api/auth/me: id=%+v", authID)
	}
}

func TestAuthPostRequiresSameOrigin(t *testing.T) {
	f := newFixture(t)
	r := New(Params{
		Store:        f.store,
		Owner:        f.owner,
		Config:       config.Identity{LocalOwner: false, AllowedOrigins: []string{"https://cvenhanced.example"}},
		AuthBasePath: "/api/auth",
		Clock:        func() time.Time { return f.now },
		Metrics:      metrics.New(noop.NewMeterProvider().Meter("")),
	})
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.Hooks().BeforeAuthentication(inner).ServeHTTP(w, req.WithContext(httpx.WithErrorWriter(req.Context(), apierrors.Writer)))
	})
	tests := []struct {
		name   string
		method string
		path   string
		origin string
		want   int
	}{
		{"POST refresh without origin refused", "POST", "/api/auth/refresh", "", 403},
		{"POST logout with foreign origin refused", "POST", "/api/auth/logout", "https://evil.example", 403},
		{"POST refresh with own origin allowed", "POST", "/api/auth/refresh", "https://cvenhanced.example", 204},
		{"GET login without origin allowed", "GET", "/api/auth/login", "", 204},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Errorf("got %d %s, want %d", rec.Code, rec.Body.String(), tt.want)
			}
		})
	}
}

func TestPersonalAccessTokenWinsOverSessionCookie(t *testing.T) {
	f := newFixture(t)
	r := New(Params{
		Store:        f.store,
		Owner:        f.owner,
		Config:       config.Identity{LocalOwner: false, AllowedOrigins: []string{"https://cvenhanced.example"}},
		AuthBasePath: "/api/auth",
		Clock:        func() time.Time { return f.now },
		Metrics:      metrics.New(noop.NewMeterProvider().Meter("")),
	})
	var gotMethod domain.AuthMethod
	var gotID string
	h := r.Hooks().BeforeAuthentication(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// Simulate an active cookie session alongside a valid personal access token.
		ctx := auth.NewContext(req.Context(), auth.AuthState{LoggedIn: true, Identity: &auth.TokenIdentity{Id: "keycloak-user"}})
		r.Hooks().AfterAuthentication(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
			gotMethod, _ = domain.AuthMethodFrom(req.Context())
			gotID = auth.Current(req.Context()).Id
		})).ServeHTTP(w, req.WithContext(ctx))
	}))
	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+f.active)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if gotMethod != domain.AuthToken || gotID != f.owner.ID.String() {
		t.Errorf("got method=%q id=%q", gotMethod, gotID)
	}
}

func TestTokenUseIsRecordedAtMostOnceAMinute(t *testing.T) {
	f := newFixture(t)
	h := f.handler(false)
	send := func() {
		req := httptest.NewRequest("GET", "/api/v1/me", nil)
		req.Header.Set("Authorization", "Bearer "+f.active)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 204 {
			t.Fatalf("got %d", rec.Code)
		}
	}
	send()
	send()
	f.now = f.now.Add(59 * time.Second)
	send()
	if f.store.Touches() != 1 {
		t.Errorf("touches %d within a minute", f.store.Touches())
	}
	f.now = f.now.Add(time.Second)
	send()
	if f.store.Touches() != 2 {
		t.Errorf("touches %d after a minute", f.store.Touches())
	}
}

func TestTokenCheckFailsClosedWhenTheStoreIsDown(t *testing.T) {
	f := newFixture(t)
	f.store.FailWith(errors.New("connection refused"))
	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+f.active)
	rec := httptest.NewRecorder()
	f.handler(true).ServeHTTP(rec, req)
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), apierrors.Unavailable.Name) || strings.Contains(rec.Body.String(), "refused") {
		t.Errorf("got %d %s", rec.Code, rec.Body.String())
	}
}
