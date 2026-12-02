package middlewares

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBodyLimit(t *testing.T) {
	handler := NewBodyLimitMiddleware([]BodyLimit{{Prefix: "/api/upload", Bytes: 10}, {Prefix: "/api/upload/big", Bytes: 20}})(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := io.ReadAll(r.Body); err != nil {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))

	for _, tc := range []struct {
		name, path string
		size       int
		hideLength bool
		want       int
	}{
		{"small default", "/api/x", 100, false, http.StatusOK},
		{"over default", "/api/x", int(DefaultBodyLimit) + 1, false, http.StatusRequestEntityTooLarge},
		{"within prefix limit", "/api/upload", 10, false, http.StatusOK},
		{"over prefix limit", "/api/upload", 11, false, http.StatusRequestEntityTooLarge},
		{"longest prefix wins", "/api/upload/big", 15, false, http.StatusOK},
		{"no content length, read past limit", "/api/upload", 11, true, http.StatusRequestEntityTooLarge},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(strings.Repeat("x", tc.size)))
		if tc.hideLength {
			req.ContentLength = -1
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, rec.Code, tc.want)
		}
	}
}
