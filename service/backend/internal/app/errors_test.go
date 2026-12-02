package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/go-chi/chi/v5"
)

var traceID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Every error, whoever writes it (router, panic recovery, body limit, the base's authentication,
// the guards, the contract validator, the identity hooks, handlers), leaves in the agreed shape
// with a trace id, and with the catalogue's code and name.
func TestEveryErrorHasTheAgreedShape(t *testing.T) {
	panics := func(r chi.Router) {
		r.Get("/api/v1/test-panic", func(http.ResponseWriter, *http.Request) { panic("handler bug") })
	}
	h, _ := newHandler(t, false, nil, hosting.RouteRegistrar(panics))
	owner, _ := newHandler(t, true, nil)
	tests := []struct {
		name    string
		handler http.Handler
		req     apptest.Request
		length  int64
		want    apierrors.Entry
	}{
		{"unknown /api route", h, apptest.Request{Method: "GET", Path: "/api/v1/nope"}, 0, apierrors.NotFound},
		{"unknown route", h, apptest.Request{Method: "GET", Path: "/nope"}, 0, apierrors.NotFound},
		{"method not allowed", h, apptest.Request{Method: "POST", Path: "/api/v1/info"}, 0, apierrors.MethodNotAllowed},
		{"method not allowed outside /api", h, apptest.Request{Method: "POST", Path: "/healthz"}, 0, apierrors.MethodNotAllowed},
		{"panic", h, apptest.Request{Method: "GET", Path: "/api/v1/test-panic"}, 0, apierrors.Internal},
		{"body over the limit", owner, apptest.Request{Method: "POST", Path: "/api/v1/tokens", Body: `{"name":"x"}`}, middlewares.DefaultBodyLimit + 1, apierrors.PayloadTooLarge},
		{"not a bearer header", h, apptest.Request{Method: "GET", Path: "/api/v1/me", Headers: map[string]string{"Authorization": "Basic YTpi"}}, 0, apierrors.InvalidAuthorizationHeader},
		{"a session token while login is off", h, apptest.Request{Method: "GET", Path: "/api/v1/me", Headers: map[string]string{"Authorization": "Bearer eyJhbGciOiJSUzI1NiJ9.e30.c2ln"}}, 0, apierrors.InvalidToken},
		{"no identity", h, apptest.Request{Method: "GET", Path: "/api/v1/me"}, 0, apierrors.LoginRequired},
		{"contract mismatch", owner, apptest.Request{Method: "POST", Path: "/api/v1/tokens", Body: `{}`}, 0, apierrors.ValidationFailed},
		{"foreign origin", owner, apptest.Request{Method: "POST", Path: "/api/v1/tokens", Body: `{"name":"x"}`, Headers: map[string]string{"Origin": "http://evil.test"}}, 0, apierrors.OriginNotAllowed},
		{"refused access token", owner, apptest.Request{Method: "GET", Path: "/api/v1/me", Headers: map[string]string{"Authorization": "Bearer cve_" + strings.Repeat("A", 43)}}, 0, apierrors.AccessTokenInvalid},
		{"handler error", owner, apptest.Request{Method: "DELETE", Path: "/api/v1/tokens/0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41"}, 0, apierrors.TokenNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doWithLength(t, tt.handler, tt.req, tt.length)
			body := apptest.ExpectError(t, rec, tt.want)
			if !traceID.MatchString(body.TraceID) || body.Message != tt.want.Message {
				t.Errorf("trace id %q, message %q", body.TraceID, body.Message)
			}
			var raw map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &raw)
			for key := range raw {
				if !strings.Contains(" status_code status_name trace_id message details ", " "+key+" ") {
					t.Errorf("unexpected field %q in %s", key, rec.Body.String())
				}
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("content type %q", ct)
			}
		})
	}
}

func doWithLength(t *testing.T, h http.Handler, r apptest.Request, length int64) *httptest.ResponseRecorder {
	t.Helper()
	if length == 0 {
		return apptest.Do(t, h, r)
	}
	return apptest.DoWith(t, h, r, func(req *http.Request) { req.ContentLength = length })
}

func TestInfoIsPublic(t *testing.T) {
	for _, ownerMode := range []bool{false, true} {
		h, _ := newHandler(t, ownerMode, nil)
		rec := apptest.Do(t, h, apptest.Request{Method: "GET", Path: "/api/v1/info", Headers: map[string]string{"Origin": "http://evil.test"}})
		if rec.Code != 200 {
			t.Fatalf("got %d %s", rec.Code, rec.Body.String())
		}
		var info map[string]any
		apptest.Decode(t, rec, &info)
		if info["name"] != "cvenhanced" || info["version"] != "1.2.3" || info["commit"] != "abc1234" || info["env"] != "test" ||
			info["login_enabled"] != false || info["owner_mode"] != ownerMode {
			t.Errorf("got %v", info)
		}
	}
}
