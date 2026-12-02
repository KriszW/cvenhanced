package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestChooseTheProvider(t *testing.T) {
	all := Keys{OpenAI: "o", Anthropic: "a", Gemini: "g"}
	tests := []struct {
		provider string
		keys     Keys
		want     string
	}{
		{"", Keys{}, ""},
		{"", all, "anthropic"},
		{"", Keys{OpenAI: "o", Gemini: "g"}, "openai"},
		{"", Keys{Gemini: "g"}, "gemini"},
		{"openai", all, "openai"},
		{"gemini", Keys{Gemini: "g"}, "gemini"},
		{"openai", Keys{Anthropic: "a"}, ""},
		{"fake", Keys{}, "fake"},
		{"fake", all, "fake"},
	}
	for _, tt := range tests {
		if got := Choose(tt.provider, tt.keys); got != tt.want {
			t.Errorf("Choose(%q, %v) = %q, want %q", tt.provider, tt.keys.present(), got, tt.want)
		}
	}
}

func (k Keys) present() string {
	return fmt.Sprintf("openai:%v anthropic:%v gemini:%v", k.OpenAI != "", k.Anthropic != "", k.Gemini != "")
}

func aiConfig(base string) config.AI {
	return config.AI{
		Models:          config.AIProviders{OpenAI: "gpt-test", Anthropic: "claude-test", Gemini: "gemini-test"},
		BaseURLs:        config.AIProviders{OpenAI: base, Anthropic: base, Gemini: base},
		Timeout:         time.Second,
		MaxRetries:      0,
		MaxOutputTokens: 100,
		MaxInputChars:   1000,
	}
}

// Without a key the service starts, AI is not configured, and nothing is sent anywhere.
func TestNoKeyMeansNotConfigured(t *testing.T) {
	srv := newStub(t, reply{status: 200, body: openAIAnswer})
	for _, provider := range []string{"", "openai", "anthropic", "gemini"} {
		t.Run("provider "+provider, func(t *testing.T) {
			core, logs := observer.New(zap.DebugLevel)
			cfg := aiConfig(srv.URL)
			cfg.Provider = provider
			client, err := New(Settings{Config: cfg, Logger: zap.New(core)})
			if err != nil || client.Configured() || client.ProviderName() != "" {
				t.Fatalf("got %v, configured %v", err, client.Configured())
			}
			_, err = client.Generate(context.Background(), jobRequest())
			if code, _ := Code(err); code != apierrors.AINotConfigured {
				t.Errorf("got %v", err)
			}
			warnings := logs.FilterLevelExact(zap.WarnLevel).All()
			if len(warnings) != 1 || !strings.Contains(warnings[0].Message, "AI is not configured") || !strings.Contains(warnings[0].Message, "API_KEY") {
				t.Errorf("startup warning %v", warnings)
			}
		})
	}
	if n := len(srv.requests()); n != 0 {
		t.Errorf("%d requests sent without a configured provider", n)
	}
}

func TestEachProviderFromItsKey(t *testing.T) {
	srv := newStub(t, reply{status: 200, body: anthropicAnswer})
	tests := []struct {
		keys          Keys
		name, model   string
		authHeader    string
		authHeaderVal string
	}{
		{Keys{Anthropic: testKey, OpenAI: "other"}, "anthropic", "claude-test", "X-Api-Key", testKey},
		{Keys{OpenAI: testKey}, "openai", "gpt-test", "Authorization", "Bearer " + testKey},
		{Keys{Gemini: testKey}, "gemini", "gemini-test", "X-Goog-Api-Key", testKey},
	}
	for _, tt := range tests {
		core, logs := observer.New(zap.InfoLevel)
		client, err := New(Settings{Config: aiConfig(srv.URL), Keys: tt.keys, Logger: zap.New(core)})
		if err != nil || !client.Configured() || client.ProviderName() != tt.name {
			t.Fatalf("%s: got %v %v", tt.name, client.ProviderName(), err)
		}
		ready := logs.FilterMessageSnippet("AI gateway ready").All()
		if len(ready) != 1 || ready[0].ContextMap()["provider"] != tt.name || ready[0].ContextMap()["model"] != tt.model {
			t.Errorf("%s: startup log %v", tt.name, ready)
		}
		_, _ = client.Generate(context.Background(), jobRequest())
		requests := srv.requests()
		if got := requests[len(requests)-1].Header.Get(tt.authHeader); got != tt.authHeaderVal {
			t.Errorf("%s: %s %q", tt.name, tt.authHeader, got)
		}
	}
}

func TestUnknownProvider(t *testing.T) {
	cfg := aiConfig("http://127.0.0.1:9")
	cfg.Provider = "mystery"
	if _, err := New(Settings{Config: cfg}); err == nil {
		t.Error("an unknown provider is a configuration error")
	}
}

// The keys never print: not with fmt, not as JSON, not through zap.
func TestKeysNeverPrint(t *testing.T) {
	keys := Keys{OpenAI: testKey, Anthropic: testKey, Gemini: testKey}
	core, logs := observer.New(zap.DebugLevel)
	zap.New(core).Info("keys", zap.Any("keys", keys), zap.Object("object", keys), zap.Stringer("stringer", keys))
	data, _ := json.Marshal(map[string]any{"keys": keys})
	out := fmt.Sprintf("%v %+v %#v %s", keys, keys, keys, data)
	for _, e := range logs.All() {
		out += fmt.Sprint(e.ContextMap())
	}
	if strings.Contains(out, "THROWAWAY") {
		t.Errorf("a key printed: %s", out)
	}
}

// The fake provider of ai.provider "fake" answers from fixture files.
func TestTheFixtureProvider(t *testing.T) {
	cfg := aiConfig("http://127.0.0.1:9")
	cfg.Provider, cfg.FixturesDir, cfg.MaxRetries = "fake", "testdata/fixtures", 2
	core, logs := observer.New(zap.DebugLevel)
	client, err := New(Settings{Config: cfg, Logger: zap.New(core)})
	if err != nil || !client.Configured() || client.ProviderName() != "fake" {
		t.Fatalf("got %v", err)
	}

	req := jobRequest()
	req.Task = "example.extract"
	got, res, err := GenerateJSON[job](context.Background(), client, req)
	if err != nil || got.Title != "Backend developer" || res.Model != FakeModel || res.InputTokens == 0 {
		t.Fatalf("json fixture: %+v %+v %v", got, res, err)
	}
	text, err := client.Generate(context.Background(), Request{Task: "example.letter", Input: "Write it."})
	if err != nil || !strings.HasPrefix(text.Text, "Dear hiring team") {
		t.Fatalf("text fixture: %+v %v", text, err)
	}

	tests := map[string]apierrors.Entry{
		"example.invalid": apierrors.AIOutputInvalid,
		"example.limited": apierrors.AIRateLimited,
		"example.refused": apierrors.AIRefused,
		"example.typo":    apierrors.AIProviderFailed,
		"example.missing": apierrors.AIProviderFailed,
	}
	for task, want := range tests {
		req.Task = task
		start := time.Now()
		_, err := client.Generate(context.Background(), req)
		if code, _ := Code(err); code != want {
			t.Errorf("%s: got %v, want %s", task, err, want.Name)
		}
		if time.Since(start) > 500*time.Millisecond {
			t.Errorf("%s: a fixture failure is not retried with waits", task)
		}
	}
	missing := logs.FilterMessageSnippet("no answer for the task").All()
	if len(missing) != 1 || missing[0].ContextMap()["task"] != "example.missing" {
		t.Errorf("missing fixture warning %v", missing)
	}

	cfg.FixturesDir = ""
	client, _ = New(Settings{Config: cfg})
	req.Task = "example.extract"
	if _, err := client.Generate(context.Background(), req); err == nil {
		t.Error("a fake without a fixtures folder answers")
	}
}
