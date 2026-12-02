package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFromEnvAndFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, KeyDBOwnerPassword), []byte("db-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, KeyOIDCClientSecret), []byte("secret-val\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"SECRETS_PROVIDER":     "files",
		"SECRETS_DIR":          dir,
		"IDP_ISSUER_URL":       "https://cv.example.com/idp/",
		"IDP_REDIRECT_URIS":    "https://cv.example.com/api/auth/callback",
		"IDP_DATABASE_HOST":    "postgres",
		"IDP_PORT":             "8081",
		"IDP_SESSION_TTL":      "12h",
		"IDP_DEFAULT_GROUP":    "cvenhanced-member",
		"IDP_DEFAULT_ROLE":     "owner",
		"IDP_BASE_PATH":        "/idp/",
		"IDP_CLIENT_ID":        "cvenhanced",
		"IDP_DATABASE_NAME":    "cvenhanced",
		"IDP_DATABASE_USER":    "cvenhanced",
		"IDP_DATABASE_PORT":    "5432",
		"IDP_CODE_TTL":         "5m",
		"IDP_ACCESS_TTL":       "5m",
		"IDP_REFRESH_TTL":      "720h",
		"IDP_DATABASE_SSLMODE": "disable",
	}
	cfg, err := Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok }, os.ReadFile)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.IssuerURL != "https://cv.example.com/idp" || cfg.BasePath != "/idp" || !cfg.SecureCookies() {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.DatabasePassword != "db-pass" || cfg.ClientSecret != "secret-val" {
		t.Fatal("secrets not trimmed or loaded")
	}
}

func TestLoadMissingSecretNamesOnlyKey(t *testing.T) {
	env := map[string]string{"SECRETS_PROVIDER": "env", "DB_OWNER_PASSWORD": "db-secret-value"}
	_, err := Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok }, os.ReadFile)
	if err == nil || !strings.Contains(err.Error(), KeyOIDCClientSecret) || strings.Contains(err.Error(), "db-secret-value") {
		t.Fatalf("unexpected error: %v", err)
	}
}
