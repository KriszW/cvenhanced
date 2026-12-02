package oidclogin

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"golang.org/x/oauth2"
)

func privatePEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

func validConfig(t *testing.T) (Config, *configuration.JwtConfig) {
	t.Helper()
	signing := privatePEM(t)
	public, err := PublicKeyPEM(signing)
	if err != nil {
		t.Fatal(err)
	}
	return Config{
			IssuerURL: "https://id.example.com/realms/r", ClientID: "app", RedirectURL: "https://app.example.com/api/auth/callback",
			RequiredGroup: "users", ClientSecret: "s", SigningKey: signing,
		}.WithDefaults(),
		&configuration.JwtConfig{PublicKey: public, Issuer: "app", Audience: "app", SessionCookie: "session"}
}

func TestValidate(t *testing.T) {
	otherPublic, _ := PublicKeyPEM(privatePEM(t))
	tests := []struct {
		name   string
		change func(*Config, *configuration.JwtConfig)
		want   string
	}{
		{"valid", func(*Config, *configuration.JwtConfig) {}, ""},
		{"missing client secret names the key", func(c *Config, _ *configuration.JwtConfig) { c.ClientSecret = "" }, "missing required secret OIDC_CLIENT_SECRET"},
		{"missing signing key names the key", func(c *Config, _ *configuration.JwtConfig) { c.SigningKey = "" }, "missing required secret SESSION_SIGNING_KEY"},
		{"custom key name", func(c *Config, _ *configuration.JwtConfig) { c.ClientSecret, c.ClientSecretKey = "", "KC_SECRET" }, "missing required secret KC_SECRET"},
		{"no required group", func(c *Config, _ *configuration.JwtConfig) { c.RequiredGroup = "" }, "RequiredGroup is required"},
		{"relative issuer", func(c *Config, _ *configuration.JwtConfig) { c.IssuerURL = "/realms/r" }, "IssuerURL"},
		{"relative backchannel", func(c *Config, _ *configuration.JwtConfig) { c.BackchannelURL = "/idp" }, "BackchannelURL"},
		{"valid backchannel", func(c *Config, _ *configuration.JwtConfig) { c.BackchannelURL = "http://idp:8081/idp" }, ""},
		{"open redirect after login", func(c *Config, _ *configuration.JwtConfig) { c.AfterLoginPath = "//evil.example" }, "local paths"},
		{"empty role mapping", func(c *Config, _ *configuration.JwtConfig) { c.RoleMappings = []RoleMapping{{Group: "x"}} }, "RoleMapping"},
		{"no session cookie", func(_ *Config, j *configuration.JwtConfig) { j.SessionCookie = "" }, "SessionCookie"},
		{"signing key not PEM", func(c *Config, _ *configuration.JwtConfig) { c.SigningKey = "nope" }, "SESSION_SIGNING_KEY is not an RSA private key"},
		{"public key of another key", func(_ *Config, j *configuration.JwtConfig) { j.PublicKey = otherPublic }, "not the public half"},
		{"lifetimes out of order", func(c *Config, _ *configuration.JwtConfig) { c.IdleTimeout = c.AbsoluteLifetime * 2 }, "AccessTokenTTL < IdleTimeout <= AbsoluteLifetime"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, jwtConfig := validConfig(t)
			tt.change(&cfg, jwtConfig)
			_, err := cfg.validate(jwtConfig)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			if err != nil && strings.Contains(err.Error(), "BEGIN") {
				t.Error("error contains key material")
			}
		})
	}
}

func TestLoadSecretsNamesTheMissingKey(t *testing.T) {
	cfg := Config{ClientSecretKey: "KC_CLIENT_SECRET"}
	values := map[string]string{"SESSION_SIGNING_KEY": "pem"}
	err := cfg.LoadSecrets(func(k string) (string, bool) { v, ok := values[k]; return v, ok })
	if err == nil || !strings.Contains(err.Error(), "KC_CLIENT_SECRET") || strings.Contains(err.Error(), "pem") {
		t.Errorf("err = %v", err)
	}
	if got := cfg.SecretKeys(); !slices.Equal(got, []string{"KC_CLIENT_SECRET", "SESSION_SIGNING_KEY"}) {
		t.Errorf("SecretKeys = %v", got)
	}
	values["KC_CLIENT_SECRET"] = "secret"
	if err := cfg.LoadSecrets(func(k string) (string, bool) { v, ok := values[k]; return v, ok }); err != nil || cfg.ClientSecret != "secret" || cfg.SigningKey != "pem" {
		t.Errorf("err = %v", err)
	}
}

func TestIsLocalPath(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"/", true},
		{"/dispensers/3?tab=bays", true},
		{"", false},
		{"dispensers", false},
		{"//evil.example/x", false},
		{`/\evil.example`, false},
		{"https://evil.example", false},
		{"/x\r\nSet-Cookie: a=b", false},
	}
	for _, tt := range tests {
		if got := isLocalPath(tt.path); got != tt.want {
			t.Errorf("isLocalPath(%q) = %v", tt.path, got)
		}
	}
}

func TestRolesFor(t *testing.T) {
	mappings := []RoleMapping{
		{Group: "example-app-admins", Roles: []string{"admin", "member"}},
		{Group: "/example-app-users", Roles: []string{"member"}},
		{Group: "Refillers", Roles: []string{"refiller"}},
	}
	tests := []struct {
		name   string
		groups []string
		want   []string
	}{
		{"none", nil, []string{}},
		{"plain name", []string{"example-app-users"}, []string{"member"}},
		{"keycloak full path", []string{"/example-app-admins"}, []string{"admin", "member"}},
		{"several, deduplicated and sorted", []string{"/example-app-users", "example-app-admins", "Refillers"}, []string{"admin", "member", "refiller"}},
		{"group names are case-sensitive", []string{"refillers"}, []string{}},
		{"unmapped group", []string{"other"}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rolesFor(tt.groups, mappings); !slices.Equal(got, tt.want) {
				t.Errorf("rolesFor(%v) = %v, want %v", tt.groups, got, tt.want)
			}
		})
	}
}

func TestClaimsFrom(t *testing.T) {
	p := &provider{cfg: Config{GroupsClaim: "roles"}.WithDefaults()}
	tests := []struct {
		name    string
		json    string
		groups  []string
		wantErr bool
	}{
		{"list", `{"sub":"u1","roles":["a","b"]}`, []string{"a", "b"}, false},
		{"single string", `{"sub":"u1","roles":"a"}`, []string{"a"}, false},
		{"missing claim", `{"sub":"u1"}`, nil, false},
		{"wrong type", `{"sub":"u1","roles":{"a":1}}`, nil, true},
		{"no subject", `{"roles":["a"]}`, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var raw map[string]json.RawMessage
			if err := json.Unmarshal([]byte(tt.json), &raw); err != nil {
				t.Fatal(err)
			}
			c, err := p.claimsFrom(raw)
			if (err != nil) != tt.wantErr || !slices.Equal(c.Groups, tt.groups) {
				t.Errorf("claims = %+v, %v", c, err)
			}
		})
	}
}

func TestSanitizeDropsTheProviderBody(t *testing.T) {
	err := sanitize(&oauth2.RetrieveError{ErrorCode: "invalid_grant", Body: []byte(`{"error":"invalid_grant","secret":"x"}`)})
	if strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "invalid_grant") {
		t.Errorf("sanitize = %v", err)
	}
	plain := errors.New("dial tcp: refused")
	if !errors.Is(sanitize(plain), plain) {
		t.Error("other errors are kept")
	}
	if got := safeCode("<script>"); got != "unrecognised_error" {
		t.Errorf("safeCode = %q", got)
	}
}
