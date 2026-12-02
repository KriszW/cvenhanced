package system

import (
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
)

// GET /api/v1/info says whether, and to which provider, AI features send their text.
func TestInfoNamesTheAIProvider(t *testing.T) {
	tests := []struct {
		name       string
		info       Info
		configured bool
		provider   any
	}{
		{"not configured", Info{}, false, nil},
		{"anthropic", Info{AIConfigured: true, AIProvider: "anthropic"}, true, "anthropic"},
		{"the test fake", Info{AIConfigured: true, AIProvider: "fake"}, true, "fake"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := apptest.Handler(t, apptest.Options{Routes: []hosting.RouteRegistrar{Routes(tt.info)}})
			rec := apptest.Do(t, h, apptest.Request{Method: "GET", Path: "/api/v1/info"})
			if rec.Code != 200 {
				t.Fatalf("got %d %s", rec.Code, rec.Body.String())
			}
			var info map[string]any
			apptest.Decode(t, rec, &info)
			provider, present := info["ai_provider"]
			if info["ai_configured"] != tt.configured || !present || provider != tt.provider {
				t.Errorf("got %s", rec.Body.String())
			}
		})
	}
}
