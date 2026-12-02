package oidclogin

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/golang-jwt/jwt/v5"
)

// Default secret key names. The values come from the service's secret provider, never from YAML.
const (
	DefaultClientSecretKey = "OIDC_CLIENT_SECRET" //nolint:gosec // secret key name, not a credential value
	DefaultSigningKeyKey   = "SESSION_SIGNING_KEY"
)

// Config configures the login. Exported fields come from the service's config file; the two
// secrets are filled by LoadSecrets/SecretSpecs from the secret provider.
type Config struct {
	// IssuerURL is the provider's issuer, e.g. https://id.example.com/realms/example-app. Discovery
	// reads <IssuerURL>/.well-known/openid-configuration.
	IssuerURL string
	// BackchannelURL optionally overrides the server-to-server target for requests addressed to
	// IssuerURL (discovery, JWKS, token, userinfo, and revocation) while keeping IssuerURL as the
	// expected issuer claim and browser redirect target (e.g. http://idp:8081/idp when the
	// browser reaches http://localhost:8480/idp through the reverse proxy).
	BackchannelURL string
	ClientID       string
	// RedirectURL is the public callback URL registered at the provider, e.g.
	// https://app.example.com/api/auth/callback.
	RedirectURL string
	// PostLogoutRedirectURL is where the provider sends the browser after logout (registered at
	// the provider too). Empty: no provider logout URL is returned.
	PostLogoutRedirectURL string
	// Scopes requested besides "openid". Default: profile.
	Scopes []string

	// GroupsClaim names the ID token claim with the user's groups or roles. Default: groups.
	GroupsClaim string
	// UsernameClaim and DisplayNameClaim default to preferred_username and name.
	UsernameClaim    string
	DisplayNameClaim string
	// RequiredGroup must be among the user's groups to sign in; others are rejected and the
	// denial is audited. Required.
	RequiredGroup string
	// RoleMappings map provider groups to app roles; app roles map to permissions through
	// auth.Register. A list rather than a map, because config map keys lose their case.
	RoleMappings []RoleMapping

	// BasePath of the routes. Default: /api/auth.
	BasePath string
	// AfterLoginPath is the default landing page; ErrorPath gets ?login_error=<code>. Both default to /.
	AfterLoginPath string
	ErrorPath      string
	// RefreshCookie carries the opaque session handle (path BasePath). Default: session_refresh.
	// The access token cookie is configuration.JwtConfig.SessionCookie.
	RefreshCookie string

	// AccessTokenTTL is the lifetime of the access token; group changes at the provider apply
	// at the next refresh, so this bounds how long they take. Default 5m.
	AccessTokenTTL time.Duration
	// IdleTimeout ends a session not refreshed for that long (default 7 days); AbsoluteLifetime
	// ends every session (default 30 days).
	IdleTimeout      time.Duration
	AbsoluteLifetime time.Duration

	// ClientSecretKey and SigningKeyKey name the secrets (defaults DefaultClientSecretKey and
	// DefaultSigningKeyKey). The signing key is an RSA private key in PEM; its public half is
	// configuration.JwtConfig.PublicKey (see PublicKeyPEM).
	ClientSecretKey string
	SigningKeyKey   string

	// Filled from the secret provider.
	ClientSecret string `mapstructure:"-"`
	SigningKey   string `mapstructure:"-"`
}

// RoleMapping grants Roles to members of Group.
type RoleMapping struct {
	Group string
	Roles []string
}

// WithDefaults returns c with every empty optional field set.
func (c Config) WithDefaults() Config {
	if len(c.Scopes) == 0 {
		c.Scopes = []string{"profile"}
	}
	c.GroupsClaim = or(c.GroupsClaim, "groups")
	c.UsernameClaim = or(c.UsernameClaim, "preferred_username")
	c.DisplayNameClaim = or(c.DisplayNameClaim, "name")
	c.BasePath = strings.TrimSuffix(or(c.BasePath, "/api/auth"), "/")
	c.AfterLoginPath = or(c.AfterLoginPath, "/")
	c.ErrorPath = or(c.ErrorPath, "/")
	c.RefreshCookie = or(c.RefreshCookie, "session_refresh")
	c.AccessTokenTTL = orDuration(c.AccessTokenTTL, 5*time.Minute)
	c.IdleTimeout = orDuration(c.IdleTimeout, 7*24*time.Hour)
	c.AbsoluteLifetime = orDuration(c.AbsoluteLifetime, 30*24*time.Hour)
	c.ClientSecretKey = or(c.ClientSecretKey, DefaultClientSecretKey)
	c.SigningKeyKey = or(c.SigningKeyKey, DefaultSigningKeyKey)
	return c
}

// SecretKeys lists the secret names to load (for configuration.ResolveSecretSource).
func (c *Config) SecretKeys() []string {
	d := c.WithDefaults()
	return []string{d.ClientSecretKey, d.SigningKeyKey}
}

// SecretSpecs binds the two secrets to their fields, for configuration.LoadSecrets: a missing
// key fails startup naming the key.
func (c *Config) SecretSpecs() []configuration.SecretSpec {
	d := c.WithDefaults()
	return []configuration.SecretSpec{
		{Env: d.ClientSecretKey, Target: &c.ClientSecret, Required: true},
		{Env: d.SigningKeyKey, Target: &c.SigningKey, Required: true},
	}
}

// LoadSecrets fills the secrets from lookup (the resolved secret source).
func (c *Config) LoadSecrets(lookup configuration.LookupFunc) error {
	return configuration.LoadSecrets(c.SecretSpecs(), lookup)
}

// validate checks a config that already has its defaults. Errors name fields and keys, never values.
func (c Config) validate(jwtConfig *configuration.JwtConfig) (*rsa.PrivateKey, error) {
	var problems []string
	need := func(ok bool, problem string) {
		if !ok {
			problems = append(problems, problem)
		}
	}
	need(isAbsoluteURL(c.IssuerURL), "IssuerURL must be an absolute URL")
	need(c.BackchannelURL == "" || isAbsoluteURL(c.BackchannelURL), "BackchannelURL must be an absolute URL")
	need(c.ClientID != "", "ClientID is required")
	need(isAbsoluteURL(c.RedirectURL), "RedirectURL must be an absolute URL")
	need(c.PostLogoutRedirectURL == "" || isAbsoluteURL(c.PostLogoutRedirectURL), "PostLogoutRedirectURL must be an absolute URL")
	need(c.RequiredGroup != "", "RequiredGroup is required")
	need(strings.HasPrefix(c.BasePath, "/"), "BasePath must start with /")
	need(isLocalPath(c.AfterLoginPath) && isLocalPath(c.ErrorPath), "AfterLoginPath and ErrorPath must be local paths")
	need(c.ClientSecret != "", "missing required secret "+c.ClientSecretKey)
	need(c.SigningKey != "", "missing required secret "+c.SigningKeyKey)
	need(jwtConfig != nil && jwtConfig.SessionCookie != "", "configuration.JwtConfig.SessionCookie is required")
	need(jwtConfig != nil && jwtConfig.Issuer != "" && jwtConfig.Audience != "", "configuration.JwtConfig.Issuer and Audience are required")
	need(c.AccessTokenTTL < c.IdleTimeout && c.IdleTimeout <= c.AbsoluteLifetime, "need AccessTokenTTL < IdleTimeout <= AbsoluteLifetime")
	for _, m := range c.RoleMappings {
		need(m.Group != "" && len(m.Roles) > 0, "every RoleMapping needs a Group and Roles")
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("oidclogin config: %s", strings.Join(problems, "; "))
	}

	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(c.SigningKey))
	if err != nil {
		return nil, fmt.Errorf("oidclogin config: secret %s is not an RSA private key in PEM", c.SigningKeyKey)
	}
	public, err := jwt.ParseRSAPublicKeyFromPEM([]byte(jwtConfig.PublicKey))
	if err != nil || !public.Equal(&key.PublicKey) {
		return nil, fmt.Errorf("oidclogin config: configuration.JwtConfig.PublicKey is not the public half of secret %s (use oidclogin.PublicKeyPEM)", c.SigningKeyKey)
	}
	return key, nil
}

// PublicKeyPEM returns the public half of an RSA private key in PEM, for
// configuration.JwtConfig.PublicKey, so the service needs only the one secret.
func PublicKeyPEM(privateKeyPEM string) (string, error) {
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(privateKeyPEM))
	if err != nil {
		return "", errors.New("oidclogin: not an RSA private key in PEM")
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}

func isAbsoluteURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// isLocalPath accepts same-origin paths only ("/x", not "//host" or "/\host"), so return_to can't
// become an open redirect.
func isLocalPath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, `/\`) {
		return false
	}
	u, err := url.Parse(p)
	return err == nil && u.Scheme == "" && u.Host == "" && !strings.ContainsAny(p, "\r\n")
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func orDuration(v, fallback time.Duration) time.Duration {
	if v <= 0 {
		return fallback
	}
	return v
}
