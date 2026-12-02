package config

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
)

const configDir = "../../../config"

func TestLoadEachEnvironment(t *testing.T) {
	tests := []struct {
		env          string
		localOwner   bool
		loginEnabled bool
		dbHost       string
		aiProvider   string
		origin       string
	}{
		{"local", true, false, "postgres", AIProviderAuto, "http://localhost:8480"},
		{"Local", true, false, "postgres", AIProviderAuto, "http://localhost:8480"},
		{"test", false, false, "localhost", AIProviderFake, "http://localhost:8480"},
		{"prod", false, true, "postgres", AIProviderAuto, "https://cvenhanced.example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			t.Setenv("SERVICE_ENV", tt.env)
			cfg, err := Load(configDir)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Env != strings.ToLower(tt.env) || cfg.Identity.LocalOwner != tt.localOwner ||
				cfg.Login.Enabled != tt.loginEnabled || cfg.Database.Host != tt.dbHost {
				t.Errorf("got %+v", cfg)
			}
			if cfg.HTTP.Port != 8080 || cfg.Database.Name != "cvenhanced" || cfg.Database.User != "cvenhanced" ||
				len(cfg.Identity.AllowedOrigins) != 1 || cfg.Identity.AllowedOrigins[0] != tt.origin {
				t.Errorf("defaults from config.yml: %+v", cfg)
			}
			if tt.loginEnabled {
				if cfg.Login.IssuerURL != "https://idp.example.com/realms/cvenhanced" ||
					cfg.Login.ClientID != "cvenhanced-prod" ||
					cfg.Login.RedirectURL != "https://cvenhanced.example.com/api/auth/callback" ||
					cfg.Login.PostLogoutRedirectURL != "https://cvenhanced.example.com/" ||
					cfg.Login.RequiredGroup != "cvenhanced-member" ||
					len(cfg.Login.RoleMappings) != 1 || cfg.Login.RoleMappings[0].Group != "cvenhanced-member" {
					t.Errorf("prod login defaults: %+v", cfg.Login)
				}
			}
			ai := cfg.AI
			if ai.Provider != tt.aiProvider || ai.Timeout != 180*time.Second || ai.MaxRetries != 2 || ai.MaxOutputTokens != 16384 ||
				ai.MaxInputChars != 400000 || ai.FixturesDir != "" ||
				ai.Models != (AIProviders{OpenAI: "gpt-6.2-sol", Anthropic: "claude-sonnet-5-5", Gemini: "gemini-4-hydrogen"}) ||
				ai.BaseURLs != (AIProviders{OpenAI: "https://api.openai.com", Anthropic: "https://api.anthropic.com", Gemini: "https://generativelanguage.googleapis.com"}) {
				t.Errorf("AI defaults from config.yml: %+v", ai)
			}
			if cfg.Render != (Render{GotenbergURL: "http://gotenberg:3000", Timeout: 45 * time.Second}) || cfg.Storage.Path != ".data/blobs" {
				t.Errorf("render and storage defaults from config.yml: %+v %+v", cfg.Render, cfg.Storage)
			}
			if cfg.Shutdown.Timeout != 120*time.Second {
				t.Errorf("shutdown.timeout default from config.yml: %s", cfg.Shutdown.Timeout)
			}
			if cfg.Jobs.Reminders.Interval != 5*time.Minute {
				t.Errorf("jobs.reminders.interval default from config.yml: %s", cfg.Jobs.Reminders.Interval)
			}
			if cfg.Base("postgres://x").Manifest.Storage.Path != ".data/blobs" {
				t.Error("the base's blob store does not get storage.path")
			}
			wantScheduler := tt.env != "test" && true
			if strings.EqualFold(tt.env, "test") {
				wantScheduler = false
			}
			if cfg.Listings.SchedulerEnabled != wantScheduler || cfg.Listings.RetentionDays <= 0 || cfg.Alerts.MessagesPerMinute <= 0 {
				t.Errorf("listings/alerts defaults: %+v %+v", cfg.Listings, cfg.Alerts)
			}
		})
	}
}

// Nested keys are overridden by SERVICE_<SECTION>_<KEY>; lists take comma-separated values.
func TestEnvironmentOverrides(t *testing.T) {
	t.Setenv("SERVICE_ENV", "test")
	t.Setenv("SERVICE_HTTP_PORT", "8481")
	t.Setenv("SERVICE_DATABASE_HOST", "db.internal")
	t.Setenv("SERVICE_IDENTITY_LOCALOWNER", "true")
	t.Setenv("SERVICE_IDENTITY_ALLOWEDORIGINS", "http://localhost:8481,HTTP://127.0.0.1:8481/")
	t.Setenv("SERVICE_AI_PROVIDER", "openai")
	t.Setenv("SERVICE_AI_TIMEOUT", "5s")
	t.Setenv("SERVICE_AI_MODELS_OPENAI", "another-model")
	t.Setenv("SERVICE_AI_BASEURLS_GEMINI", "http://127.0.0.1:9999")
	t.Setenv("SERVICE_AI_FIXTURESDIR", "/fixtures")
	t.Setenv("SERVICE_RENDER_GOTENBERGURL", "http://127.0.0.1:53000")
	t.Setenv("SERVICE_STORAGE_PATH", "/data/blobs")
	t.Setenv("SERVICE_SHUTDOWN_TIMEOUT", "45s")
	t.Setenv("SERVICE_JOBS_REMINDERS_INTERVAL", "2s")
	t.Setenv("SERVICE_BROWSERURL", "http://browser.internal:3000")
	t.Setenv("SERVICE_LISTINGS_SCHEDULERENABLED", "true")
	t.Setenv("SERVICE_LISTINGS_RETENTIONDAYS", "30")
	t.Setenv("SERVICE_ALERTS_MATCHINTERVALSECONDS", "7")
	cfg, err := Load(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BrowserURL != "http://browser.internal:3000" || !cfg.Listings.SchedulerEnabled ||
		cfg.Listings.RetentionDays != 30 || cfg.Alerts.MatchIntervalSeconds != 7 {
		t.Errorf("listings/alerts overrides: browser=%q listings=%+v alerts=%+v", cfg.BrowserURL, cfg.Listings, cfg.Alerts)
	}
	if cfg.Render.GotenbergURL != "http://127.0.0.1:53000" || cfg.Storage.Path != "/data/blobs" {
		t.Errorf("render and storage overrides: %+v %+v", cfg.Render, cfg.Storage)
	}
	if cfg.Shutdown.Timeout != 45*time.Second {
		t.Errorf("shutdown override: %s", cfg.Shutdown.Timeout)
	}
	if cfg.Jobs.Reminders.Interval != 2*time.Second {
		t.Errorf("reminder interval override: %s", cfg.Jobs.Reminders.Interval)
	}
	if cfg.HTTP.Port != 8481 || cfg.Database.Host != "db.internal" || !cfg.Identity.LocalOwner {
		t.Errorf("got %+v", cfg)
	}
	if got := strings.Join(cfg.Identity.AllowedOrigins, " "); got != "http://localhost:8481 http://127.0.0.1:8481" {
		t.Errorf("allowed origins %q", got)
	}
	if cfg.AI.Provider != "openai" || cfg.AI.Timeout != 5*time.Second || cfg.AI.Models.OpenAI != "another-model" ||
		cfg.AI.BaseURLs.Gemini != "http://127.0.0.1:9999" || cfg.AI.FixturesDir != "/fixtures" {
		t.Errorf("AI overrides: %+v", cfg.AI)
	}
}

func TestLoginEnvironmentOverrides(t *testing.T) {
	t.Setenv("SERVICE_ENV", "local")
	t.Setenv("SERVICE_IDENTITY_LOCALOWNER", "false")
	t.Setenv("SERVICE_LOGIN_ENABLED", "true")
	t.Setenv("SERVICE_LOGIN_ISSUERURL", "http://localhost:8487/idp")
	t.Setenv("SERVICE_LOGIN_BACKCHANNELURL", "http://idp:8081/idp")
	t.Setenv("SERVICE_LOGIN_CLIENTID", "cvenhanced")
	t.Setenv("SERVICE_LOGIN_REDIRECTURL", "http://localhost:8487/api/auth/callback")
	t.Setenv("SERVICE_LOGIN_POSTLOGOUTREDIRECTURL", "http://localhost:8487/")
	t.Setenv("SERVICE_LOGIN_REQUIREDGROUP", "cvenhanced-member")
	t.Setenv("SERVICE_LOGIN_GROUPSCLAIM", "roles")
	cfg, err := Load(configDir)
	if err != nil {
		t.Fatalf("Load with SERVICE_LOGIN_* env overrides: %v", err)
	}
	if !cfg.Login.Enabled || cfg.Login.IssuerURL != "http://localhost:8487/idp" ||
		cfg.Login.BackchannelURL != "http://idp:8081/idp" ||
		cfg.Login.ClientID != "cvenhanced" ||
		cfg.Login.RedirectURL != "http://localhost:8487/api/auth/callback" ||
		cfg.Login.PostLogoutRedirectURL != "http://localhost:8487/" ||
		cfg.Login.GroupsClaim != "roles" {
		t.Fatalf("unexpected login env overrides: %+v", cfg.Login)
	}
}

func TestLoadNeedsServiceEnv(t *testing.T) {
	t.Setenv("SERVICE_ENV", "")
	if _, err := Load(configDir); err == nil || !strings.Contains(err.Error(), "SERVICE_ENV") {
		t.Errorf("got %v", err)
	}
	t.Setenv("SERVICE_ENV", "nowhere")
	if _, err := Load(configDir); err == nil || !strings.Contains(err.Error(), "nowhere") {
		t.Errorf("a missing environment file: got %v", err)
	}
}

func TestValidate(t *testing.T) {
	valid := func() Config {
		return Config{
			HTTP:     HTTP{Port: 8080},
			Database: Database{Host: "h", Port: 5432, Name: "n", User: "u"},
			Identity: Identity{AllowedOrigins: []string{"http://localhost:8480"}},
			AI: AI{
				Models:          AIProviders{OpenAI: "o", Anthropic: "a", Gemini: "g"},
				BaseURLs:        AIProviders{OpenAI: "https://o.test", Anthropic: "https://a.test", Gemini: "http://127.0.0.1:9/prefix"},
				Timeout:         time.Second,
				MaxRetries:      2,
				MaxOutputTokens: 1024,
				MaxInputChars:   1000,
			},
			Render:   Render{GotenbergURL: "http://gotenberg:3000", Timeout: time.Second},
			Storage:  Storage{Path: "/data/blobs"},
			Shutdown: Shutdown{Timeout: MinShutdownTimeout},
			Jobs:     Jobs{Reminders: JobsReminders{Interval: MinReminderInterval}},
		}
	}
	tests := []struct {
		name   string
		change func(*Config)
		want   string
	}{
		{"valid", func(*Config) {}, ""},
		{"port", func(c *Config) { c.HTTP.Port = 0 }, "http.port"},
		{"database", func(c *Config) { c.Database.Host = "" }, "database.host"},
		{"database port", func(c *Config) { c.Database.Port = 70000 }, "database.port"},
		{"no origin", func(c *Config) { c.Identity.AllowedOrigins = nil }, "allowedOrigins"},
		{"origin with a path", func(c *Config) { c.Identity.AllowedOrigins = []string{"http://localhost:8480/app"} }, "not an origin"},
		{"origin without scheme", func(c *Config) { c.Identity.AllowedOrigins = []string{"localhost:8480"} }, "not an origin"},
		{"null origin", func(c *Config) { c.Identity.AllowedOrigins = []string{"null"} }, "not an origin"},
		{"each AI provider name", func(c *Config) { c.AI.Provider = AIProviderGemini }, ""},
		{"the fake AI provider", func(c *Config) { c.AI.Provider = AIProviderFake }, ""},
		{"unknown AI provider", func(c *Config) { c.AI.Provider = "OpenAI" }, "ai.provider"},
		{"AI model missing", func(c *Config) { c.AI.Models.Anthropic = " " }, "ai.models.anthropic"},
		{"AI base URL with a query", func(c *Config) { c.AI.BaseURLs.Gemini = "https://g.test/?key=x" }, "ai.baseUrls.gemini"},
		{"AI base URL with credentials", func(c *Config) { c.AI.BaseURLs.OpenAI = "https://user:pw@o.test" }, "ai.baseUrls.openai"},
		{"AI base URL not http", func(c *Config) { c.AI.BaseURLs.Anthropic = "ftp://a.test" }, "ai.baseUrls.anthropic"},
		{"AI timeout", func(c *Config) { c.AI.Timeout = 0 }, "ai.timeout"},
		{"AI retries", func(c *Config) { c.AI.MaxRetries = -1 }, "ai.maxRetries"},
		{"AI output tokens", func(c *Config) { c.AI.MaxOutputTokens = 0 }, "ai.maxOutputTokens"},
		{"AI input limit", func(c *Config) { c.AI.MaxInputChars = 0 }, "ai.maxInputChars"},
		{"renderer not a URL", func(c *Config) { c.Render.GotenbergURL = "gotenberg:3000" }, "render.gotenbergUrl"},
		{"renderer URL with a query", func(c *Config) { c.Render.GotenbergURL = "http://gotenberg:3000/?x=1" }, "render.gotenbergUrl"},
		{"render timeout", func(c *Config) { c.Render.Timeout = 0 }, "render.timeout"},
		{"no storage path", func(c *Config) { c.Storage.Path = " " }, "storage.path"},
		{"shutdown too short", func(c *Config) { c.Shutdown.Timeout = 5 * time.Second }, "shutdown.timeout"},
		{"no shutdown timeout", func(c *Config) { c.Shutdown.Timeout = 0 }, "shutdown.timeout"},
		{"reminder interval too short", func(c *Config) { c.Jobs.Reminders.Interval = 500 * time.Millisecond }, "jobs.reminders.interval"},
		{"browser url invalid", func(c *Config) { c.BrowserURL = "browser:3000" }, "browserUrl"},
		{"listings retention negative", func(c *Config) { c.Listings.RetentionDays = -1 }, "listings.retentionDays"},
		{"alerts interval negative", func(c *Config) { c.Alerts.MatchIntervalSeconds = -1 }, "alerts.matchIntervalSeconds"},
		{"alerts pace negative", func(c *Config) { c.Alerts.MessagesPerMinute = -1 }, "alerts.messagesPerMinute"},
		{"login valid", func(c *Config) {
			c.Jwt = Jwt{Issuer: "cvenhanced", Audience: "cvenhanced"}
			c.Login = Login{
				Enabled:               true,
				IssuerURL:             "https://idp.example/realms/cvenhanced",
				BackchannelURL:        "http://idp:8081/idp",
				ClientID:              "cvenhanced-prod",
				RedirectURL:           "https://cvenhanced.example/api/auth/callback",
				PostLogoutRedirectURL: "https://cvenhanced.example/",
				RequiredGroup:         "cvenhanced-member",
				RoleMappings:          []oidclogin.RoleMapping{{Group: "cvenhanced-member", Roles: []string{"owner"}}},
			}
		}, ""},
		{"login invalid backchannel", func(c *Config) {
			c.Jwt = Jwt{Issuer: "cvenhanced", Audience: "cvenhanced"}
			c.Login = Login{
				Enabled:        true,
				IssuerURL:      "http://localhost:8480/idp",
				BackchannelURL: "idp:8081/idp",
				ClientID:       "cvenhanced",
				RedirectURL:    "http://localhost:8480/api/auth/callback",
				RequiredGroup:  "cvenhanced-member",
			}
		}, "login.backchannelUrl"},
		{"login and localOwner mutually exclusive", func(c *Config) {
			c.Jwt = Jwt{Issuer: "cvenhanced", Audience: "cvenhanced"}
			c.Identity.LocalOwner = true
			c.Login = Login{
				Enabled:       true,
				IssuerURL:     "https://idp.example/realms/cvenhanced",
				ClientID:      "cvenhanced-prod",
				RedirectURL:   "https://cvenhanced.example/api/auth/callback",
				RequiredGroup: "cvenhanced-member",
			}
		}, "cannot both be true"},
		{"login missing issuer", func(c *Config) {
			c.Jwt = Jwt{Issuer: "cvenhanced", Audience: "cvenhanced"}
			c.Login = Login{Enabled: true, ClientID: "c", RedirectURL: "https://app.example/cb", RequiredGroup: "g"}
		}, "login.issuerUrl"},
		{"login missing required group", func(c *Config) {
			c.Jwt = Jwt{Issuer: "cvenhanced", Audience: "cvenhanced"}
			c.Login = Login{Enabled: true, IssuerURL: "https://idp.example", ClientID: "c", RedirectURL: "https://app.example/cb"}
		}, "login.requiredGroup"},
		{"login invalid role mapping", func(c *Config) {
			c.Jwt = Jwt{Issuer: "cvenhanced", Audience: "cvenhanced"}
			c.Login = Login{
				Enabled: true, IssuerURL: "https://idp.example", ClientID: "c", RedirectURL: "https://app.example/cb",
				RequiredGroup: "g", RoleMappings: []oidclogin.RoleMapping{{Group: "g"}},
			}
		}, "login.roleMappings"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := valid()
			tt.change(&c)
			err := c.Validate()
			if (tt.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

func TestOriginAllowed(t *testing.T) {
	i := Identity{AllowedOrigins: normaliseOrigins([]string{"http://localhost:8480/"})}
	for origin, want := range map[string]bool{
		"http://localhost:8480":       true,
		"HTTP://LOCALHOST:8480":       true,
		"http://localhost:8481":       false,
		"https://localhost:8480":      false,
		"null":                        false,
		"http://localhost:8480.evil":  false,
		"http://evil.test":            false,
		"chrome-extension://abcdefgh": false,
	} {
		if got := i.OriginAllowed(origin); got != want {
			t.Errorf("OriginAllowed(%q) = %v", origin, got)
		}
	}
}

func TestDatabaseURLEscapesThePassword(t *testing.T) {
	c := Config{Database: Database{Host: "postgres", Port: 5432, Name: "cvenhanced", User: "cvenhanced", SSLMode: "disable"},
		Secrets: Secrets{DBOwnerPassword: "p@ss/w:rd?"}}
	want := "postgres://cvenhanced:p%40ss%2Fw%3Ard%3F@postgres:5432/cvenhanced?sslmode=disable"
	if got := c.DatabaseURL(); got != want {
		t.Errorf("got %s", got)
	}
}

func TestLoadSecretsFromTheEnvProvider(t *testing.T) {
	env := map[string]string{"SECRETS_PROVIDER": "env", "DB_OWNER_PASSWORD": "throwaway"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	cfg := Config{Env: "test"}
	source, err := LoadSecrets(context.Background(), &cfg, lookup)
	if err != nil || source.Provider != "env" || cfg.Secrets.DBOwnerPassword != "throwaway" || cfg.Secrets.JwtPublicKey != "" {
		t.Fatalf("got %+v %v", source, err)
	}
	// The AI keys are optional: none of them stops startup.
	if cfg.Secrets.OpenAIAPIKey != "" || cfg.Secrets.AnthropicAPIKey != "" || cfg.Secrets.GeminiAPIKey != "" {
		t.Error("AI keys out of nowhere")
	}

	env["ANTHROPIC_API_KEY"] = " throwaway-anthropic \n"
	env["GEMINI_API_KEY"] = "throwaway-gemini"
	if _, err := LoadSecrets(context.Background(), &cfg, lookup); err != nil {
		t.Fatal(err)
	}
	if cfg.Secrets.AnthropicAPIKey != "throwaway-anthropic" || cfg.Secrets.GeminiAPIKey != "throwaway-gemini" || cfg.Secrets.OpenAIAPIKey != "" {
		t.Errorf("AI keys not loaded (or not trimmed)")
	}

	delete(env, "DB_OWNER_PASSWORD")
	_, err = LoadSecrets(context.Background(), &cfg, lookup)
	if err == nil || !strings.Contains(err.Error(), KeyDBOwnerPassword) {
		t.Errorf("a missing required secret names its key: %v", err)
	}
	if strings.Contains(err.Error(), "throwaway") || strings.Contains(err.Error(), "API_KEY") {
		t.Errorf("the error names only missing required keys, never values: %v", err)
	}
}

func TestSecretKeys(t *testing.T) {
	want := "DB_OWNER_PASSWORD JWT_PUBLIC_KEY OPENAI_API_KEY ANTHROPIC_API_KEY GEMINI_API_KEY"
	if got := strings.Join(SecretKeys(), " "); got != want {
		t.Errorf("got %s", got)
	}
	cfg := Config{Login: Login{Enabled: true}}
	wantLogin := want + " OIDC_CLIENT_SECRET SESSION_SIGNING_KEY"
	if got := strings.Join(cfg.SecretKeys(), " "); got != wantLogin {
		t.Errorf("with login enabled: got %s", got)
	}
}

func TestLoadSecretsWithLoginEnabled(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	}))
	env := map[string]string{
		"SECRETS_PROVIDER":    "env",
		"DB_OWNER_PASSWORD":   "throwaway",
		"OIDC_CLIENT_SECRET":  "client-secret-value",
		"SESSION_SIGNING_KEY": privPEM,
	}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	cfg := Config{Env: "prod", Login: Login{Enabled: true}}
	if _, err := LoadSecrets(context.Background(), &cfg, lookup); err != nil {
		t.Fatalf("LoadSecrets: %v", err)
	}
	if !strings.Contains(cfg.Secrets.JwtPublicKey, "BEGIN PUBLIC KEY") {
		t.Fatalf("expected derived public key PEM, got %q", cfg.Secrets.JwtPublicKey)
	}
	if cfg.Base("postgres://x").Manifest.Jwt.PublicKey != cfg.Secrets.JwtPublicKey {
		t.Error("Base() did not receive derived JwtPublicKey")
	}

	// Bad signing key fails naming SESSION_SIGNING_KEY, never the value.
	env["SESSION_SIGNING_KEY"] = "not-a-pem-secret"
	if _, err := LoadSecrets(context.Background(), &cfg, lookup); err == nil ||
		!strings.Contains(err.Error(), KeySessionSigningKey) || strings.Contains(err.Error(), "not-a-pem-secret") {
		t.Errorf("bad signing key: got %v", err)
	}

	// Missing OIDC secret fails naming its key.
	delete(env, "OIDC_CLIENT_SECRET")
	env["SESSION_SIGNING_KEY"] = privPEM
	if _, err := LoadSecrets(context.Background(), &cfg, lookup); err == nil || !strings.Contains(err.Error(), KeyOIDCClientSecret) {
		t.Errorf("missing client secret: got %v", err)
	}
}

func TestBaseConfig(t *testing.T) {
	c := Config{HTTP: HTTP{Port: 8081}, Jwt: Jwt{Issuer: "i", Audience: "a"}}
	base := c.Base("postgres://x")
	if base.Manifest.MetaData.Port != 8081 || base.Manifest.MetaData.Name != ServiceName ||
		base.Manifest.Data.ConnectionString != "postgres://x" || base.Manifest.Jwt.PublicKey != "" ||
		base.Manifest.Jwt.SessionCookie != SessionCookie || base.Manifest.Jwt.Issuer != "i" {
		t.Errorf("got %+v", base)
	}
}
