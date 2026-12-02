package ai

import (
	"fmt"
	"net/http"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Keys are the providers' API keys (the optional secrets OPENAI_API_KEY, ANTHROPIC_API_KEY,
// GEMINI_API_KEY); empty = absent.
type Keys struct {
	OpenAI    string
	Anthropic string
	Gemini    string
}

// KeysFrom takes the keys from the loaded secrets.
func KeysFrom(s config.Secrets) Keys {
	return Keys{OpenAI: s.OpenAIAPIKey, Anthropic: s.AnthropicAPIKey, Gemini: s.GeminiAPIKey}
}

func (k Keys) String() string { return "ai.Keys{redacted}" }

// GoString keeps %#v from printing the keys.
func (k Keys) GoString() string { return k.String() }

// MarshalJSON keeps JSON (and zap.Any's reflection) from printing the keys.
func (k Keys) MarshalJSON() ([]byte, error) { return []byte(`"redacted"`), nil }

// MarshalLogObject keeps zap from printing the keys.
func (k Keys) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("keys", "redacted")
	return nil
}

// Settings build the gateway.
type Settings struct {
	Config config.AI
	Keys   Keys
	Logger *zap.Logger
	Meter  metric.Meter
	Tracer trace.Tracer
	// HTTPClient is the providers' client; nil = NewHTTPClient(Tracer).
	HTTPClient *http.Client
}

// autoOrder is the order ai.provider "" tries the keys in.
var autoOrder = []string{config.AIProviderAnthropic, config.AIProviderOpenAI, config.AIProviderGemini}

var keyNames = map[string]string{
	config.AIProviderOpenAI:    config.KeyOpenAIAPIKey,
	config.AIProviderAnthropic: config.KeyAnthropicAPIKey,
	config.AIProviderGemini:    config.KeyGeminiAPIKey,
}

// Choose returns the provider ai.provider selects with the keys present: the explicit name when
// its key is present (or "fake"), for "" the first of anthropic, openai, gemini that has a key;
// "" when none is usable.
func Choose(provider string, keys Keys) string {
	if provider == config.AIProviderFake {
		return provider
	}
	if provider != config.AIProviderAuto {
		if keys.of(provider) != "" {
			return provider
		}
		return ""
	}
	for _, name := range autoOrder {
		if keys.of(name) != "" {
			return name
		}
	}
	return ""
}

func (k Keys) of(provider string) string {
	switch provider {
	case config.AIProviderOpenAI:
		return k.OpenAI
	case config.AIProviderAnthropic:
		return k.Anthropic
	case config.AIProviderGemini:
		return k.Gemini
	}
	return ""
}

// New builds the gateway from the configuration and the keys. A missing key never fails: the
// gateway is then not configured and every call answers AI_NOT_CONFIGURED.
func New(s Settings) (Client, error) {
	logger := s.Logger
	if logger == nil {
		logger = zap.NewNop()
	}
	opts := Options{
		MaxRetries:      s.Config.MaxRetries,
		Timeout:         s.Config.Timeout,
		MaxOutputTokens: s.Config.MaxOutputTokens,
		MaxInputChars:   s.Config.MaxInputChars,
		Logger:          logger,
		Meter:           s.Meter,
		Tracer:          s.Tracer,
	}
	client := s.HTTPClient
	if client == nil {
		client = NewHTTPClient(s.Tracer)
	}

	var p Provider
	switch name := Choose(s.Config.Provider, s.Keys); name {
	case "":
		if s.Config.Provider == config.AIProviderAuto {
			logger.Warn("AI is not configured: no key among " + config.KeyAnthropicAPIKey + ", " + config.KeyOpenAIAPIKey + ", " +
				config.KeyGeminiAPIKey + "; AI features answer AI_NOT_CONFIGURED")
		} else if keyName, known := keyNames[s.Config.Provider]; known {
			logger.Warn("AI is not configured: ai.provider is " + s.Config.Provider + " but " + keyName +
				" is missing; AI features answer AI_NOT_CONFIGURED")
		} else {
			return nil, fmt.Errorf("ai: unknown provider %q", s.Config.Provider)
		}
		return NotConfigured(opts), nil
	case config.AIProviderOpenAI:
		p = newOpenAI(s.Config.BaseURLs.OpenAI, s.Config.Models.OpenAI, s.Keys.OpenAI, client)
	case config.AIProviderAnthropic:
		p = newAnthropic(s.Config.BaseURLs.Anthropic, s.Config.Models.Anthropic, s.Keys.Anthropic, client)
	case config.AIProviderGemini:
		p = newGemini(s.Config.BaseURLs.Gemini, s.Config.Models.Gemini, s.Keys.Gemini, client)
	case config.AIProviderFake:
		logger.Warn("the fake AI provider answers every AI call from fixture files (tests and browser runs only)",
			zap.Bool("fixtures_dir_set", s.Config.FixturesDir != ""))
		p = newFixtures(s.Config.FixturesDir, logger)
	}
	logger.Info("AI gateway ready: CV and listing text of AI features is sent to this provider",
		zap.String("provider", p.Name()), zap.String("model", p.Model()))
	return NewGateway(p, opts), nil
}

// Module provides the Client to the app (internal/app), from config.Config and the telemetry.
var Module = fx.Module("ai", fx.Provide(newFromApp))

type fxParams struct {
	fx.In
	Config    config.Config
	Telemetry *telemetry.Telemetry
	Logger    *zap.Logger
}

func newFromApp(p fxParams) (Client, error) {
	return New(Settings{
		Config: p.Config.AI,
		Keys:   KeysFrom(p.Config.Secrets),
		Logger: p.Logger.Named("ai"),
		Meter:  p.Telemetry.Meter(InstrumentationName),
		Tracer: p.Telemetry.Tracer(InstrumentationName),
	})
}
