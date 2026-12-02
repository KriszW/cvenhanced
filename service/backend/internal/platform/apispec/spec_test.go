package apispec

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
)

// The embedded copy is the contract in service/api.
func TestEmbeddedSpecIsTheContract(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "api", "openapi.yaml")
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(Bytes(), want) {
		t.Fatalf("the embedded contract differs from %s: run `go generate ./...` in service/backend", path)
	}
}

// Every /api operation states its access (x-permission), and only allow-listed ones are public.
// The routes' guards are checked against it in internal/app (guard_test.go).
func TestEveryOperationStatesItsPermission(t *testing.T) {
	ops, err := Operations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) == 0 {
		t.Fatal("no operations")
	}
	doc, _ := Load()
	var tags []string
	for _, tag := range doc.Tags {
		tags = append(tags, tag.Name)
	}
	for _, op := range ops {
		name := op.Method + " " + op.Path
		if !strings.HasPrefix(op.Path, PathPrefix) {
			t.Errorf("%s: every operation lives under %s", name, PathPrefix)
		}
		if op.Permission == "" {
			t.Errorf("%s: no x-permission", name)
			continue
		}
		if !permissions.Known(op.Permission) {
			t.Errorf("%s: x-permission %q is not public, signed-in or a permission in permissions.All", name, op.Permission)
		}
		if (op.Permission == permissions.Public) != permissions.IsPublicOperation(op.ID) {
			t.Errorf("%s (%s): public operations and the allow-list permissions.PublicOperations must agree", name, op.ID)
		}
		if op.ID == "" || !slices.Contains(tags, op.Tag) {
			t.Errorf("%s: needs an operationId and one of the defined tags", name)
		}
	}
	for _, id := range permissions.PublicOperations {
		if !slices.ContainsFunc(ops, func(o Operation) bool { return o.ID == id }) {
			t.Errorf("allow-listed operation %s is not in the contract", id)
		}
	}
}

func TestFind(t *testing.T) {
	if op, ok := Find(http.MethodDelete, "/api/v1/tokens/{id}"); !ok || op.ID != "revokeToken" || op.Permission != permissions.SignedIn {
		t.Errorf("got %+v %v", op, ok)
	}
	if _, ok := Find(http.MethodPut, "/api/v1/tokens/{id}"); ok {
		t.Error("PUT is not an operation")
	}
}

func TestValidator(t *testing.T) {
	validator, err := NewValidator()
	if err != nil {
		t.Fatal(err)
	}
	reached := false
	handler := withWriter(validator(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusNoContent)
	})))
	const id = "0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41"
	tests := []struct {
		name        string
		method      string
		path        string
		contentType string
		body        string
		status      int
		location    string
		field       string
	}{
		{"valid body", "POST", "/api/v1/tokens", "application/json", `{"name":"laptop"}`, 204, "", ""},
		{"valid query", "GET", "/api/v1/tokens?limit=5", "", "", 204, "", ""},
		{"valid path id", "DELETE", "/api/v1/tokens/" + id, "", "", 204, "", ""},
		{"not under /api", "POST", "/healthz", "", "", 204, "", ""},
		{"unknown /api path goes on to the router", "GET", "/api/v1/nope", "", "", 204, "", ""},
		{"unknown method goes on to the router", "PUT", "/api/v1/tokens", "", "", 204, "", ""},
		{"missing body", "POST", "/api/v1/tokens", "application/json", "", 400, "body", ""},
		{"missing property", "POST", "/api/v1/tokens", "application/json", `{}`, 400, "body", "/"},
		{"empty name", "POST", "/api/v1/tokens", "application/json", `{"name":""}`, 400, "body", "/name"},
		{"unknown property", "POST", "/api/v1/tokens", "application/json", `{"name":"x","admin":true}`, 400, "body", "/"},
		{"not JSON", "POST", "/api/v1/tokens", "application/json", `{"name":`, 400, "body", ""},
		{"wrong content type", "POST", "/api/v1/tokens", "text/plain", `name=x`, 400, "body", ""},
		{"locale not offered", "PATCH", "/api/v1/me", "application/json", `{"locale":"fr"}`, 400, "body", "/locale"},
		{"empty patch", "PATCH", "/api/v1/me", "application/json", `{}`, 400, "body", "/"},
		{"limit over the maximum", "GET", "/api/v1/tokens?limit=1000", "", "", 400, "query", "limit"},
		{"limit not a number", "GET", "/api/v1/tokens?limit=abc", "", "", 400, "query", "limit"},
		{"id not a UUID", "DELETE", "/api/v1/tokens/42", "", "", 400, "path", "id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reached = false
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.status {
				t.Fatalf("got %d %s", rec.Code, rec.Body.String())
			}
			if tt.status == 204 {
				if !reached {
					t.Error("the request did not reach the handler")
				}
				return
			}
			var body apierrors.Body
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if reached || body.StatusName != apierrors.ValidationFailed.Name {
				t.Fatalf("got %s", rec.Body.String())
			}
			raw, _ := json.Marshal(body.Details["errors"])
			var errs []apierrors.FieldError
			_ = json.Unmarshal(raw, &errs)
			if len(errs) == 0 || errs[0].Location != tt.location || (tt.field != "" && !strings.HasPrefix(errs[0].Field, tt.field)) {
				t.Errorf("field errors %s, want %s %s", raw, tt.location, tt.field)
			}
		})
	}
}

// A value that was sent never comes back in the validation answer (it may be personal data).
func TestValidationNeverEchoesValues(t *testing.T) {
	validator, err := NewValidator()
	if err != nil {
		t.Fatal(err)
	}
	handler := withWriter(validator(http.NotFoundHandler()))
	for _, req := range []*http.Request{
		httptest.NewRequest("GET", "/api/v1/tokens?limit=secret-value-123", nil),
		httptest.NewRequest("DELETE", "/api/v1/tokens/secret-value-123", nil),
		jsonRequest("PATCH", "/api/v1/me", `{"locale":"secret-value-123"}`),
		jsonRequest("POST", "/api/v1/tokens", `{"name":"secret-value-123","x":"secret-value-123"}`),
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != 400 || strings.Contains(rec.Body.String(), "secret-value-123") {
			t.Errorf("%s %s: %d %s", req.Method, req.URL, rec.Code, rec.Body.String())
		}
	}
}

func TestBodyOverTheLimitIsPayloadTooLarge(t *testing.T) {
	validator, err := NewValidator()
	if err != nil {
		t.Fatal(err)
	}
	handler := withWriter(validator(http.NotFoundHandler()))
	req := jsonRequest("POST", "/api/v1/tokens", `{"name":"`+strings.Repeat("x", 100)+`"}`)
	rec := httptest.NewRecorder()
	req.Body = http.MaxBytesReader(rec, req.Body, 16)
	handler.ServeHTTP(rec, req)
	if rec.Code != 413 || !strings.Contains(rec.Body.String(), apierrors.PayloadTooLarge.Name) {
		t.Errorf("got %d %s", rec.Code, rec.Body.String())
	}
}

func jsonRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func withWriter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(httpx.WithErrorWriter(r.Context(), apierrors.Writer)))
	})
}
