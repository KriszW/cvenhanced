//go:build integration

package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin/oidclogintest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	listingsstore "github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/KriszW/cvenhanced/service/backend/internal/system"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

// startApp runs the whole application, as main does but without the listener, on db.
func startApp(t *testing.T, db *dbtest.DB) http.Handler {
	t.Helper()
	app, handler, _ := newApp(t, db, t.TempDir())
	app.RequireStart()
	t.Cleanup(app.RequireStop)
	return handler
}

// newApp builds the whole application, as main does but without the listener, on db with its
// uploaded files in storage; extra options go last (e.g. a decorated AI client). The caller starts
// and stops it.
func newApp(t *testing.T, db *dbtest.DB, storage string, extra ...fx.Option) (*fxtest.App, http.Handler, config.Config) {
	t.Helper()
	t.Setenv("SERVICE_ENV", "test")
	t.Setenv("SERVICE_IDENTITY_LOCALOWNER", "true")
	t.Setenv("SERVICE_STORAGE_PATH", storage)
	cfg, err := config.Load("../../config")
	if err != nil {
		t.Fatal(err)
	}
	options, err := Options(Settings{
		Config:       cfg,
		Build:        system.Build{Version: "9.9.9", Commit: "testsha"},
		DatabaseURL:  db.OwnerURL,
		SecretSource: configuration.Source{Provider: "env"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var handler http.Handler
	app := fxtest.New(t, append([]fx.Option{options, fx.Populate(&handler)}, extra...)...)
	return app, handler, cfg
}

func get(t *testing.T, h http.Handler, path string, headers ...string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), "GET", path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, string(body)
}

func TestTheWholeAppOnADatabase(t *testing.T) {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()
	db := dbtest.New(t)
	h := startApp(t, db)

	for _, path := range []string{"/healthz", "/readyz"} {
		if status, body := get(t, h, path); status != 200 {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	status, body := get(t, h, "/api/v1/info")
	if status != 200 || !strings.Contains(body, `"owner_mode":true`) || !strings.Contains(body, `"login_enabled":false`) ||
		!strings.Contains(body, `"env":"test"`) || !strings.Contains(body, `"version":"9.9.9"`) ||
		!strings.Contains(body, `"ai_configured":true`) || !strings.Contains(body, `"ai_provider":"fake"`) {
		t.Errorf("info: %d %s", status, body)
	}
	if status, body := get(t, h, "/api/v1/me"); status != 200 || !strings.Contains(body, `"auth_method":"owner_mode"`) {
		t.Errorf("me: %d %s", status, body)
	}
	// The candidate module runs on the database with the blob store and the renderer wired in.
	if status, body := get(t, h, "/api/v1/cv"); status != 200 || !strings.Contains(body, `"is_sample":true`) {
		t.Errorf("cv: %d %s", status, body)
	}
	if status, _ := get(t, h, "/api/v1/cv/export?format=docx"); status != 200 {
		t.Errorf("docx export: %d", status)
	}

	req := httptest.NewRequestWithContext(context.Background(), "POST", "/api/v1/tokens", strings.NewReader(`{"name":"laptop"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://localhost:8480")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body.String())
	}

	_, metrics := get(t, h, "/metrics")
	for _, name := range []string{"cvenhanced_identity_tokens_created_total", "cvenhanced_http_requests_total", "cvenhanced_audit_events_total", "cvenhanced_commands_total",
		"cvenhanced_cvdoc_render_duration_seconds"} {
		if !strings.Contains(metrics, name) {
			t.Errorf("/metrics has no %s", name)
		}
	}

	// Every module has its schema and its own migration version table.
	ctx := context.Background()
	for _, module := range []string{"identity", "candidate", "jobs", "tailoring", "autofill", "listings", "alerts"} {
		var schemas, versions int
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.schemata WHERE schema_name = $1`, module).Scan(&schemas); err != nil {
			t.Fatal(err)
		}
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name = $1`, "goose_"+module).Scan(&versions); err != nil {
			t.Fatal(err)
		}
		if schemas != 1 || versions != 1 {
			t.Errorf("module %s: %d schemas, %d version tables", module, schemas, versions)
		}
	}

	// Discover, Sources, Search Profile, Main CV suggestions, Alerts filter/inbox, and Discover -> Jobs track work end-to-end.
	if status, body := get(t, h, "/api/v1/sources"); status != 200 || !strings.Contains(body, `"remoteok"`) {
		t.Errorf("sources: %d %s", status, body)
	}
	if status, _ := get(t, h, "/api/v1/search-profile/main-cv-suggestions"); status != 422 {
		t.Errorf("main-cv-suggestions before CV save: %d, want 422", status)
	}
	if status, _ := get(t, h, "/api/v1/discover/listings"); status != 200 {
		t.Errorf("discover listings: %d", status)
	}
	if status, body := get(t, h, "/api/v1/alerts/filter"); status != 200 || !strings.Contains(body, `"available_skills"`) {
		t.Errorf("alerts filter: %d %s", status, body)
	}
	if status, body := get(t, h, "/api/v1/alerts/delivery-status"); status != 200 || !strings.Contains(body, `"webhook_configured":false`) {
		t.Errorf("alerts delivery status: %d %s", status, body)
	}
	if status, _ := get(t, h, "/api/v1/alerts/inbox"); status != 200 {
		t.Errorf("alerts inbox: %d", status)
	}

	// A second instance on the same database finds everything in place: one owner.
	second := startApp(t, db)
	if status, _ := get(t, second, "/readyz"); status != 200 {
		t.Error("second instance not ready")
	}
	var owners int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM identity.owner`).Scan(&owners); err != nil || owners != 1 {
		t.Errorf("%d owners (%v)", owners, err)
	}
}

// A provider without its key never stops startup: AI is then not configured.
func TestTheAppStartsWithoutAnAIKey(t *testing.T) {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()
	t.Setenv("SERVICE_AI_PROVIDER", "openai")
	h := startApp(t, dbtest.New(t))
	if status, _ := get(t, h, "/readyz"); status != 200 {
		t.Fatal("not ready")
	}
	if status, body := get(t, h, "/api/v1/info"); status != 200 || !strings.Contains(body, `"ai_configured":false`) || !strings.Contains(body, `"ai_provider":null`) {
		t.Errorf("info: %d %s", status, body)
	}
}

func TestOIDCLoginEndToEndOnPostgres(t *testing.T) {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()

	provider := oidclogintest.NewProvider(t, "cvenhanced-prod", "oidc-client-secret")
	provider.SetUser("kc-member", oidclogintest.User{
		Username: "krisz",
		Name:     "Krisz",
		Groups:   []string{"cvenhanced-member"},
	})
	provider.SetUser("kc-outsider", oidclogintest.User{
		Username: "outsider",
		Name:     "Outsider",
		Groups:   []string{"other-group"},
	})

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	}))

	db := dbtest.New(t)
	t.Setenv("SERVICE_ENV", "test")
	t.Setenv("SERVICE_STORAGE_PATH", t.TempDir())
	cfg, err := config.Load("../../config")
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://cvenhanced.example"
	cfg.Identity.LocalOwner = false
	cfg.Identity.AllowedOrigins = []string{origin}
	cfg.Login = config.Login{
		Enabled:               true,
		IssuerURL:             provider.Issuer(),
		ClientID:              provider.ClientID,
		RedirectURL:           origin + "/api/auth/callback",
		PostLogoutRedirectURL: origin + "/",
		RequiredGroup:         "cvenhanced-member",
		RoleMappings:          []oidclogin.RoleMapping{{Group: "cvenhanced-member", Roles: []string{permissions.RoleOwner}}},
	}
	cfg.Secrets.OIDCClientSecret = provider.ClientSecret
	cfg.Secrets.SessionSigningKey = privPEM

	options, err := Options(Settings{
		Config:       cfg,
		Build:        system.Build{Version: "1.0.0", Commit: "prodsha"},
		DatabaseURL:  db.OwnerURL,
		SecretSource: configuration.Source{Provider: "env"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var h http.Handler
	fxApp := fxtest.New(t, options, fx.Populate(&h))
	fxApp.RequireStart()
	t.Cleanup(fxApp.RequireStop)

	doReq := func(method, path string, body string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		req := httptest.NewRequestWithContext(context.Background(), method, path, r)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Public info reports login_enabled=true, owner_mode=false.
	infoRec := doReq("GET", "/api/v1/info", "", nil, nil)
	if infoRec.Code != 200 || !strings.Contains(infoRec.Body.String(), `"login_enabled":true`) ||
		!strings.Contains(infoRec.Body.String(), `"owner_mode":false`) {
		t.Fatalf("info: %d %s", infoRec.Code, infoRec.Body.String())
	}

	// 2. Anonymous requests to protected routes get 401; cross-origin/missing-origin auth POSTs get 403.
	if rec := doReq("GET", "/api/v1/me", "", nil, nil); rec.Code != 401 {
		t.Fatalf("anonymous /api/v1/me: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq("GET", "/api/auth/me", "", nil, nil); rec.Code != 401 {
		t.Fatalf("anonymous /api/auth/me: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq("POST", "/api/auth/refresh", "", nil, nil); rec.Code != 403 || !strings.Contains(rec.Body.String(), "ORIGIN_NOT_ALLOWED") {
		t.Fatalf("refresh without origin: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq("POST", "/api/auth/logout", "", nil, map[string]string{"Origin": "https://evil.example"}); rec.Code != 403 {
		t.Fatalf("logout foreign origin: %d %s", rec.Code, rec.Body.String())
	}

	completeLogin := func(subject, returnTo string) *httptest.ResponseRecorder {
		provider.LoginAs(subject)
		startRec := doReq("GET", "/api/auth/login?return_to="+url.QueryEscape(returnTo), "", nil, nil)
		if startRec.Code != http.StatusFound {
			t.Fatalf("login start: %d %s", startRec.Code, startRec.Body.String())
		}
		noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		provResp, err := noRedirect.Get(startRec.Header().Get("Location"))
		if err != nil {
			t.Fatalf("authorize: %v", err)
		}
		_ = provResp.Body.Close()
		cbURL, err := url.Parse(provResp.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return doReq("GET", cbURL.RequestURI(), "", startRec.Result().Cookies(), nil)
	}

	// 3. Non-member is denied and redirected with login_error=not_allowed.
	deniedRec := completeLogin("kc-outsider", "/jobs")
	if deniedRec.Code != http.StatusSeeOther || deniedRec.Header().Get("Location") != "/?login_error=not_allowed" {
		t.Fatalf("outsider callback: %d loc=%q", deniedRec.Code, deniedRec.Header().Get("Location"))
	}

	// 4. Member signs in, receives cookies, and acts as the single owner on /api/v1/*.
	okRec := completeLogin("kc-member", "/jobs")
	if okRec.Code != http.StatusSeeOther || okRec.Header().Get("Location") != "/jobs" {
		t.Fatalf("member callback: %d loc=%q", okRec.Code, okRec.Header().Get("Location"))
	}
	cookies := okRec.Result().Cookies()

	meRec := doReq("GET", "/api/v1/me", "", cookies, nil)
	if meRec.Code != 200 || !strings.Contains(meRec.Body.String(), `"auth_method":"session"`) {
		t.Fatalf("/api/v1/me with OIDC cookie: %d %s", meRec.Code, meRec.Body.String())
	}
	var sessionMe struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(meRec.Body.Bytes(), &sessionMe); err != nil || sessionMe.ID == "" {
		t.Fatalf("decode me: %v %s", err, meRec.Body.String())
	}

	authMeRec := doReq("GET", "/api/auth/me", "", cookies, nil)
	if authMeRec.Code != 200 || !strings.Contains(authMeRec.Body.String(), `"id":"kc-member"`) {
		t.Fatalf("/api/auth/me: %d %s", authMeRec.Code, authMeRec.Body.String())
	}

	// 5. Personal access token created from the OIDC session works for the Chrome extension.
	tokRec := doReq("POST", "/api/v1/tokens", `{"name":"Chrome"}`, cookies, map[string]string{
		"Content-Type": "application/json",
		"Origin":       origin,
	})
	if tokRec.Code != 201 {
		t.Fatalf("create token: %d %s", tokRec.Code, tokRec.Body.String())
	}
	var created struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &created); err != nil || created.Token == "" {
		t.Fatalf("decode token: %v", err)
	}
	extMeRec := doReq("GET", "/api/v1/me", "", nil, map[string]string{
		"Authorization": "Bearer " + created.Token,
		"Origin":        "chrome-extension://abcdefghijklmnop",
	})
	if extMeRec.Code != 200 || !strings.Contains(extMeRec.Body.String(), `"auth_method":"token"`) ||
		!strings.Contains(extMeRec.Body.String(), `"id":"`+sessionMe.ID+`"`) {
		t.Fatalf("extension /api/v1/me: %d %s", extMeRec.Code, extMeRec.Body.String())
	}

	// 6. Same-origin POST /api/auth/refresh succeeds and POST /api/auth/logout revokes the session.
	refreshRec := doReq("POST", "/api/auth/refresh", "", cookies, map[string]string{"Origin": origin})
	if refreshRec.Code != http.StatusNoContent {
		t.Fatalf("refresh: %d %s", refreshRec.Code, refreshRec.Body.String())
	}
	logoutRec := doReq("POST", "/api/auth/logout", "", cookies, map[string]string{"Origin": origin})
	if logoutRec.Code != 200 || !strings.Contains(logoutRec.Body.String(), `"logoutUrl"`) {
		t.Fatalf("logout: %d %s", logoutRec.Code, logoutRec.Body.String())
	}
	// Old session cookie is revoked immediately, while extension personal access token still works.
	if rec := doReq("GET", "/api/v1/me", "", cookies, nil); rec.Code != 401 {
		t.Fatalf("revoked session cookie still worked: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq("GET", "/api/v1/me", "", nil, map[string]string{"Authorization": "Bearer " + created.Token}); rec.Code != 200 {
		t.Fatalf("personal access token broke after session logout: %d %s", rec.Code, rec.Body.String())
	}
}

func TestDiscoverTrackAndMainCVSuggestionsInWholeApp(t *testing.T) {
	telemetry.SetMetricPrefix(config.ServiceName)
	permissions.Register()
	db := dbtest.New(t)
	h := startApp(t, db)
	ctx := context.Background()

	// 1. Saving a Main CV enables GET /api/v1/search-profile/main-cv-suggestions without uploading a file.
	cvPayload, _ := json.Marshal(map[string]any{"revision": 0, "document": cvdoc.Sample()})
	putCV := httptest.NewRequestWithContext(ctx, "PUT", "/api/v1/cv", strings.NewReader(string(cvPayload)))
	putCV.Header.Set("Content-Type", "application/json")
	cvRec := httptest.NewRecorder()
	h.ServeHTTP(cvRec, putCV)
	if cvRec.Code != 200 {
		t.Fatalf("save CV: %d %s", cvRec.Code, cvRec.Body.String())
	}
	status, suggBody := get(t, h, "/api/v1/search-profile/main-cv-suggestions")
	if status != 200 || !strings.Contains(suggBody, `"document_type":"main_cv"`) || !strings.Contains(suggBody, `"skills":[`) {
		t.Fatalf("main-cv-suggestions after CV save: %d %s", status, suggBody)
	}

	// 2. Tracking a discovered listing creates a tracked job, marks the listing saved, and is idempotent.
	discoverID := uuid.Must(uuid.NewV7())
	postingID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	err := pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		f := listingsstore.ListingFields{
			Title:             "Senior Go Engineer",
			Company:           "Example Systems Kft.",
			TitleKey:          "senior go engineer",
			CompanyKey:        "example systems",
			WorkMode:          extract.Remote,
			LocationText:      "Budapest, Hungary",
			Seniority:         extract.Senior,
			EmploymentType:    extract.FullTime,
			SalaryText:        "EUR 70k - 85k",
			Tech:              []string{"Go", "PostgreSQL"},
			RequiredLanguages: []string{"en"},
			Description:       "Build resilient Go APIs.",
			PostedAt:          now.Add(-time.Hour),
		}
		if err := listingsstore.InsertListing(ctx, tx, discoverID, "remoteok", f, now, false); err != nil {
			return err
		}
		return listingsstore.InsertPosting(ctx, tx, listingsstore.NewPosting{
			ID:         postingID,
			ListingID:  discoverID,
			Source:     "remoteok",
			ExternalID: "track-int-1",
			URL:        "https://remoteok.com/remote-jobs/track-int-1",
			Title:      "Senior Go Engineer",
		}, now)
	})
	if err != nil {
		t.Fatal(err)
	}

	trackReq := httptest.NewRequestWithContext(ctx, "POST", "/api/v1/discover/listings/"+discoverID.String()+"/track", nil)
	trackRec := httptest.NewRecorder()
	h.ServeHTTP(trackRec, trackReq)
	if trackRec.Code != 201 {
		t.Fatalf("track discover listing: %d %s", trackRec.Code, trackRec.Body.String())
	}
	var tracked struct {
		Created       bool   `json:"created"`
		JobsListingID string `json:"jobs_listing_id"`
		Status        string `json:"status"`
	}
	if err := json.Unmarshal(trackRec.Body.Bytes(), &tracked); err != nil || !tracked.Created || tracked.JobsListingID == "" || tracked.Status != "saved" {
		t.Fatalf("track response %+v (%v)", tracked, err)
	}

	// Verify the tracked job exists in the jobs tracker and Discover listing became saved.
	jobCode, jobBody := get(t, h, "/api/v1/jobs/listings/"+tracked.JobsListingID)
	if jobCode != 200 || !strings.Contains(jobBody, `"source":"discover"`) || !strings.Contains(jobBody, "Senior Go Engineer") {
		t.Errorf("tracked job: %d %s", jobCode, jobBody)
	}
	discCode, discBody := get(t, h, "/api/v1/discover/listings/"+discoverID.String())
	if discCode != 200 || !strings.Contains(discBody, `"state":"saved"`) {
		t.Errorf("discover listing after track: %d %s", discCode, discBody)
	}

	// Tracking again returns 200 with created=false and the same jobs_listing_id.
	trackAgainReq := httptest.NewRequestWithContext(ctx, "POST", "/api/v1/discover/listings/"+discoverID.String()+"/track", nil)
	trackAgainRec := httptest.NewRecorder()
	h.ServeHTTP(trackAgainRec, trackAgainReq)
	if trackAgainRec.Code != 200 || !strings.Contains(trackAgainRec.Body.String(), `"created":false`) || !strings.Contains(trackAgainRec.Body.String(), tracked.JobsListingID) {
		t.Errorf("re-track: %d %s", trackAgainRec.Code, trackAgainRec.Body.String())
	}
}
