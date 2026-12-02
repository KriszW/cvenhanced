package middlewares

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
)

var okHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
})

func requestWith(state *auth.AuthState) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	if state != nil {
		req = req.WithContext(auth.NewContext(req.Context(), *state))
	}
	return req
}

func loggedIn(roles ...string) *auth.AuthState {
	return &auth.AuthState{LoggedIn: true, Identity: &auth.TokenIdentity{Id: "1", Roles: roles}}
}

const (
	permView  auth.Permission = "things.view"
	permWrite auth.Permission = "things.write"
)

func registerTestPermissions(t *testing.T) {
	t.Helper()
	auth.Register([]auth.Permission{permView, permWrite}, auth.RolePermissions{
		"member": {permView},
		"editor": {permView, permWrite},
	})
	t.Cleanup(func() { auth.Register(nil, nil) })
}

func TestRequirePermission(t *testing.T) {
	registerTestPermissions(t)
	tests := []struct {
		name       string
		permission auth.Permission
		state      *auth.AuthState
		want       int
	}{
		{"no auth state", permView, nil, http.StatusUnauthorized},
		{"anonymous (nil identity)", permView, &auth.AuthState{LoggedIn: false}, http.StatusUnauthorized},
		{"logged-in flag without identity", permView, &auth.AuthState{LoggedIn: true}, http.StatusUnauthorized},
		{"no roles", permView, loggedIn(), http.StatusForbidden},
		{"member can view", permView, loggedIn("Member"), http.StatusOK},
		{"member cannot write", permWrite, loggedIn("Member"), http.StatusForbidden},
		{"editor can write", permWrite, loggedIn("member", "editor"), http.StatusOK},
		{"editor cannot view audit", auth.PermAuditView, loggedIn("Editor"), http.StatusForbidden},
		{"admin can view audit", auth.PermAuditView, loggedIn("Admin"), http.StatusOK},
		{"unknown role grants nothing", permView, loggedIn("Moderator"), http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			RequirePermission(tt.permission)(okHandler).ServeHTTP(rec, requestWith(tt.state))
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestRequireLogin(t *testing.T) {
	for _, tt := range []struct {
		state *auth.AuthState
		want  int
	}{
		{nil, http.StatusUnauthorized},
		{&auth.AuthState{LoggedIn: false}, http.StatusUnauthorized},
		{loggedIn(), http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		RequireLogin()(okHandler).ServeHTTP(rec, requestWith(tt.state))
		if rec.Code != tt.want {
			t.Errorf("state %+v: status = %d, want %d", tt.state, rec.Code, tt.want)
		}
	}
}

func TestAuthorizationErrorsUseJSONShape(t *testing.T) {
	cases := []struct {
		state *auth.AuthState
		code  string
	}{
		{&auth.AuthState{LoggedIn: false}, httpx.ReasonUnauthorized},
		{loggedIn("Member"), httpx.ReasonForbidden},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		RequirePermission(auth.PermAuditView)(okHandler).ServeHTTP(rec, requestWith(c.state))

		var body httpx.ErrorResponse
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("not JSON: %v", err)
		}
		if body.Error.Code != c.code || rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Errorf("got code %q content-type %q, want %q", body.Error.Code, rec.Header().Get("Content-Type"), c.code)
		}
	}
}
