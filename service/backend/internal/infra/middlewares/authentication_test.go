package middlewares

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// fakeJwtService accepts exactly one token.
type fakeJwtService struct{ valid string }

func (f fakeJwtService) ValidateToken(token string) (*auth.TokenIdentity, error) {
	if token != f.valid {
		return nil, errors.New("invalid token")
	}
	return &auth.TokenIdentity{Id: "user-1", Roles: []string{"member"}, SessionId: "session-1"}, nil
}

// liveSessions is a SessionChecker with a fixed answer; the zero value says the session is live.
type liveSessions struct {
	revoked bool
	roles   []string
	err     error
}

func (l liveSessions) ActiveRoles(context.Context, string, string) ([]string, bool, error) {
	if l.err != nil {
		return nil, false, l.err
	}
	if l.revoked {
		return nil, false, nil
	}
	if l.roles != nil {
		return l.roles, true, nil
	}
	return []string{"member"}, true, nil
}

func TestAuthenticationMiddleware(t *testing.T) {
	tests := []struct {
		name         string
		cookieName   string
		header       string
		cookie       string
		wantStatus   int
		wantLoggedIn bool
	}{
		{name: "no header, no cookie", cookieName: "session", wantStatus: 200},
		{name: "valid session cookie", cookieName: "session", cookie: "good", wantStatus: 200, wantLoggedIn: true},
		{name: "invalid session cookie is anonymous", cookieName: "session", cookie: "expired", wantStatus: 200},
		{name: "cookie ignored when no cookie name configured", cookieName: "", cookie: "good", wantStatus: 200},
		{name: "valid bearer header", cookieName: "session", header: "Bearer good", wantStatus: 200, wantLoggedIn: true},
		{name: "header wins over cookie", cookieName: "session", header: "Bearer good", cookie: "expired", wantStatus: 200, wantLoggedIn: true},
		{name: "invalid bearer header is rejected", cookieName: "session", header: "Bearer bad", wantStatus: 401},
		{name: "malformed header is rejected", cookieName: "session", header: "Basic abc", wantStatus: 401},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var state auth.AuthState
			var reached bool
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reached = true
				state, _ = auth.FromContext(r.Context())
				w.WriteHeader(http.StatusOK)
			})

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.header != "" {
				req.Header.Set(AUTH_HEADER_KEY, tt.header)
			}
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "session", Value: tt.cookie})
			}

			rec := httptest.NewRecorder()
			NewAuthenticationMiddleware(zap.NewNop(), fakeJwtService{valid: "good"}, liveSessions{}, tt.cookieName)(next).ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantStatus != 200 {
				return
			}
			if !reached {
				t.Fatal("next handler not called")
			}
			if state.LoggedIn != tt.wantLoggedIn {
				t.Errorf("LoggedIn = %v, want %v", state.LoggedIn, tt.wantLoggedIn)
			}
			if tt.wantLoggedIn && (state.Identity == nil || state.Identity.Id != "user-1") {
				t.Errorf("unexpected identity %+v", state.Identity)
			}
		})
	}
}

func TestRejectedSessionCookieIsLoggedWithoutTheToken(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	middleware := NewAuthenticationMiddleware(zap.New(core), fakeJwtService{valid: "good"}, liveSessions{}, "session")

	for _, value := range []string{"good", "", "stale-token-value"} {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		if value != "" {
			req.AddCookie(&http.Cookie{Name: "session", Value: value})
		}
		middleware(next).ServeHTTP(httptest.NewRecorder(), req)
	}

	entries := logs.All()
	if len(entries) != 1 {
		t.Fatalf("got %d warnings, want 1 (only the rejected cookie)", len(entries))
	}
	fields := entries[0].ContextMap()
	if entries[0].Message != "session cookie rejected" || fields["reason"] != "invalid token" || fields["cookie"] != "session" {
		t.Errorf("unexpected log entry %q %v", entries[0].Message, fields)
	}
	for _, field := range fields {
		if field == "stale-token-value" {
			t.Fatal("the token value must never be logged")
		}
	}
}

func TestCookieLoginPassesRoleCheck(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "good"})

	handler := NewAuthenticationMiddleware(zap.NewNop(), fakeJwtService{valid: "good"}, liveSessions{}, "session")(
		RequireLogin()(okHandler),
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
}

// A token that passes its signature check must still have a live session behind it.
func TestSessionCheck(t *testing.T) {
	failed := liveSessions{err: errors.New("database down")}
	tests := []struct {
		name         string
		sessions     auth.SessionChecker
		bearer       bool
		wantStatus   int
		wantLoggedIn bool
	}{
		{name: "live session, cookie", sessions: liveSessions{}, wantStatus: 200, wantLoggedIn: true},
		{name: "live session, bearer", sessions: liveSessions{}, bearer: true, wantStatus: 200, wantLoggedIn: true},
		{name: "revoked session, cookie is anonymous", sessions: liveSessions{revoked: true}, wantStatus: 200},
		{name: "revoked session, bearer is 401", sessions: liveSessions{revoked: true}, bearer: true, wantStatus: 401},
		{name: "check failed, cookie fails closed", sessions: failed, wantStatus: 503},
		{name: "check failed, bearer fails closed", sessions: failed, bearer: true, wantStatus: 503},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var state auth.AuthState
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { state, _ = auth.FromContext(r.Context()) })
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.bearer {
				req.Header.Set(AUTH_HEADER_KEY, "Bearer good")
			} else {
				req.AddCookie(&http.Cookie{Name: "session", Value: "good"})
			}
			rec := httptest.NewRecorder()
			NewAuthenticationMiddleware(zap.NewNop(), fakeJwtService{valid: "good"}, tt.sessions, "session")(next).ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if state.LoggedIn != tt.wantLoggedIn {
				t.Errorf("logged in = %v, want %v", state.LoggedIn, tt.wantLoggedIn)
			}
		})
	}
}

func TestTheSessionsRolesReplaceTheTokens(t *testing.T) {
	var state auth.AuthState
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { state, _ = auth.FromContext(r.Context()) })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "good"})
	sessions := liveSessions{roles: []string{}}
	NewAuthenticationMiddleware(zap.NewNop(), fakeJwtService{valid: "good"}, sessions, "session")(next).ServeHTTP(httptest.NewRecorder(), req)
	if !state.LoggedIn || len(state.Identity.Roles) != 0 {
		t.Fatalf("got %+v, want no roles", state.Identity)
	}
}

type noSidJwtService struct{}

func (noSidJwtService) ValidateToken(string) (*auth.TokenIdentity, error) {
	return &auth.TokenIdentity{Id: "user-1", Roles: []string{"member"}}, nil
}

func TestTokenWithoutSessionIsRefused(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(AUTH_HEADER_KEY, "Bearer anything")
	rec := httptest.NewRecorder()
	NewAuthenticationMiddleware(zap.NewNop(), noSidJwtService{}, liveSessions{}, "session")(okHandler).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
