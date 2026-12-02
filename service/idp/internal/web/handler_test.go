package web_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/idp/internal/config"
	"github.com/KriszW/cvenhanced/service/idp/internal/oidc"
	"github.com/KriszW/cvenhanced/service/idp/internal/store"
	"github.com/KriszW/cvenhanced/service/idp/internal/web"
)

func testEnv(t *testing.T) (*httptest.Server, *http.Client, config.Config) {
	t.Helper()
	st := store.NewMemoryStore()
	var srv *httptest.Server
	cfg := config.Config{
		Port:         8081,
		BasePath:     "/idp",
		IssuerURL:    "http://localhost/idp",
		ClientID:     "cvenhanced",
		ClientSecret: "secret+with/chars",
		RedirectURIs: []string{"http://localhost:8480/api/auth/callback"},
		PostLogoutRedirectURIs: []string{
			"http://localhost:8480/",
		},
		DefaultGroup: "cvenhanced-member",
		DefaultRole:  "owner",
		SessionTTL:   time.Hour,
		CodeTTL:      5 * time.Minute,
		AccessTTL:    5 * time.Minute,
		RefreshTTL:   time.Hour,
	}
	now := time.Now().UTC()
	ctx := context.Background()
	if err := st.UpsertClient(ctx, store.Client{
		ClientID:               cfg.ClientID,
		ClientSecretHash:       store.HashToken(cfg.ClientSecret),
		RedirectURIs:           cfg.RedirectURIs,
		PostLogoutRedirectURIs: cfg.PostLogoutRedirectURIs,
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnsureSigningKey(ctx, now); err != nil {
		t.Fatal(err)
	}
	svc := oidc.New(cfg, st, func() time.Time { return time.Now().UTC() })
	h := web.New(cfg, st, svc, nil, nil)
	srv = httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return srv, client, cfg
}

func extractCSRF(t *testing.T, html string) string {
	t.Helper()
	m := regexp.MustCompile(`name="csrf_token"\s+value="([^"]+)"`).FindStringSubmatch(html)
	if len(m) != 2 {
		t.Fatalf("missing csrf_token hidden input in HTML: %s", html)
	}
	return m[1]
}

func pkceS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestFirstRunSetupLoginAccountManagementAndOIDCFlow(t *testing.T) {
	srv, client, cfg := testEnv(t)
	verifier := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	authQuery := url.Values{
		"client_id":             {cfg.ClientID},
		"redirect_uri":          {cfg.RedirectURIs[0]},
		"response_type":         {"code"},
		"scope":                 {"openid profile"},
		"state":                 {"s-1"},
		"nonce":                 {"n-1"},
		"code_challenge":        {pkceS256(verifier)},
		"code_challenge_method": {"S256"},
	}

	// First-run /authorize presents setup form without inline scripts.
	resp, err := client.Get(srv.URL + "/idp/authorize?" + authQuery.Encode())
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET authorize initial = (%d, %v)", resp.StatusCode, err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	body := string(bodyBytes)
	if strings.Contains(strings.ToLower(body), "<script") {
		t.Fatal("rendered HTML contains forbidden <script> tag")
	}
	csrf := extractCSRF(t, body)

	// Missing/wrong CSRF is rejected.
	badForm := url.Values{"csrf_token": {"wrong"}, "username": {"admin"}}
	badResp, err := client.PostForm(srv.URL+"/idp/setup", badForm)
	if err != nil || badResp.StatusCode != http.StatusForbidden {
		t.Fatalf("setup without valid CSRF = %d, %v", badResp.StatusCode, err)
	}
	_ = badResp.Body.Close()

	// Complete initial admin setup with embedded authorize parameters.
	setupForm := url.Values{
		"csrf_token":            {csrf},
		"has_auth":              {"1"},
		"client_id":             {cfg.ClientID},
		"redirect_uri":          {cfg.RedirectURIs[0]},
		"response_type":         {"code"},
		"scope":                 {"openid profile"},
		"state":                 {"s-1"},
		"nonce":                 {"n-1"},
		"code_challenge":        {pkceS256(verifier)},
		"code_challenge_method": {"S256"},
		"username":              {"admin"},
		"display_name":          {"Site Owner"},
		"email":                 {"admin@example.com"},
		"password":              {"InitialPass123!"},
		"confirm_password":      {"InitialPass123!"},
	}
	setupResp, err := client.PostForm(srv.URL+"/idp/setup", setupForm)
	if err != nil || setupResp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST setup = (%d, %v)", setupResp.StatusCode, err)
	}
	_ = setupResp.Body.Close()
	loc, err := url.Parse(setupResp.Header.Get("Location"))
	if err != nil || loc.Query().Get("state") != "s-1" || loc.Query().Get("code") == "" {
		t.Fatalf("unexpected callback redirect: %s", setupResp.Header.Get("Location"))
	}

	// Token exchange using URL-encoded Basic auth (as oidclogin / x/oauth2 sends).
	tokenReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/idp/token", strings.NewReader(url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {loc.Query().Get("code")},
		"redirect_uri":  {cfg.RedirectURIs[0]},
		"code_verifier": {verifier},
	}.Encode()))
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenReq.SetBasicAuth(url.QueryEscape(cfg.ClientID), url.QueryEscape(cfg.ClientSecret))
	tokResp, err := http.DefaultClient.Do(tokenReq)
	if err != nil || tokResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /token = (%d, %v)", tokResp.StatusCode, err)
	}
	var tokDoc oidc.TokenResponse
	if err := json.NewDecoder(tokResp.Body).Decode(&tokDoc); err != nil {
		t.Fatal(err)
	}
	_ = tokResp.Body.Close()
	if tokDoc.IDToken == "" || tokDoc.RefreshToken == "" {
		t.Fatalf("missing tokens: %+v", tokDoc)
	}

	// Account page & create secondary user while signed in.
	accResp, err := client.Get(srv.URL + "/idp/account")
	if err != nil || accResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /account = (%d, %v)", accResp.StatusCode, err)
	}
	accHTML, _ := io.ReadAll(accResp.Body)
	_ = accResp.Body.Close()
	accCSRF := extractCSRF(t, string(accHTML))
	if !strings.Contains(string(accHTML), "Site Owner") {
		t.Fatal("account page missing user display name")
	}

	createResp, err := client.PostForm(srv.URL+"/idp/account/users", url.Values{
		"csrf_token":   {accCSRF},
		"username":     {"member2"},
		"display_name": {"Member Two"},
		"email":        {"member2@example.com"},
		"password":     {"MemberPass123!"},
	})
	if err != nil || createResp.StatusCode != http.StatusOK {
		t.Fatalf("create user = (%d, %v)", createResp.StatusCode, err)
	}
	_ = createResp.Body.Close()

	// Registered RP logout clears cookie and redirects back cleanly.
	logoutResp, err := client.Get(srv.URL + "/idp/logout?client_id=" + url.QueryEscape(cfg.ClientID) + "&post_logout_redirect_uri=" + url.QueryEscape(cfg.PostLogoutRedirectURIs[0]))
	if err != nil || logoutResp.StatusCode != http.StatusSeeOther || logoutResp.Header.Get("Location") != cfg.PostLogoutRedirectURIs[0] {
		t.Fatalf("GET /logout = (%d, %q, %v)", logoutResp.StatusCode, logoutResp.Header.Get("Location"), err)
	}
	_ = logoutResp.Body.Close()

	// After logout, /account redirects to /login and member2 can sign in.
	accAfter, err := client.Get(srv.URL + "/idp/account")
	if err != nil || accAfter.StatusCode != http.StatusSeeOther {
		t.Fatalf("GET /account after logout = (%d, %v)", accAfter.StatusCode, err)
	}
	_ = accAfter.Body.Close()

	loginPage, _ := client.Get(srv.URL + "/idp/login")
	loginHTML, _ := io.ReadAll(loginPage.Body)
	_ = loginPage.Body.Close()
	loginCSRF := extractCSRF(t, string(loginHTML))

	loginPost, err := client.PostForm(srv.URL+"/idp/login", url.Values{
		"csrf_token": {loginCSRF},
		"username":   {"member2"},
		"password":   {"MemberPass123!"},
	})
	if err != nil || loginPost.StatusCode != http.StatusSeeOther || loginPost.Header.Get("Location") != "/idp/account" {
		t.Fatalf("POST /login member2 = (%d, %q, %v)", loginPost.StatusCode, loginPost.Header.Get("Location"), err)
	}
	_ = loginPost.Body.Close()
}
