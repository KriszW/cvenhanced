package oidclogin_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin/oidclogintest"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

const (
	permView  auth.Permission = "dispensers.view"
	permAdmin auth.Permission = "dispensers.admin"

	alice = "3f1c-alice" // member
	bob   = "77aa-bob"   // signed up at the provider, not in the app's group
)

type recorded struct {
	audit.Entry
	ActorID string
}

type harness struct {
	t       *testing.T
	idp     *oidclogintest.Provider
	store   *oidclogintest.MemoryStore
	login   *oidclogin.Login
	handler http.Handler
	logs    *observer.ObservedLogs
	offset  atomic.Int64 // clock offset in ns

	mu      sync.Mutex
	audits  []recorded
	cookies map[string]*http.Cookie
	secrets []string // values that must never appear in logs
}

func newHarness(t *testing.T, change func(*oidclogin.Config)) *harness {
	t.Helper()
	return newHarnessWithClock(t, change, nil)
}

// newHarnessWithClock builds the harness with now as the login's clock; nil means a clock the
// test moves with advance.
func newHarnessWithClock(t *testing.T, change func(*oidclogin.Config), now func() time.Time) *harness {
	t.Helper()
	auth.Register([]auth.Permission{permView, permAdmin}, auth.RolePermissions{"member": {permView}, "admin": {permView, permAdmin}})
	t.Cleanup(func() { auth.Register(nil, nil) })

	h := &harness{t: t, idp: oidclogintest.NewProvider(t, "example-app", "client-secret"), store: oidclogintest.NewMemoryStore(),
		cookies: map[string]*http.Cookie{}}
	h.idp.SetUser(alice, oidclogintest.User{Username: "alice", Name: "Alice A", Groups: []string{"/example-app-users"}})
	h.idp.SetUser(bob, oidclogintest.User{Username: "bob", Name: "Bob B", Groups: []string{"/other-app"}})

	signing := newPrivateKeyPEM(t)
	public, err := oidclogin.PublicKeyPEM(signing)
	if err != nil {
		t.Fatal(err)
	}
	cfg := oidclogin.Config{
		IssuerURL: h.idp.Issuer(), ClientID: "example-app", RedirectURL: "https://app.example/api/auth/callback",
		PostLogoutRedirectURL: "https://app.example/", RequiredGroup: "example-app-users",
		RoleMappings: []oidclogin.RoleMapping{{Group: "example-app-users", Roles: []string{"member"}}, {Group: "example-app-admins", Roles: []string{"admin"}}},
		ClientSecret: "client-secret", SigningKey: signing,
	}
	if change != nil {
		change(&cfg)
	}
	jwtConfig := &configuration.JwtConfig{PublicKey: public, Issuer: "example-app", Audience: "example-app", SessionCookie: "session"}
	core, logs := observer.New(zapcore.DebugLevel)
	h.logs = logs
	logger := zap.New(core)

	if now == nil {
		now = func() time.Time { return time.Now().UTC().Add(time.Duration(h.offset.Load())) }
	}
	h.login, err = oidclogin.New(oidclogin.Params{
		Config: cfg, JwtConfig: jwtConfig, Store: h.store, Logger: logger,
		Now: now,
		Recorder: func(ctx context.Context, e audit.Entry) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			r := recorded{Entry: e}
			if id := auth.Current(ctx); id != nil {
				r.ActorID = id.Id
			}
			h.audits = append(h.audits, r)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	tokens, err := auth.NewJwtService(jwtConfig)
	if err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	r.Use(middlewares.NewAuthenticationMiddleware(logger, tokens, h.login.SessionChecker(), jwtConfig.SessionCookie))
	h.login.Routes(r)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	r.With(middlewares.RequirePermission(permView)).Get("/api/dispensers", ok)
	r.With(middlewares.RequirePermission(permAdmin)).Post("/api/dispensers", ok)
	h.handler = r
	return h
}

func newPrivateKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

func (h *harness) advance(d time.Duration) { h.offset.Add(int64(d)) }

type testResp struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// do sends a request like a browser on https://app.example would: cookies by path.
func (h *harness) do(method, target string) testResp {
	h.t.Helper()
	req := httptest.NewRequest(method, "https://app.example"+target, nil)
	h.mu.Lock()
	for _, c := range h.cookies {
		if strings.HasPrefix(req.URL.Path, c.Path) {
			req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
	h.mu.Unlock()
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	resp := rec.Result()
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range resp.Cookies() {
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
			h.t.Errorf("cookie %s is not HttpOnly, Secure and SameSite=Lax", c.Name)
		}
		if c.MaxAge < 0 {
			delete(h.cookies, c.Name)
			continue
		}
		h.cookies[c.Name] = c
		h.secrets = append(h.secrets, c.Value)
	}
	return testResp{StatusCode: resp.StatusCode, Header: resp.Header, Body: body}
}

func (h *harness) cookie(name string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c, ok := h.cookies[name]; ok {
		return c.Value
	}
	return ""
}

// startLogin calls {base}/login and returns the provider's authorization URL.
func (h *harness) startLogin(returnTo string) string {
	h.t.Helper()
	target := "/api/auth/login"
	if returnTo != "" {
		target += "?return_to=" + url.QueryEscape(returnTo)
	}
	resp := h.do("GET", target)
	if resp.StatusCode != http.StatusFound {
		h.t.Fatalf("login: status %d", resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

// authorize plays the provider's login page and returns the callback path with its query.
func (h *harness) authorize(authorizeURL, subject string) *url.URL {
	h.t.Helper()
	h.idp.LoginAs(subject)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(authorizeURL)
	if err != nil {
		h.t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		h.t.Fatalf("authorize: status %d", resp.StatusCode)
	}
	callback, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		h.t.Fatal(err)
	}
	if code := callback.Query().Get("code"); code != "" {
		h.mu.Lock()
		h.secrets = append(h.secrets, code)
		h.mu.Unlock()
	}
	return callback
}

func (h *harness) callback(callback *url.URL) testResp {
	h.t.Helper()
	return h.do("GET", callback.RequestURI())
}

func (h *harness) signIn(subject string) testResp {
	h.t.Helper()
	return h.callback(h.authorize(h.startLogin("/dispensers/3"), subject))
}

func (h *harness) actions() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, a := range h.audits {
		out = append(out, a.Action)
	}
	return out
}

func (h *harness) lastAudit() recorded {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.audits[len(h.audits)-1]
}

func loginError(t *testing.T, resp testResp) string {
	t.Helper()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status %d, want a redirect", resp.StatusCode)
	}
	u, _ := url.Parse(resp.Header.Get("Location"))
	return u.Query().Get("login_error")
}

// checkNoLeaks fails if a cookie value, authorization code or provider token appears in any log.
func (h *harness) checkNoLeaks() {
	h.t.Helper()
	secrets := slices.Clone(h.secrets)
	for _, s := range h.store.All() {
		secrets = append(secrets, s.ProviderRefreshToken)
	}
	for _, entry := range h.logs.All() {
		line := entry.Message + fmt.Sprint(entry.ContextMap())
		for _, secret := range secrets {
			if secret != "" && strings.Contains(line, secret) {
				h.t.Errorf("log %q leaks a token or cookie", entry.Message)
			}
		}
	}
}

func TestHappyPath(t *testing.T) {
	h := newHarness(t, nil)

	resp := h.signIn(alice)
	if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusSeeOther || loc != "/dispensers/3" {
		t.Fatalf("callback: %d → %q", resp.StatusCode, loc)
	}
	if strings.Contains(resp.Header.Get("Location"), "token") || strings.Contains(resp.Header.Get("Location"), "code") {
		t.Error("tokens in the URL after the callback")
	}
	if h.cookie("session") == "" || h.cookie("session_refresh") == "" || h.cookie("oidc_flow") != "" {
		t.Fatalf("cookies after login: %v", h.cookies)
	}

	sessions := h.store.All()
	if len(sessions) != 1 || sessions[0].Subject != alice || !slices.Equal(sessions[0].Roles, []string{"member"}) ||
		sessions[0].Username != "alice" || sessions[0].DisplayName != "Alice A" || sessions[0].ProviderRefreshToken == "" {
		t.Fatalf("sessions = %+v", sessions)
	}

	me := h.do("GET", "/api/auth/me")
	var body struct {
		ID          string   `json:"id"`
		DisplayName string   `json:"displayName"`
		Roles       []string `json:"roles"`
		Permissions []string `json:"permissions"`
	}
	if err := json.Unmarshal(me.Body, &body); err != nil || me.StatusCode != http.StatusOK {
		t.Fatalf("me: %d %v", me.StatusCode, err)
	}
	if body.ID != alice || body.DisplayName != "Alice A" || !slices.Equal(body.Permissions, []string{string(permView)}) {
		t.Errorf("me = %+v", body)
	}
	if got := h.do("GET", "/api/dispensers").StatusCode; got != http.StatusOK {
		t.Errorf("member reading dispensers: %d", got)
	}
	if got := h.do("POST", "/api/dispensers").StatusCode; got != http.StatusForbidden {
		t.Errorf("member administering dispensers: %d, want 403", got)
	}

	if a := h.lastAudit(); a.Action != oidclogin.ActionLogin || a.ActorID != alice || a.TargetID != sessions[0].ID {
		t.Errorf("audit = %+v", a)
	}
	h.checkNoLeaks()
}

func TestAccessTokenIsTheBasesJWT(t *testing.T) {
	h := newHarness(t, nil)
	h.signIn(alice)
	claims := auth.JwtClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(h.cookie("session"), &claims); err != nil {
		t.Fatal(err)
	}
	ttl := claims.ExpiresAt.Sub(claims.IssuedAt.Time)
	if claims.Subject != alice || claims.SessionId == "" || claims.Issuer != "example-app" || ttl != 5*time.Minute {
		t.Errorf("claims = %+v (ttl %v)", claims, ttl)
	}
}

func TestReturnToMustBeLocal(t *testing.T) {
	tests := []struct{ returnTo, want string }{
		{"/dispensers", "/dispensers"},
		{"", "/"},
		{"https://evil.example/", "/"},
		{"//evil.example/", "/"},
	}
	for _, tt := range tests {
		t.Run(tt.returnTo, func(t *testing.T) {
			h := newHarness(t, nil)
			resp := h.callback(h.authorize(h.startLogin(tt.returnTo), alice))
			if got := resp.Header.Get("Location"); got != tt.want {
				t.Errorf("redirected to %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCallbackRejects(t *testing.T) {
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		before func(h *harness)
		modify func(h *harness, callback *url.URL)
		want   string
		reason string
	}{
		{"wrong state", nil, func(_ *harness, cb *url.URL) {
			q := cb.Query()
			q.Set("state", "forged")
			cb.RawQuery = q.Encode()
		}, oidclogin.ErrorInvalidRequest, "state_mismatch"},
		{"no flow cookie (login started in another browser)", nil, func(h *harness, _ *url.URL) {
			h.mu.Lock()
			delete(h.cookies, "oidc_flow")
			h.mu.Unlock()
		}, oidclogin.ErrorInvalidRequest, "flow_missing"},
		{"expired flow cookie", nil, func(h *harness, _ *url.URL) { h.advance(11 * time.Minute) }, oidclogin.ErrorInvalidRequest, "flow_missing"},
		{"wrong nonce", func(h *harness) { h.idp.TamperNextIDToken(func(c jwt.MapClaims) { c["nonce"] = "replayed" }) }, nil, oidclogin.ErrorFailed, "nonce_mismatch"},
		{"no nonce", func(h *harness) { h.idp.TamperNextIDToken(func(c jwt.MapClaims) { delete(c, "nonce") }) }, nil, oidclogin.ErrorFailed, "nonce_mismatch"},
		{"expired ID token", func(h *harness) {
			h.idp.TamperNextIDToken(func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Minute).Unix() })
		}, nil, oidclogin.ErrorFailed, "token_invalid"},
		{"ID token for another client", func(h *harness) { h.idp.TamperNextIDToken(func(c jwt.MapClaims) { c["aud"] = "other-client" }) }, nil, oidclogin.ErrorFailed, "token_invalid"},
		{"ID token from another issuer", func(h *harness) {
			h.idp.TamperNextIDToken(func(c jwt.MapClaims) { c["iss"] = "https://evil.example" })
		}, nil, oidclogin.ErrorFailed, "token_invalid"},
		{"badly signed ID token", func(h *harness) { h.idp.SignNextIDTokenWith(otherKey) }, nil, oidclogin.ErrorFailed, "token_invalid"},
		{"authorization code replayed", nil, func(h *harness, cb *url.URL) {
			h.mu.Lock()
			flow := h.cookies["oidc_flow"]
			h.mu.Unlock()
			h.callback(cb) // first use succeeds
			h.mu.Lock()
			h.cookies["oidc_flow"] = flow
			h.mu.Unlock()
		}, oidclogin.ErrorFailed, "exchange_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, nil)
			if tt.before != nil {
				tt.before(h)
			}
			callback := h.authorize(h.startLogin(""), alice)
			before := len(h.store.All())
			if tt.modify != nil {
				tt.modify(h, callback)
				before = len(h.store.All())
			}
			resp := h.callback(callback)
			if got := loginError(t, resp); got != tt.want {
				t.Errorf("login_error = %q, want %q", got, tt.want)
			}
			failures := h.logs.FilterMessage("login failed").All()
			if len(failures) == 0 || failures[len(failures)-1].ContextMap()["reason"] != tt.reason {
				t.Errorf("logged failures %v, want reason %q", failures, tt.reason)
			}
			if len(h.store.All()) != before {
				t.Error("a rejected callback created a session")
			}
			if strings.Contains(resp.Header.Get("Location"), "code=") {
				t.Error("code in the redirect")
			}
			h.checkNoLeaks()
		})
	}
}

func TestUserCancelsAtTheProvider(t *testing.T) {
	h := newHarness(t, nil)
	callback := h.authorize(h.startLogin(""), "nobody-known") // the fake answers access_denied
	if got := loginError(t, h.callback(callback)); got != oidclogin.ErrorCancelled {
		t.Errorf("login_error = %q", got)
	}
}

func TestMissingRequiredGroupIsDeniedAndAudited(t *testing.T) {
	h := newHarness(t, nil)
	if got := loginError(t, h.signIn(bob)); got != oidclogin.ErrorNotAllowed {
		t.Errorf("login_error = %q", got)
	}
	if len(h.store.All()) != 0 || h.cookie("session") != "" {
		t.Error("denied user got a session")
	}
	a := h.lastAudit()
	if a.Action != oidclogin.ActionDenied || a.TargetID != bob || a.After.(map[string]any)["reason"] != "not_member" {
		t.Errorf("audit = %+v", a)
	}
}

func TestRoleMappingFromGroups(t *testing.T) {
	tests := []struct {
		name         string
		groups       []string
		groupsClaim  string
		wantRoles    []string
		adminAllowed bool
	}{
		{"member", []string{"/example-app-users"}, "", []string{"member"}, false},
		{"admin", []string{"/example-app-users", "/example-app-admins"}, "", []string{"admin", "member"}, true},
		{"admin group without the required group", []string{"/example-app-admins"}, "", nil, false},
		{"custom claim name", []string{"/example-app-users"}, "roles", nil, false}, // claim missing → no groups → denied
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, func(c *oidclogin.Config) { c.GroupsClaim = tt.groupsClaim })
			h.idp.SetUser(alice, oidclogintest.User{Username: "alice", Groups: tt.groups})
			h.signIn(alice)
			sessions := h.store.All()
			if tt.wantRoles == nil {
				if len(sessions) != 0 {
					t.Fatalf("expected a denial, got %+v", sessions)
				}
				return
			}
			if len(sessions) != 1 || !slices.Equal(sessions[0].Roles, tt.wantRoles) {
				t.Fatalf("sessions = %+v", sessions)
			}
			admin := h.do("POST", "/api/dispensers").StatusCode == http.StatusOK
			if admin != tt.adminAllowed {
				t.Errorf("admin permission = %v", admin)
			}
		})
	}
}

func TestKeyRotation(t *testing.T) {
	for _, keepOld := range []bool{true, false} {
		t.Run(fmt.Sprintf("old key kept=%v", keepOld), func(t *testing.T) {
			h := newHarness(t, nil)
			if h.signIn(alice).StatusCode != http.StatusSeeOther || len(h.store.All()) != 1 {
				t.Fatal("first login failed")
			}
			fetches := h.idp.JWKSFetches()
			h.idp.RotateKey(t, keepOld)
			if got := h.signIn(alice).Header.Get("Location"); got != "/dispensers/3" {
				t.Fatalf("login after rotation went to %q", got)
			}
			if len(h.store.All()) != 2 || h.idp.JWKSFetches() <= fetches {
				t.Errorf("sessions %d, JWKS fetches %d → %d", len(h.store.All()), fetches, h.idp.JWKSFetches())
			}
		})
	}
}

func TestLogout(t *testing.T) {
	h := newHarness(t, nil)
	h.signIn(alice)
	session := h.store.All()[0]
	oldAccess := h.cookie("session")

	resp := h.do("POST", "/api/auth/logout")
	var body struct {
		LogoutURL string `json:"logoutUrl"`
	}
	if err := json.Unmarshal(resp.Body, &body); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("logout: %d %v", resp.StatusCode, err)
	}
	logoutURL, _ := url.Parse(body.LogoutURL)
	if !strings.HasPrefix(body.LogoutURL, h.idp.Issuer()+"/logout?") || logoutURL.Query().Get("client_id") != "example-app" ||
		logoutURL.Query().Get("post_logout_redirect_uri") != "https://app.example/" || logoutURL.Query().Has("id_token_hint") {
		t.Errorf("logoutUrl = %q", body.LogoutURL)
	}
	if h.cookie("session") != "" || h.cookie("session_refresh") != "" {
		t.Error("cookies not cleared")
	}
	if s := h.store.All()[0]; s.RevokedAt == nil || s.RevokeReason != oidclogin.RevokedLogout {
		t.Errorf("session = %+v", s)
	}
	if !slices.Contains(h.idp.Revoked(), session.ProviderRefreshToken) {
		t.Error("provider refresh token not revoked")
	}
	if a := h.lastAudit(); a.Action != oidclogin.ActionLogout || a.ActorID != alice {
		t.Errorf("audit = %+v", a)
	}

	// A copy of the old access cookie is useless now.
	h.mu.Lock()
	h.cookies["session"] = &http.Cookie{Name: "session", Value: oldAccess, Path: "/"}
	h.mu.Unlock()
	if got := h.do("GET", "/api/dispensers").StatusCode; got != http.StatusUnauthorized {
		t.Errorf("old access token after logout: %d", got)
	}
	// Logging out twice is harmless.
	if got := h.do("POST", "/api/auth/logout").StatusCode; got != http.StatusOK {
		t.Errorf("second logout: %d", got)
	}
	if n := strings.Count(strings.Join(h.actions(), ","), oidclogin.ActionLogout); n != 1 {
		t.Errorf("%d logout audits", n)
	}
	h.checkNoLeaks()
}

// A session revoked by the service (an admin, a "sign out everywhere") stops working at once.
func TestRevokedSessionTakesEffectOnTheNextRequest(t *testing.T) {
	h := newHarness(t, nil)
	h.signIn(alice)
	if err := h.store.RevokeSession(context.Background(), h.store.All()[0].ID, "admin", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := h.do("GET", "/api/dispensers").StatusCode; got != http.StatusUnauthorized {
		t.Errorf("revoked session: %d", got)
	}
	if got := h.do("POST", "/api/auth/refresh").StatusCode; got != http.StatusUnauthorized {
		t.Errorf("refresh of a revoked session: %d", got)
	}
}

func TestRefresh(t *testing.T) {
	tests := []struct {
		name          string
		change        func(h *harness)
		wantStatus    int
		wantRoles     []string
		wantRevoked   string
		wantAudit     string
		omitIDRefresh bool
	}{
		{"unchanged", nil, http.StatusNoContent, []string{"member"}, "", "", false},
		{"promoted at the provider", func(h *harness) {
			h.idp.SetUser(alice, oidclogintest.User{Username: "alice", Groups: []string{"/example-app-users", "/example-app-admins"}})
		}, http.StatusNoContent, []string{"admin", "member"}, "", oidclogin.ActionRolesChanged, false},
		{"promoted, provider sends no ID token on refresh (userinfo)", func(h *harness) {
			h.idp.SetUser(alice, oidclogintest.User{Username: "alice", Groups: []string{"/example-app-users", "/example-app-admins"}})
		}, http.StatusNoContent, []string{"admin", "member"}, "", oidclogin.ActionRolesChanged, true},
		{"removed from the required group", func(h *harness) {
			h.idp.SetUser(alice, oidclogintest.User{Username: "alice", Groups: []string{"/example-app-admins"}})
		}, http.StatusUnauthorized, nil, oidclogin.RevokedNotMember, oidclogin.ActionRefreshDenied, false},
		{"disabled at the provider", func(h *harness) { h.idp.RemoveUser(alice) },
			http.StatusUnauthorized, nil, oidclogin.RevokedProviderRejected, oidclogin.ActionRefreshDenied, false},
		{"idle too long", func(h *harness) { h.advance(8 * 24 * time.Hour) }, http.StatusUnauthorized, nil, "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, nil)
			h.idp.OmitIDTokenOnRefresh(tt.omitIDRefresh)
			h.signIn(alice)
			oldAccess := h.cookie("session")
			h.advance(time.Minute) // past the reuse window: the provider is asked again
			if tt.change != nil {
				tt.change(h)
			}

			resp := h.do("POST", "/api/auth/refresh")
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("refresh: %d, want %d", resp.StatusCode, tt.wantStatus)
			}
			s := h.store.All()[0]
			if tt.wantStatus == http.StatusNoContent {
				if h.cookie("session") == "" || h.cookie("session") == oldAccess || !slices.Equal(s.Roles, tt.wantRoles) {
					t.Errorf("after refresh: roles %v, new access cookie %v", s.Roles, h.cookie("session") != oldAccess)
				}
			} else if h.cookie("session") != "" || h.cookie("session_refresh") != "" {
				t.Error("cookies not cleared after the session ended")
			}
			if tt.wantRevoked != "" && (s.RevokedAt == nil || s.RevokeReason != tt.wantRevoked) {
				t.Errorf("session = %+v, want revoked %q", s, tt.wantRevoked)
			}
			if tt.wantAudit != "" && h.lastAudit().Action != tt.wantAudit {
				t.Errorf("audits = %v, want %s last", h.actions(), tt.wantAudit)
			}
			if tt.wantAudit == "" && slices.Contains(h.actions(), oidclogin.ActionRolesChanged) {
				t.Error("unexpected role change audit")
			}
			h.checkNoLeaks()
		})
	}
}

// Roles changed at the provider apply on the next request after the refresh; the access token
// from before the refresh carries the old roles but the session check overrides them.
func TestRoleChangeAppliesAfterRefresh(t *testing.T) {
	h := newHarness(t, nil)
	h.signIn(alice)
	if got := h.do("POST", "/api/dispensers").StatusCode; got != http.StatusForbidden {
		t.Fatalf("before promotion: %d", got)
	}
	h.idp.SetUser(alice, oidclogintest.User{Username: "alice", Groups: []string{"/example-app-users", "/example-app-admins"}})
	h.advance(time.Minute)
	if got := h.do("POST", "/api/auth/refresh").StatusCode; got != http.StatusNoContent {
		t.Fatalf("refresh: %d", got)
	}
	if got := h.do("POST", "/api/dispensers").StatusCode; got != http.StatusOK {
		t.Errorf("after promotion: %d", got)
	}
}

// Two tabs refreshing together don't spend the provider refresh token twice.
func TestRefreshWithinTheReuseWindowSkipsTheProvider(t *testing.T) {
	h := newHarness(t, nil)
	h.signIn(alice)
	h.idp.RemoveUser(alice) // a provider round trip would now fail
	if got := h.do("POST", "/api/auth/refresh").StatusCode; got != http.StatusNoContent {
		t.Errorf("refresh right after login: %d", got)
	}
	h.advance(time.Minute)
	if got := h.do("POST", "/api/auth/refresh").StatusCode; got != http.StatusUnauthorized {
		t.Errorf("refresh a minute later: %d", got)
	}
}

func TestRefreshWithoutCookie(t *testing.T) {
	h := newHarness(t, nil)
	if got := h.do("POST", "/api/auth/refresh").StatusCode; got != http.StatusUnauthorized {
		t.Errorf("status %d", got)
	}
	if got := h.do("GET", "/api/auth/me").StatusCode; got != http.StatusUnauthorized {
		t.Errorf("me: %d", got)
	}
}

// The provider being down doesn't stop the service starting; login says "unavailable" and a
// refresh answers 503 without ending the session.
func TestProviderUnavailable(t *testing.T) {
	h := newHarness(t, nil)
	h.signIn(alice)
	h.idp.Server.Close()

	signing := newPrivateKeyPEM(t)
	public, _ := oidclogin.PublicKeyPEM(signing)
	down, err := oidclogin.New(oidclogin.Params{
		Config: oidclogin.Config{IssuerURL: h.idp.Issuer(), ClientID: "example-app", RedirectURL: "https://app.example/api/auth/callback",
			RequiredGroup: "example-app-users", ClientSecret: "client-secret", SigningKey: signing},
		JwtConfig: &configuration.JwtConfig{PublicKey: public, Issuer: "example-app", Audience: "example-app", SessionCookie: "session"},
		Store:     oidclogintest.NewMemoryStore(), Logger: zap.NewNop(), Now: time.Now,
		Recorder: func(context.Context, audit.Entry) error { return errors.New("unused") },
	})
	if err != nil {
		t.Fatalf("New with the provider down: %v", err)
	}
	r := chi.NewRouter()
	down.Routes(r)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/auth/login", nil))
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "login_error="+oidclogin.ErrorUnavailable) {
		t.Errorf("login with the provider down → %q", loc)
	}

	h.advance(time.Minute)
	if got := h.do("POST", "/api/auth/refresh").StatusCode; got != http.StatusServiceUnavailable {
		t.Errorf("refresh with the provider down: %d", got)
	}
	if s := h.store.All()[0]; s.RevokedAt != nil {
		t.Error("an outage ended the session")
	}
}

func TestBackchannelURLRewritesServerCalls(t *testing.T) {
	// IssuerURL names an unroutable public origin while BackchannelURL targets the local provider.
	publicIssuer := "http://public.invalid:8480/idp"
	var srv *httptest.Server
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const kid = "k1"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /idp/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 publicIssuer,
			"authorization_endpoint": publicIssuer + "/authorize",
			"token_endpoint":         publicIssuer + "/token",
			"jwks_uri":               publicIssuer + "/jwks.json",
			"end_session_endpoint":   publicIssuer + "/logout",
			"revocation_endpoint":    publicIssuer + "/revoke",
		})
	})
	mux.HandleFunc("GET /idp/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		pub := map[string]string{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": kid,
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{pub}})
	})
	var gotNonce string
	mux.HandleFunc("POST /idp/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": publicIssuer, "sub": alice, "aud": "example-app",
			"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
			"nonce": gotNonce, "preferred_username": "alice", "name": "Alice A",
			"groups": []string{"cvenhanced-member"},
		})
		tok.Header["kid"] = kid
		idTok, _ := tok.SignedString(key)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at-1", "token_type": "Bearer", "expires_in": 300,
			"id_token": idTok, "refresh_token": "rt-1",
		})
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	signing := newPrivateKeyPEM(t)
	public, _ := oidclogin.PublicKeyPEM(signing)
	login, err := oidclogin.New(oidclogin.Params{
		Config: oidclogin.Config{
			IssuerURL:             publicIssuer,
			BackchannelURL:        srv.URL + "/idp",
			ClientID:              "example-app",
			RedirectURL:           "http://localhost:8480/api/auth/callback",
			PostLogoutRedirectURL: "http://localhost:8480/",
			RequiredGroup:         "cvenhanced-member",
			RoleMappings:          []oidclogin.RoleMapping{{Group: "cvenhanced-member", Roles: []string{"owner"}}},
			ClientSecret:          "client-secret",
			SigningKey:            signing,
		},
		JwtConfig: &configuration.JwtConfig{PublicKey: public, Issuer: "example-app", Audience: "example-app", SessionCookie: "session"},
		Store:     oidclogintest.NewMemoryStore(),
		Logger:    zap.NewNop(),
		Now:       time.Now,
		Recorder:  func(context.Context, audit.Entry) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	login.Routes(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/login", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("login status = %d, want 302", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(loc.String(), publicIssuer+"/authorize") {
		t.Fatalf("AuthCodeURL = %q, want public browser prefix %q", loc.String(), publicIssuer+"/authorize")
	}
	// Over http:// RedirectURL, flow cookie must set Secure=false.
	var flowCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "oidc_flow" {
			flowCookie = c
		}
	}
	if flowCookie == nil || flowCookie.Secure {
		t.Fatalf("expected Secure=false flow cookie for http:// RedirectURL, got %+v", flowCookie)
	}
	gotNonce = loc.Query().Get("nonce")

	cbReq := httptest.NewRequest(http.MethodGet, "/api/auth/callback?code=c1&state="+url.QueryEscape(loc.Query().Get("state")), nil)
	cbReq.AddCookie(flowCookie)
	cbRec := httptest.NewRecorder()
	r.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusSeeOther || cbRec.Header().Get("Location") != "/" {
		t.Fatalf("callback status = %d loc = %q", cbRec.Code, cbRec.Header().Get("Location"))
	}
	var sessionSeen bool
	for _, c := range cbRec.Result().Cookies() {
		if c.Name == "session" {
			sessionSeen = true
			if c.Secure {
				t.Errorf("expected Secure=false session cookie for http:// RedirectURL")
			}
		}
	}
	if !sessionSeen {
		t.Fatal("missing session cookie after backchannel login")
	}
}
