package identity_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

const appOrigin = "http://localhost:8480"

type env struct {
	t      *testing.T
	store  *storetest.Memory
	wiring identity.Wiring
	h      http.Handler
	logs   *observer.ObservedLogs
	reader *sdkmetric.ManualReader
	meter  metric.Meter
	now    time.Time
}

func newEnv(t *testing.T, localOwner bool) *env {
	t.Helper()
	telemetry.SetMetricPrefix("cvenhanced")
	e := &env{t: t, store: storetest.New(), reader: sdkmetric.NewManualReader(), now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}
	e.meter = sdkmetric.NewMeterProvider(sdkmetric.WithReader(e.reader)).Meter("test")
	core, logs := observer.New(zap.DebugLevel)
	e.logs = logs
	logger := zap.New(core)
	w, err := identity.New(context.Background(), identity.Params{
		Store:  e.store,
		Config: config.Identity{LocalOwner: localOwner, AllowedOrigins: []string{appOrigin}},
		Clock: func() time.Time {
			e.now = e.now.Add(time.Second)
			return e.now
		},
		NewID:  func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
		Meter:  e.meter,
		Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.wiring = w
	e.h = apptest.Handler(t, apptest.Options{Hooks: &w.Hooks, Routes: []hosting.RouteRegistrar{w.Routes}, Logger: logger})
	return e
}

func (e *env) do(method, path string, body any, headers ...string) (int, string) {
	e.t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(headers); i += 2 {
		h[headers[i]] = headers[i+1]
	}
	rec := apptest.Do(e.t, e.h, apptest.Request{Method: method, Path: path, Body: body, Headers: h})
	return rec.Code, rec.Body.String()
}

func (e *env) createToken(name string, headers ...string) api.CreatedToken {
	e.t.Helper()
	rec := apptest.Do(e.t, e.h, apptest.Request{Method: "POST", Path: "/api/v1/tokens", Body: map[string]string{"name": name}, Headers: pairs(headers)})
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("create token: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		e.t.Errorf("the answer with the secret must not be cached: %q", rec.Header().Get("Cache-Control"))
	}
	var created api.CreatedToken
	apptest.Decode(e.t, rec, &created)
	return created
}

func pairs(kv []string) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

func bearer(token string) []string { return []string{"Authorization", "Bearer " + token} }

func expectError(t *testing.T, status int, body string, want apierrors.Entry) {
	t.Helper()
	var b apierrors.Body
	if err := json.Unmarshal([]byte(body), &b); err != nil || status != want.HTTP || b.StatusName != want.Name || b.StatusCode != want.Code || b.TraceID == "" {
		t.Fatalf("got %d %s, want %d %s", status, body, want.HTTP, want.Name)
	}
}

func TestOwnerModeActsAsTheOwner(t *testing.T) {
	e := newEnv(t, true)
	status, body := e.do("GET", "/api/v1/me", nil)
	var me api.Me
	if err := json.Unmarshal([]byte(body), &me); err != nil || status != 200 {
		t.Fatalf("got %d %s", status, body)
	}
	if me.Id != e.wiring.Owner.ID || me.AuthMethod != api.MeAuthMethodOwnerMode || me.Locale != api.En || me.DisplayName != "" {
		t.Errorf("got %+v", me)
	}
}

func TestEveryIdentityRouteNeedsAnIdentity(t *testing.T) {
	e := newEnv(t, false)
	id := uuid.Must(uuid.NewV7()).String()
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/v1/me", nil},
		{"PATCH", "/api/v1/me", map[string]string{"locale": "hu"}},
		{"GET", "/api/v1/tokens", nil},
		{"POST", "/api/v1/tokens", map[string]string{"name": "laptop"}},
		{"DELETE", "/api/v1/tokens/" + id, nil},
	} {
		status, body := e.do(r.method, r.path, r.body)
		expectError(t, status, body, apierrors.LoginRequired)
	}
	if len(e.store.Audits()) != 1 {
		t.Errorf("only the owner bootstrap is audited: %+v", e.store.Audits())
	}
}

func TestForeignOrigins(t *testing.T) {
	e := newEnv(t, true)
	id := uuid.Must(uuid.NewV7()).String()
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{"PATCH", "/api/v1/me", map[string]string{"locale": "hu"}},
		{"POST", "/api/v1/tokens", map[string]string{"name": "laptop"}},
		{"DELETE", "/api/v1/tokens/" + id, nil},
	} {
		status, body := e.do(r.method, r.path, r.body, "Origin", "http://evil.test")
		expectError(t, status, body, apierrors.OriginNotAllowed)
	}
	// A read from a foreign origin gets no owner identity.
	status, body := e.do("GET", "/api/v1/me", nil, "Origin", "http://evil.test")
	expectError(t, status, body, apierrors.LoginRequired)
	// The app's own origin is the owner.
	if status, body := e.do("PATCH", "/api/v1/me", map[string]string{"locale": "hu"}, "Origin", appOrigin); status != 204 {
		t.Errorf("own origin: %d %s", status, body)
	}
	if len(e.store.Tokens()) != 0 {
		t.Error("a refused request changed data")
	}
}

func TestTokenLifecycle(t *testing.T) {
	e := newEnv(t, true)
	created := e.createToken("  Chrome on my laptop  ", "Origin", appOrigin)
	if created.Name != "Chrome on my laptop" || !domain.WellFormedToken(created.Token) || created.DisplayPrefix != created.Token[4:12] {
		t.Fatalf("got %+v", created)
	}

	// The token works without owner mode, from any origin, and says so.
	tokenOnly := e.withLocalOwner(false)
	status, body := tokenOnly.do("GET", "/api/v1/me", nil, append(bearer(created.Token), "Origin", "chrome-extension://abcdef")...)
	if status != 200 || !strings.Contains(body, `"auth_method":"token"`) {
		t.Fatalf("token: %d %s", status, body)
	}
	if status, body := tokenOnly.do("POST", "/api/v1/tokens", map[string]string{"name": "second"}, append(bearer(created.Token), "Origin", "chrome-extension://abcdef")...); status != 201 {
		t.Fatalf("a token may write from the extension: %d %s", status, body)
	}

	// Revoke: 204, again 204 (one audit record), then the token is refused.
	path := "/api/v1/tokens/" + created.Id.String()
	for range 2 {
		if status, body := e.do("DELETE", path, nil); status != 204 {
			t.Fatalf("revoke: %d %s", status, body)
		}
	}
	status, body = tokenOnly.do("GET", "/api/v1/me", nil, bearer(created.Token)...)
	expectError(t, status, body, apierrors.AccessTokenInvalid)

	status, body = e.do("DELETE", "/api/v1/tokens/"+uuid.Must(uuid.NewV7()).String(), nil)
	expectError(t, status, body, apierrors.TokenNotFound)

	var actions []string
	for _, a := range e.store.Audits() {
		actions = append(actions, a.Action)
		if a.Action != store.ActionOwnerCreate && a.ActorID != e.wiring.Owner.ID.String() {
			t.Errorf("%s audited without the owner as actor", a.Action)
		}
	}
	want := "identity.owner.create identity.token.create identity.token.create identity.token.revoke"
	if got := strings.Join(actions, " "); got != want {
		t.Errorf("audit %s", got)
	}
	if got := e.counter("cvenhanced_identity_tokens_created"); got != 2 {
		t.Errorf("tokens created metric %d", got)
	}
	if got := e.counter("cvenhanced_identity_tokens_revoked"); got != 1 {
		t.Errorf("tokens revoked metric %d", got)
	}
}

// withLocalOwner serves the same store and owner with another local-owner setting.
func (e *env) withLocalOwner(on bool) *env {
	w, err := identity.New(context.Background(), identity.Params{
		Store:  e.store,
		Config: config.Identity{LocalOwner: on, AllowedOrigins: []string{appOrigin}},
		Clock:  time.Now,
		NewID:  func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
		Meter:  e.meter,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	other := *e
	other.wiring = w
	other.h = apptest.Handler(e.t, apptest.Options{Hooks: &w.Hooks, Routes: []hosting.RouteRegistrar{w.Routes}})
	return &other
}

// No answer, stored record or log line ever carries a token's secret again after the answer that
// created it, and none ever carries its hash.
func TestTokenSecretsNeverComeBack(t *testing.T) {
	e := newEnv(t, true)
	created := e.createToken("laptop")
	secret := created.Token
	hash := domain.HashToken(secret)
	random := secret[len(domain.TokenPrefix):]

	var answers []string
	for _, path := range []string{"/api/v1/tokens", "/api/v1/me", "/api/v1/tokens?limit=1"} {
		_, body := e.do("GET", path, nil)
		answers = append(answers, body)
		_, body = e.do("GET", path, nil, bearer(secret)...)
		answers = append(answers, body)
	}
	_, body := e.do("DELETE", "/api/v1/tokens/"+created.Id.String(), nil)
	answers = append(answers, body)
	_, body = e.do("GET", "/api/v1/me", nil, bearer(secret)...)
	answers = append(answers, body)
	for _, a := range answers {
		if strings.Contains(a, random) || strings.Contains(a, hash) {
			t.Errorf("an answer carries the token: %s", a)
		}
	}
	for _, a := range e.store.Audits() {
		data, _ := json.Marshal(a)
		if strings.Contains(string(data), random) || strings.Contains(string(data), hash) {
			t.Errorf("an audit record carries the token: %s", data)
		}
	}
	for _, entry := range e.logs.All() {
		line := entry.Message + fmt.Sprint(entry.ContextMap())
		if strings.Contains(line, random) || strings.Contains(line, hash) {
			t.Errorf("a log line carries the token: %s", line)
		}
	}
	for _, tok := range e.store.Tokens() {
		if strings.Contains(fmt.Sprintf("%+v", tok), random) {
			t.Error("the stored token holds its secret")
		}
	}
}

func TestUpdateMe(t *testing.T) {
	e := newEnv(t, true)
	if _, body := e.do("GET", "/api/v1/me", nil); !strings.Contains(body, `"locale_saved":false`) {
		t.Errorf("a new owner has chosen no language: %s", body)
	}
	if status, body := e.do("PATCH", "/api/v1/me", map[string]string{"display_name": "Alex"}); status != 204 {
		t.Fatalf("got %d %s", status, body)
	}
	if _, body := e.do("GET", "/api/v1/me", nil); !strings.Contains(body, `"locale_saved":false`) {
		t.Errorf("a name alone chooses no language: %s", body)
	}
	if status, body := e.do("PATCH", "/api/v1/me", map[string]string{"display_name": " Alex Example ", "locale": "hu"}); status != 204 {
		t.Fatalf("got %d %s", status, body)
	}
	_, body := e.do("GET", "/api/v1/me", nil)
	if !strings.Contains(body, `"display_name":"Alex Example"`) || !strings.Contains(body, `"locale":"hu"`) ||
		!strings.Contains(body, `"locale_saved":true`) {
		t.Errorf("got %s", body)
	}
	if status, _ := e.do("PATCH", "/api/v1/me", map[string]string{"locale": "en"}); status != 204 {
		t.Fatal("locale only")
	}
	_, body = e.do("GET", "/api/v1/me", nil)
	if !strings.Contains(body, `"display_name":"Alex Example"`) || !strings.Contains(body, `"locale":"en"`) ||
		!strings.Contains(body, `"locale_saved":true`) {
		t.Errorf("a field left out must stay: %s", body)
	}

	tests := []struct {
		name  string
		body  any
		field string
	}{
		{"blank name", map[string]string{"display_name": "   "}, "/display_name"},
		{"empty name", map[string]string{"display_name": ""}, "/display_name"},
		{"unknown locale", map[string]string{"locale": "fr"}, "/locale"},
		{"nothing", map[string]string{}, ""},
		{"unknown field", map[string]string{"email": "a@b.c"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := e.do("PATCH", "/api/v1/me", tt.body)
			expectError(t, status, body, apierrors.ValidationFailed)
			if !strings.Contains(body, `"field":"`+tt.field) {
				t.Errorf("got %s", body)
			}
		})
	}
	audits := e.store.Audits()
	last := audits[len(audits)-1]
	if len(audits) != 4 || last.Action != store.ActionOwnerUpdate {
		t.Fatalf("audit %+v", audits)
	}
	before, _ := json.Marshal(last.Before)
	after, _ := json.Marshal(last.After)
	if string(before) != `{"display_name":"Alex Example","locale":"hu","locale_saved":true}` ||
		string(after) != `{"display_name":"Alex Example","locale":"en","locale_saved":true}` {
		t.Errorf("audit before %s after %s", before, after)
	}
}

func TestTokenListPages(t *testing.T) {
	e := newEnv(t, true)
	for i := range 5 {
		e.createToken(fmt.Sprintf("token %d", i))
	}
	var seen []string
	path := "/api/v1/tokens?limit=2"
	for pages := 0; ; pages++ {
		status, body := e.do("GET", path, nil)
		if status != 200 || pages > 3 {
			t.Fatalf("got %d %s", status, body)
		}
		var page api.TokenPage
		if err := json.Unmarshal([]byte(body), &page); err != nil {
			t.Fatal(err)
		}
		for _, tok := range page.Items {
			seen = append(seen, tok.Name)
			if tok.RevokedAt != nil || tok.DisplayPrefix == "" {
				t.Errorf("token %+v", tok)
			}
		}
		if page.NextCursor == nil {
			break
		}
		path = "/api/v1/tokens?limit=2&before=" + *page.NextCursor
	}
	if strings.Join(seen, ",") != "token 4,token 3,token 2,token 1,token 0" {
		t.Errorf("newest first, each once: %v", seen)
	}
	status, body := e.do("GET", "/api/v1/tokens?before=not-a-cursor", nil)
	expectError(t, status, body, apierrors.ValidationFailed)
	if !strings.Contains(body, `"field":"before"`) {
		t.Errorf("got %s", body)
	}
	_, body = e.do("GET", "/api/v1/tokens", nil)
	if !strings.Contains(body, `"next_cursor":null`) {
		t.Errorf("the last page says next_cursor null: %s", body)
	}
}

func TestEmptyTokenListIsAnEmptyArray(t *testing.T) {
	e := newEnv(t, true)
	_, body := e.do("GET", "/api/v1/tokens", nil)
	if strings.TrimSpace(body) != `{"items":[],"next_cursor":null}` {
		t.Errorf("got %s", body)
	}
}

func TestCreateTokenValidation(t *testing.T) {
	e := newEnv(t, true)
	for name, body := range map[string]any{
		"blank":     map[string]string{"name": "   "},
		"too long":  map[string]string{"name": strings.Repeat("x", 101)},
		"missing":   map[string]string{},
		"not JSON":  "{",
		"no body":   nil,
		"extra key": map[string]any{"name": "x", "scopes": []string{"all"}},
	} {
		t.Run(name, func(t *testing.T) {
			status, b := e.do("POST", "/api/v1/tokens", body)
			expectError(t, status, b, apierrors.ValidationFailed)
		})
	}
	if len(e.store.Tokens()) != 0 {
		t.Error("an invalid request stored a token")
	}
}

func (e *env) counter(name string) int64 {
	e.t.Helper()
	var rm metricdata.ResourceMetrics
	if err := e.reader.Collect(context.Background(), &rm); err != nil {
		e.t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			var total int64
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				total += dp.Value
			}
			return total
		}
	}
	return 0
}
