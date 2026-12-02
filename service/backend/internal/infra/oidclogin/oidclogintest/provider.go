package oidclogintest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// User is someone the fake provider can sign in.
type User struct {
	Username string
	Name     string
	Groups   []string
}

// Provider is an in-process OpenID provider: discovery, authorization (signs in the user chosen
// with LoginAs, no UI), token endpoint (authorization code with PKCE, refresh token), JWKS,
// userinfo, revocation and end-session. Knobs let tests break single tokens or rotate keys.
type Provider struct {
	Server       *httptest.Server
	ClientID     string
	ClientSecret string

	mu        sync.Mutex
	keys      []*signingKey // published in the JWKS
	signing   *signingKey
	users     map[string]User
	nextUser  string
	codes     map[string]codeGrant
	refreshes map[string]string // refresh token -> subject
	accesses  map[string]string // access token -> subject
	revoked   []string
	jwksHits  int

	nextClaims    func(claims jwt.MapClaims)
	nextSigner    *rsa.PrivateKey
	omitIDRefresh bool
}

type signingKey struct {
	kid string
	key *rsa.PrivateKey
}

type codeGrant struct {
	subject, nonce, challenge, redirectURI string
}

// NewProvider starts a fake provider for clientID/clientSecret and stops it when the test ends.
func NewProvider(t testing.TB, clientID, clientSecret string) *Provider {
	t.Helper()
	p := &Provider{
		ClientID: clientID, ClientSecret: clientSecret,
		users: map[string]User{}, codes: map[string]codeGrant{}, refreshes: map[string]string{}, accesses: map[string]string{},
	}
	key := newKey(t)
	p.keys, p.signing = []*signingKey{key}, key

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /authorize", p.authorize)
	mux.HandleFunc("POST /token", p.token)
	mux.HandleFunc("GET /jwks", p.jwks)
	mux.HandleFunc("GET /userinfo", p.userinfo)
	mux.HandleFunc("POST /revoke", p.revoke)
	mux.HandleFunc("GET /logout", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Server.Close)
	return p
}

// Issuer is the provider's issuer URL.
func (p *Provider) Issuer() string { return p.Server.URL }

// SetUser adds or changes a user (e.g. their groups); RemoveUser disables them, so refreshes fail.
func (p *Provider) SetUser(subject string, u User) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.users[subject] = u
}

func (p *Provider) RemoveUser(subject string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.users, subject)
}

// LoginAs picks the user the next authorization request signs in.
func (p *Provider) LoginAs(subject string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextUser = subject
}

// TamperNextIDToken changes the claims of the next ID token issued (e.g. expiry, nonce, audience).
func (p *Provider) TamperNextIDToken(fn func(claims jwt.MapClaims)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextClaims = fn
}

// SignNextIDTokenWith signs the next ID token with key, which is not in the JWKS.
func (p *Provider) SignNextIDTokenWith(key *rsa.PrivateKey) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextSigner = key
}

// OmitIDTokenOnRefresh makes refresh responses carry no ID token (the client then asks userinfo).
func (p *Provider) OmitIDTokenOnRefresh(omit bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.omitIDRefresh = omit
}

// RotateKey signs with a new key from now on. keepOld keeps the old key in the JWKS (a graceful
// rotation); otherwise it is withdrawn at once.
func (p *Provider) RotateKey(t testing.TB, keepOld bool) {
	key := newKey(t)
	p.mu.Lock()
	defer p.mu.Unlock()
	if keepOld {
		p.keys = append(p.keys, key)
	} else {
		p.keys = []*signingKey{key}
	}
	p.signing = key
}

// JWKSFetches counts JWKS requests.
func (p *Provider) JWKSFetches() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.jwksHits
}

// Revoked lists refresh tokens revoked through the revocation endpoint.
func (p *Provider) Revoked() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.revoked)
}

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	base := p.Server.URL
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/authorize",
		"token_endpoint":                        base + "/token",
		"jwks_uri":                              base + "/jwks",
		"userinfo_endpoint":                     base + "/userinfo",
		"revocation_endpoint":                   base + "/revoke",
		"end_session_endpoint":                  base + "/logout",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
	})
}

func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != p.ClientID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" ||
		q.Get("code_challenge") == "" || !slices.Contains(strings.Fields(q.Get("scope")), "openid") {
		http.Error(w, "bad authorization request", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	subject := p.nextUser
	_, known := p.users[subject]
	code := random()
	if known {
		p.codes[code] = codeGrant{subject: subject, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirectURI: q.Get("redirect_uri")}
	}
	p.mu.Unlock()

	target, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		http.Error(w, "bad redirect_uri", http.StatusBadRequest)
		return
	}
	back := target.Query()
	back.Set("state", q.Get("state"))
	if known {
		back.Set("code", code)
	} else {
		back.Set("error", "access_denied")
	}
	target.RawQuery = back.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound) //nolint:gosec // test helper redirects to caller's redirect_uri
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != p.ClientID || secret != p.ClientSecret {
		oauthError(w, http.StatusUnauthorized, "invalid_client")
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	var subject, nonce string
	includeID := true
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		grant, ok := p.codes[r.PostForm.Get("code")]
		delete(p.codes, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || grant.redirectURI != r.PostForm.Get("redirect_uri") || base64.RawURLEncoding.EncodeToString(sum[:]) != grant.challenge {
			oauthError(w, http.StatusBadRequest, "invalid_grant")
			return
		}
		subject, nonce = grant.subject, grant.nonce
	case "refresh_token":
		s, ok := p.refreshes[r.PostForm.Get("refresh_token")]
		if _, exists := p.users[s]; !ok || !exists || slices.Contains(p.revoked, r.PostForm.Get("refresh_token")) {
			oauthError(w, http.StatusBadRequest, "invalid_grant")
			return
		}
		subject, includeID = s, !p.omitIDRefresh
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type")
		return
	}

	access, refresh := random(), random()
	p.accesses[access], p.refreshes[refresh] = subject, subject
	body := map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": 300, "refresh_token": refresh}
	if includeID {
		idToken, err := p.idToken(subject, nonce)
		if err != nil {
			oauthError(w, http.StatusInternalServerError, "server_error")
			return
		}
		body["id_token"] = idToken
	}
	writeJSON(w, http.StatusOK, body)
}

// idToken signs an ID token for subject; p.mu is held.
func (p *Provider) idToken(subject, nonce string) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{"iss": p.Server.URL, "sub": subject, "aud": p.ClientID, "azp": p.ClientID,
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix()}
	for k, v := range p.userClaims(subject) {
		claims[k] = v
	}
	if nonce != "" {
		claims["nonce"] = nonce
	}
	if p.nextClaims != nil {
		p.nextClaims(claims)
		p.nextClaims = nil
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = p.signing.kid
	key := p.signing.key
	if p.nextSigner != nil {
		key, p.nextSigner = p.nextSigner, nil
	}
	return token.SignedString(key)
}

func (p *Provider) userClaims(subject string) map[string]any {
	u := p.users[subject]
	return map[string]any{"sub": subject, "preferred_username": u.Username, "name": u.Name, "groups": slices.Clone(u.Groups)}
}

func (p *Provider) jwks(w http.ResponseWriter, _ *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.jwksHits++
	keys := []map[string]string{}
	for _, k := range p.keys {
		keys = append(keys, map[string]string{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": k.kid,
			"n": base64.RawURLEncoding.EncodeToString(k.key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(k.key.E)).Bytes()),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (p *Provider) userinfo(w http.ResponseWriter, r *http.Request) {
	token, ok := bearer(r)
	p.mu.Lock()
	defer p.mu.Unlock()
	subject, known := p.accesses[token]
	if _, exists := p.users[subject]; !ok || !known || !exists {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, p.userClaims(subject))
}

func (p *Provider) revoke(w http.ResponseWriter, r *http.Request) {
	id, secret, ok := r.BasicAuth()
	if err := r.ParseForm(); err != nil || !ok || id != p.ClientID || secret != p.ClientSecret {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.revoked = append(p.revoked, r.PostForm.Get("token"))
	w.WriteHeader(http.StatusOK)
}

func bearer(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) <= len(prefix) || h[:len(prefix)] != prefix {
		return "", false
	}
	return h[len(prefix):], true
}

func newKey(t testing.TB) *signingKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return &signingKey{kid: random()[:12], key: key}
}

func random() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("random: %v", err))
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func oauthError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
