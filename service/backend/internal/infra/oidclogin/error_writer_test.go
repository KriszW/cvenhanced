package oidclogin_test

import (
	"context"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx/httpxtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"go.uber.org/zap"
)

// oidclogin's own error responses go through the service's registered writer.
func TestLoginErrorsUseTheRegisteredWriter(t *testing.T) {
	h := newHarness(t, nil)
	ew := &httpxtest.Writer{}
	h.handler = middlewares.NewErrorWriterMiddleware(ew, zap.NewNop())(h.handler)

	check := func(name, method, path string, status int, reason string) {
		t.Helper()
		resp := h.do(method, path)
		p, _ := ew.Last()
		if resp.StatusCode != status || p.Reason != reason {
			t.Errorf("%s: %d %q, want %d %q", name, resp.StatusCode, p.Reason, status, reason)
		}
	}
	check("refresh without cookie", "POST", "/api/auth/refresh", 401, httpx.ReasonLoginRequired)
	check("me without cookie", "GET", "/api/auth/me", 401, httpx.ReasonLoginRequired)

	h.signIn(alice)
	if err := h.store.RevokeSession(context.Background(), h.store.All()[0].ID, "admin", time.Now()); err != nil {
		t.Fatal(err)
	}
	check("refresh of a revoked session", "POST", "/api/auth/refresh", 401, httpx.ReasonSessionEnded)
}
