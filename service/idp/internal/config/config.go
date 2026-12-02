// Package config loads and validates runtime configuration and secrets for service/idp.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Default configuration constants and secret key names for the IdP service.
const (
	DefaultPort         = 8081
	DefaultBasePath     = "/idp"
	DefaultIssuerURL    = "http://localhost:8480/idp"
	DefaultClientID     = "cvenhanced"
	DefaultGroup        = "cvenhanced-member"
	DefaultRole         = "owner"
	DefaultSecretsDir   = "/run/secrets"
	DefaultSessionTTL   = 24 * time.Hour
	DefaultCodeTTL      = 5 * time.Minute
	DefaultAccessTTL    = 5 * time.Minute
	DefaultRefreshTTL   = 30 * 24 * time.Hour
	ProviderFiles       = "files"
	ProviderEnv         = "env"
	KeyDBOwnerPassword  = "DB_OWNER_PASSWORD"  //nolint:gosec // secret key name, not a value
	KeyOIDCClientSecret = "OIDC_CLIENT_SECRET" //nolint:gosec // secret key name, not a value
)

// Config holds the IdP's HTTP, OIDC client, database, and TTL configuration.
type Config struct {
	Port                   int
	BasePath               string
	IssuerURL              string
	ClientID               string
	ClientSecret           string
	RedirectURIs           []string
	PostLogoutRedirectURIs []string
	DefaultGroup           string
	DefaultRole            string
	DatabaseHost           string
	DatabasePort           int
	DatabaseName           string
	DatabaseUser           string
	DatabasePassword       string
	DatabaseSSLMode        string
	SessionTTL             time.Duration
	CodeTTL                time.Duration
	AccessTTL              time.Duration
	RefreshTTL             time.Duration
}

// Load reads configuration and secrets from lookup/readFile without touching os globally.
func Load(lookup func(string) (string, bool), readFile func(string) ([]byte, error)) (Config, error) {
	get := func(key, fallback string) string {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return fallback
	}
	port, err := parsePositiveInt(get("IDP_PORT", strconv.Itoa(DefaultPort)), "IDP_PORT", 65535)
	if err != nil {
		return Config{}, err
	}
	dbPort, err := parsePositiveInt(get("IDP_DATABASE_PORT", "5432"), "IDP_DATABASE_PORT", 65535)
	if err != nil {
		return Config{}, err
	}
	sessionTTL, err := parseDuration(get("IDP_SESSION_TTL", DefaultSessionTTL.String()), "IDP_SESSION_TTL")
	if err != nil {
		return Config{}, err
	}
	codeTTL, err := parseDuration(get("IDP_CODE_TTL", DefaultCodeTTL.String()), "IDP_CODE_TTL")
	if err != nil {
		return Config{}, err
	}
	accessTTL, err := parseDuration(get("IDP_ACCESS_TTL", DefaultAccessTTL.String()), "IDP_ACCESS_TTL")
	if err != nil {
		return Config{}, err
	}
	refreshTTL, err := parseDuration(get("IDP_REFRESH_TTL", DefaultRefreshTTL.String()), "IDP_REFRESH_TTL")
	if err != nil {
		return Config{}, err
	}

	dbPassword, err := readSecret(KeyDBOwnerPassword, lookup, readFile)
	if err != nil {
		return Config{}, err
	}
	clientSecret, err := readSecret(KeyOIDCClientSecret, lookup, readFile)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		Port:                   port,
		BasePath:               normalizeBasePath(get("IDP_BASE_PATH", DefaultBasePath)),
		IssuerURL:              strings.TrimSuffix(get("IDP_ISSUER_URL", DefaultIssuerURL), "/"),
		ClientID:               get("IDP_CLIENT_ID", DefaultClientID),
		ClientSecret:           clientSecret,
		RedirectURIs:           splitList(get("IDP_REDIRECT_URIS", "http://localhost:8480/api/auth/callback,http://127.0.0.1:8480/api/auth/callback")),
		PostLogoutRedirectURIs: splitList(get("IDP_POST_LOGOUT_REDIRECT_URIS", "http://localhost:8480/,http://127.0.0.1:8480/")),
		DefaultGroup:           get("IDP_DEFAULT_GROUP", DefaultGroup),
		DefaultRole:            get("IDP_DEFAULT_ROLE", DefaultRole),
		DatabaseHost:           get("IDP_DATABASE_HOST", "postgres"),
		DatabasePort:           dbPort,
		DatabaseName:           get("IDP_DATABASE_NAME", "cvenhanced"),
		DatabaseUser:           get("IDP_DATABASE_USER", "cvenhanced"),
		DatabasePassword:       dbPassword,
		DatabaseSSLMode:        get("IDP_DATABASE_SSLMODE", "disable"),
		SessionTTL:             sessionTTL,
		CodeTTL:                codeTTL,
		AccessTTL:              accessTTL,
		RefreshTTL:             refreshTTL,
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate verifies URLs, required identifiers, and secrets.
func (c Config) Validate() error {
	var problems []string
	if c.Port < 1 || c.Port > 65535 {
		problems = append(problems, "IDP_PORT must be 1-65535")
	}
	if !isHTTPURL(c.IssuerURL, false) {
		problems = append(problems, "IDP_ISSUER_URL must be an http(s) URL without query or fragment")
	}
	if c.BasePath != "" && (!strings.HasPrefix(c.BasePath, "/") || strings.ContainsAny(c.BasePath, "?# ")) {
		problems = append(problems, "IDP_BASE_PATH must start with /")
	}
	if c.ClientID == "" {
		problems = append(problems, "IDP_CLIENT_ID is required")
	}
	if c.ClientSecret == "" {
		problems = append(problems, "missing required secret "+KeyOIDCClientSecret)
	}
	if len(c.RedirectURIs) == 0 {
		problems = append(problems, "IDP_REDIRECT_URIS needs at least one redirect URI")
	}
	for _, u := range c.RedirectURIs {
		if !isHTTPURL(u, false) {
			problems = append(problems, fmt.Sprintf("invalid redirect URI %q", u))
		}
	}
	for _, u := range c.PostLogoutRedirectURIs {
		if !isHTTPURL(u, false) {
			problems = append(problems, fmt.Sprintf("invalid post-logout redirect URI %q", u))
		}
	}
	if c.DefaultGroup == "" || c.DefaultRole == "" {
		problems = append(problems, "IDP_DEFAULT_GROUP and IDP_DEFAULT_ROLE are required")
	}
	if c.DatabaseHost == "" || c.DatabaseName == "" || c.DatabaseUser == "" {
		problems = append(problems, "database host, name, and user are required")
	}
	if c.DatabasePassword == "" {
		problems = append(problems, "missing required secret "+KeyDBOwnerPassword)
	}
	if c.AccessTTL <= 0 || c.CodeTTL <= 0 || c.SessionTTL <= 0 || c.RefreshTTL <= 0 {
		problems = append(problems, "TTLs must be positive")
	}
	if len(problems) > 0 {
		return errors.New("idp config: " + strings.Join(problems, "; "))
	}
	return nil
}

// SecureCookies reports whether IssuerURL uses HTTPS so cookies work over local http://localhost too.
func (c Config) SecureCookies() bool {
	u, err := url.Parse(c.IssuerURL)
	return err == nil && strings.EqualFold(u.Scheme, "https")
}

// DatabaseURL formats the libpq/pgx connection string cleanly.
func (c Config) DatabaseURL() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.DatabaseUser, c.DatabasePassword),
		Host:   net.JoinHostPort(c.DatabaseHost, strconv.Itoa(c.DatabasePort)),
		Path:   "/" + c.DatabaseName,
	}
	if c.DatabaseSSLMode != "" {
		u.RawQuery = url.Values{"sslmode": {c.DatabaseSSLMode}}.Encode()
	}
	return u.String()
}

func readSecret(key string, lookup func(string) (string, bool), readFile func(string) ([]byte, error)) (string, error) {
	provider := ProviderFiles
	if p, ok := lookup("SECRETS_PROVIDER"); ok && strings.TrimSpace(p) != "" {
		provider = strings.ToLower(strings.TrimSpace(p))
	}
	switch provider {
	case ProviderEnv:
		v, ok := lookup(key)
		v = strings.TrimSpace(v)
		if !ok || v == "" {
			return "", fmt.Errorf("missing required secret %s", key)
		}
		return v, nil
	case ProviderFiles:
		dir := DefaultSecretsDir
		if d, ok := lookup("SECRETS_DIR"); ok && strings.TrimSpace(d) != "" {
			dir = strings.TrimSpace(d)
		}
		path := filepath.Join(dir, key)
		raw, err := readFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				return "", fmt.Errorf("missing required secret %s", key)
			}
			return "", fmt.Errorf("read secret %s: %w", key, err)
		}
		v := strings.TrimSpace(string(raw))
		if v == "" {
			return "", fmt.Errorf("empty required secret %s", key)
		}
		return v, nil
	default:
		return "", fmt.Errorf("unsupported SECRETS_PROVIDER %q", provider)
	}
}

func parsePositiveInt(raw, name string, maxVal int) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > maxVal {
		return 0, fmt.Errorf("%s must be 1-%d", name, maxVal)
	}
	return n, nil
}

func parseDuration(raw, name string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return d, nil
}

func normalizeBasePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "/" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	return strings.TrimRight(trimmed, "/")
}

func splitList(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func isHTTPURL(raw string, allowQuery bool) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	return allowQuery || u.RawQuery == ""
}
