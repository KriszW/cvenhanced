package middlewares

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx/httpxtest"
	"github.com/golang-jwt/jwt/v5"
	"go.uber.org/zap"
)

// forgedTokens are tokens an attacker could send to a service without login: well-formed RS256
// with their own key, alg "none", HS256 with an empty or guessable secret.
func forgedTokens(t *testing.T) map[string]string {
	t.Helper()
	claims := jwt.MapClaims{"sub": "admin", "roles": []string{"admin"}, "sid": "s1", "iss": "svc", "aud": "svc",
		"exp": time.Now().Add(time.Hour).Unix()}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rs256, _ := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
	hsEmpty, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(""))
	hsGuess, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("secret"))
	return map[string]string{"rs256 own key": rs256, "alg none": none, "hs256 empty": hsEmpty, "hs256 secret": hsGuess, "garbage": "x.y.z"}
}

// A service without login treats no request as authenticated, whatever headers or cookies it
// sends: public routes see an anonymous request, protected routes answer 401.
func TestLoginOffNoRequestIsAuthenticated(t *testing.T) {
	tokens, err := auth.NewJwtService(&configuration.JwtConfig{Issuer: "svc", Audience: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	if auth.LoginConfigured(tokens) {
		t.Fatal("login configured without a key")
	}
	ew := &httpxtest.Writer{}
	var sawLoggedIn bool
	public := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if state, ok := auth.FromContext(r.Context()); ok && (state.LoggedIn || state.Identity != nil) {
			sawLoggedIn = true
		}
		w.WriteHeader(http.StatusOK)
	})
	chain := func(h http.Handler) http.Handler {
		return NewErrorWriterMiddleware(ew, zap.NewNop())(NewAuthenticationMiddleware(zap.NewNop(), tokens, nil, "session")(h))
	}
	publicH := chain(public)
	privateH := chain(RequireLogin()(public))
	adminH := chain(RequirePermission("admin.manage")(public))

	type attempt struct {
		name    string
		prepare func(*http.Request)
	}
	var attempts []attempt
	for name, tok := range forgedTokens(t) {
		attempts = append(attempts,
			attempt{"bearer " + name, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }},
			attempt{"cookie " + name, func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "session", Value: tok}) }},
			attempt{"other cookie " + name, func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "access_token", Value: tok}) }},
		)
	}
	for _, h := range []string{"X-User-Id", "X-Forwarded-User", "X-Remote-User", "X-Auth-Request-User", "Remote-User"} {
		attempts = append(attempts, attempt{"header " + h, func(r *http.Request) { r.Header.Set(h, "admin") }})
	}
	attempts = append(attempts,
		attempt{"basic auth", func(r *http.Request) { r.SetBasicAuth("admin", "admin") }},
		attempt{"empty bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer ") }},
		attempt{"nothing", func(*http.Request) {}},
	)

	for _, a := range attempts {
		t.Run(a.name, func(t *testing.T) {
			sawLoggedIn = false
			for path, h := range map[string]http.Handler{"public": publicH, "private": privateH, "admin": adminH} {
				req := httptest.NewRequest("GET", "/"+path, nil)
				a.prepare(req)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if sawLoggedIn {
					t.Fatalf("%s: the handler saw a logged-in request", path)
				}
				if path != "public" && rec.Code != http.StatusUnauthorized {
					t.Errorf("%s: %d, want 401", path, rec.Code)
				}
			}
			if req := httptest.NewRequest("GET", "/", nil); func() bool { a.prepare(req); return len(req.Header.Values("Authorization")) > 0 }() {
				// A client that sends a bearer token hears that it doesn't work, even on a public route.
				if p, _ := ew.Last(); p.Status != http.StatusUnauthorized ||
					p.Reason != httpx.ReasonInvalidToken && p.Reason != httpx.ReasonInvalidAuthorizationHeader {
					t.Errorf("last problem %+v", p)
				}
			}
		})
	}
}
