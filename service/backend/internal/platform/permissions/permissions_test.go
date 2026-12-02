package permissions

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
)

func TestGuard(t *testing.T) {
	Register()
	restore := auth.SetRolePermissionsForTest("reader", "cv.read")
	defer restore()
	owner := &auth.TokenIdentity{Id: "o", Roles: []string{RoleOwner}}
	reader := &auth.TokenIdentity{Id: "r", Roles: []string{"reader"}}
	tests := []struct {
		name        string
		requirement string
		as          *auth.TokenIdentity
		status      int
	}{
		{"public, anonymous", Public, nil, 204},
		{"signed-in, anonymous", SignedIn, nil, 401},
		{"signed-in, owner", SignedIn, owner, 204},
		{"permission, anonymous", "cv.read", nil, 401},
		{"permission, granted", "cv.read", reader, 204},
		{"permission, not granted", "cv.write", reader, 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			if tt.as != nil {
				req = req.WithContext(auth.NewContext(req.Context(), auth.AuthState{LoggedIn: true, Identity: tt.as}))
			}
			rec := httptest.NewRecorder()
			Guard(tt.requirement)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})).ServeHTTP(rec, req)
			if rec.Code != tt.status {
				t.Errorf("got %d", rec.Code)
			}
		})
	}
}

func TestKnown(t *testing.T) {
	for requirement, want := range map[string]bool{Public: true, SignedIn: true, "": false, "cv.read": false, "Public": false} {
		if Known(requirement) != want {
			t.Errorf("Known(%q) != %v", requirement, want)
		}
	}
}

func TestTheOwnerMayReadTheAuditLog(t *testing.T) {
	Register()
	if !(&auth.TokenIdentity{Roles: []string{RoleOwner}}).HasPermission(auth.PermAuditView) {
		t.Error("the owner role should hold audit.view")
	}
}
