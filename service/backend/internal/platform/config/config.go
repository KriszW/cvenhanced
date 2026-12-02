// Package config is the service's configuration: the committed, secret-free config/config.yml
// merged with config/config.<SERVICE_ENV>.yml, SERVICE_<KEY> environment overrides (nested keys
// joined by "_", e.g. SERVICE_IDENTITY_LOCALOWNER), and the secrets loaded from the provider chosen
// by SECRETS_PROVIDER (files in SECRETS_DIR by default, env for tests).
package config

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
	"github.com/spf13/viper"
)

// ServiceName names the service in logs, metrics and the secrets folder (~/.cvenhanced-secrets).
const ServiceName = "cvenhanced"

// SessionCookie is the cookie that will carry the session once sign-in exists (login on).
const SessionCookie = "cvenhanced_session"

// Config is everything the service reads at startup.
type Config struct {
	HTTP           HTTP
	Database       Database
	Jwt            Jwt
	Identity       Identity
	Login          Login
	AI             AI
	Render         Render
	Storage        Storage
	Shutdown       Shutdown
	Jobs           Jobs
	UserSecretsDir string
	BrowserURL     string
	Listings       Listings
	Alerts         Alerts

	// Env is SERVICE_ENV in lower case (local, test, …); set by Load.
	Env string `mapstructure:"-"`
	// Secrets are filled by LoadSecrets, never from YAML.
	Secrets Secrets `mapstructure:"-"`
}

// HTTP is the listener.
type HTTP struct {
	// Port the server listens on (all interfaces).
	Port int
}

// Database locates the PostgreSQL database. The password is the secret DB_OWNER_PASSWORD.
type Database struct {
	Host    string
	Port    int
	Name    string
	User    string
	SSLMode string
}

// Jwt configures sign-in tokens. The public key is the secret JWT_PUBLIC_KEY; without it login is
// off (v1).
type Jwt struct {
	Issuer   string
	Audience string
}

// Identity configures how requests are identified (D-19).
type Identity struct {
	// LocalOwner switches local-owner mode on: requests from AllowedOrigins, or without an Origin
	// header, act as the owner. Only for a stack bound to localhost; mutually exclusive with Login.
	LocalOwner bool
	// AllowedOrigins are the web app's own origins (scheme://host[:port]). A state-changing request
	// without a valid token whose Origin is not one of them is refused.
	AllowedOrigins []string
}

// Login configures OpenID Connect sign-in (internal/infra/oidclogin). When Enabled is false
// (local and test stacks), the OIDC secrets are not loaded and /api/auth/* is not mounted.
type Login struct {
	Enabled               bool
	IssuerURL             string
	BackchannelURL        string
	ClientID              string
	RedirectURL           string
	PostLogoutRedirectURL string
	Scopes                []string
	GroupsClaim           string
	UsernameClaim         string
	DisplayNameClaim      string
	RequiredGroup         string
	RoleMappings          []oidclogin.RoleMapping
	BasePath              string
	AfterLoginPath        string
	ErrorPath             string
	RefreshCookie         string
	AccessTokenTTL        time.Duration
	IdleTimeout           time.Duration
	AbsoluteLifetime      time.Duration
}

// OIDC returns the shared base's oidclogin.Config with the loaded secrets.
func (l Login) OIDC(clientSecret, signingKey string) oidclogin.Config {
	return oidclogin.Config{
		IssuerURL:             l.IssuerURL,
		BackchannelURL:        l.BackchannelURL,
		ClientID:              l.ClientID,
		RedirectURL:           l.RedirectURL,
		PostLogoutRedirectURL: l.PostLogoutRedirectURL,
		Scopes:                l.Scopes,
		GroupsClaim:           l.GroupsClaim,
		UsernameClaim:         l.UsernameClaim,
		DisplayNameClaim:      l.DisplayNameClaim,
		RequiredGroup:         l.RequiredGroup,
		RoleMappings:          l.RoleMappings,
		BasePath:              l.BasePath,
		AfterLoginPath:        l.AfterLoginPath,
		ErrorPath:             l.ErrorPath,
		RefreshCookie:         l.RefreshCookie,
		AccessTokenTTL:        l.AccessTokenTTL,
		IdleTimeout:           l.IdleTimeout,
		AbsoluteLifetime:      l.AbsoluteLifetime,
		ClientSecret:          clientSecret,
		SigningKey:            signingKey,
	}
}

// AI configures the AI gateway (internal/platform/ai, D-02). The API keys are the optional secrets
// OPENAI_API_KEY, ANTHROPIC_API_KEY and GEMINI_API_KEY; a missing key never stops startup.
type AI struct {
	// Provider is "" (auto: the first of anthropic, openai, gemini whose key is present), one of
	// those names, or "fake" (canned answers from FixturesDir, for tests and browser runs).
	Provider string
	// Models are the model ids per provider.
	Models AIProviders
	// BaseURLs are the providers' API roots (http(s), optional path prefix, no version path: the
	// provider adds /v1/responses, /v1/messages or /v1beta/models/…).
	BaseURLs AIProviders
	// Timeout bounds one attempt (one HTTP call to the provider).
	Timeout time.Duration
	// MaxRetries is how often a call is repeated after a rate limit, a server error, a lost
	// connection or a timeout (with jittered backoff that honours Retry-After).
	MaxRetries int
	// MaxOutputTokens is the output limit of a request that sets none (thinking tokens included).
	MaxOutputTokens int
	// MaxInputChars refuses larger inputs (system text and messages together) before they are
	// sent, with AI_INPUT_TOO_LARGE.
	MaxInputChars int
	// FixturesDir holds the fake provider's answers: <task>.json or <task>.txt.
	FixturesDir string
}

// AIProviders holds one value per real provider.
type AIProviders struct {
	OpenAI    string
	Anthropic string
	Gemini    string
}

// Render configures CV rendering (internal/platform/cvdoc, D-22).
type Render struct {
	// GotenbergURL is the PDF renderer (Gotenberg's Chromium routes), never published; in the
	// local stack http://gotenberg:3000 on the internal render network.
	GotenbergURL string
	// Timeout bounds one PDF rendering.
	Timeout time.Duration
}

// Storage configures the blob store of uploaded files (the shared base's blobstore): CV photos.
type Storage struct {
	// Path is the folder; containers mount a volume there (/data/blobs in the image).
	Path string
}

// MinShutdownTimeout is the shortest shutdown.timeout: the HTTP server keeps a part of it for the
// background jobs and the database (internal/app).
const MinShutdownTimeout = 10 * time.Second

// Shutdown configures how the service stops.
type Shutdown struct {
	// Timeout bounds the whole stop after SIGTERM: the HTTP server lets the requests in flight
	// (an AI call can take minutes) finish, cancels what still runs shortly before the end, and
	// leaves the rest for the background jobs to give their claimed work back and for the
	// database to close. The container's stop grace period must be longer.
	Timeout time.Duration
}

// Jobs configures the jobs module (job listings and the application tracker).
type Jobs struct {
	Reminders JobsReminders
}

// MinReminderInterval is the shortest jobs.reminders.interval.
const MinReminderInterval = time.Second

// JobsReminders configures the reminder job (deadline and follow-up reminders in the inbox).
type JobsReminders struct {
	// Interval is how often the job looks for reminders that are due (it also runs at once when a
	// deadline, a status or the reminder settings change). Browser tests may shorten it.
	Interval time.Duration
}

// Listings configures discovered job board scraping, intake and retention.
type Listings struct {
	SchedulerEnabled  bool
	TickSeconds       int
	MaxConcurrentRuns int
	LeaseMinutes      int
	HomeCountry       string
	UserAgent         string
	Search            ListingsSearch
	Sources           ListingsSources
	RetentionDays     int
}

// ListingsSearch holds the initial search profile terms until saved by the owner.
type ListingsSearch struct {
	Terms []string
}

// ListingsSources configures individual source adapters.
type ListingsSources struct {
	LinkedIn ListingsLinkedIn
}

// ListingsLinkedIn configures LinkedIn fetching (`auto`, `http`, or `browser`).
type ListingsLinkedIn struct {
	Fetch string
}

// Alerts configures matched-listing alert evaluation and Discord delivery.
type Alerts struct {
	MatchIntervalSeconds int
	MessagesPerMinute    int
	Filter               AlertsFilter
}

// AlertsFilter holds the default alert filter stored at first boot.
type AlertsFilter struct {
	Skills           []string
	MinSkillOverlap  int
	Exclusions       []string
	AllowedLanguages []string
	Seniorities      []string
	WorkModes        []string
	Areas            []AlertsArea
	RemoteCountries  []string
}

// AlertsArea is a place where hybrid and onsite listings match within RadiusKm of City.
type AlertsArea struct {
	Label    string
	City     string
	Country  string
	RadiusKm int
}

// AI provider names (ai.provider).
const (
	AIProviderAuto      = ""
	AIProviderOpenAI    = "openai"
	AIProviderAnthropic = "anthropic"
	AIProviderGemini    = "gemini"
	AIProviderFake      = "fake"
)

// Secrets are the values the secret provider supplies.
type Secrets struct {
	DBOwnerPassword   string
	JwtPublicKey      string
	OIDCClientSecret  string
	SessionSigningKey string
	OpenAIAPIKey      string
	AnthropicAPIKey   string
	GeminiAPIKey      string
}

// Secret key names. The provider reads one file per key (files) or one variable per key (env).
const (
	// KeyDBOwnerPassword is the password of the database login role Database.User, which owns
	// the database and runs the migrations.
	KeyDBOwnerPassword = "DB_OWNER_PASSWORD" //nolint:gosec // the key's name, not its value
	// KeyJwtPublicKey is the PEM public key that signs session tokens. Optional: when Login.Enabled
	// is true it is derived from KeySessionSigningKey instead.
	KeyJwtPublicKey = "JWT_PUBLIC_KEY"
	// KeyOIDCClientSecret is the confidential client secret for the OIDC provider (required when
	// Login.Enabled is true).
	KeyOIDCClientSecret = oidclogin.DefaultClientSecretKey
	// KeySessionSigningKey is the RSA private key in PEM that signs session JWTs (required when
	// Login.Enabled is true).
	KeySessionSigningKey = oidclogin.DefaultSigningKeyKey
	// KeyOpenAIAPIKey, KeyAnthropicAPIKey and KeyGeminiAPIKey are the AI providers' API keys.
	// Optional: without any, AI features answer AI_NOT_CONFIGURED.
	KeyOpenAIAPIKey    = "OPENAI_API_KEY"    //nolint:gosec // the key's name, not its value
	KeyAnthropicAPIKey = "ANTHROPIC_API_KEY" //nolint:gosec // the key's name, not its value
	KeyGeminiAPIKey    = "GEMINI_API_KEY"    //nolint:gosec // the key's name, not its value
)

// secretSpecs binds each secret key to its field. Add new keys here (and to the README).
func (c *Config) secretSpecs() []configuration.SecretSpec {
	specs := []configuration.SecretSpec{
		{Env: KeyDBOwnerPassword, Target: &c.Secrets.DBOwnerPassword, Required: true},
		{Env: KeyJwtPublicKey, Target: &c.Secrets.JwtPublicKey},
		{Env: KeyOpenAIAPIKey, Target: &c.Secrets.OpenAIAPIKey},
		{Env: KeyAnthropicAPIKey, Target: &c.Secrets.AnthropicAPIKey},
		{Env: KeyGeminiAPIKey, Target: &c.Secrets.GeminiAPIKey},
	}
	if c.Login.Enabled {
		specs = append(specs,
			configuration.SecretSpec{Env: KeyOIDCClientSecret, Target: &c.Secrets.OIDCClientSecret, Required: true},
			configuration.SecretSpec{Env: KeySessionSigningKey, Target: &c.Secrets.SessionSigningKey, Required: true},
		)
	}
	return specs
}

// SecretKeys lists every secret key this configuration reads (base keys plus OIDC keys when
// Login.Enabled is true).
func (c Config) SecretKeys() []string {
	specs := c.secretSpecs()
	keys := make([]string, 0, len(specs))
	for _, s := range specs {
		keys = append(keys, s.Env)
	}
	return keys
}

// SecretKeys lists the base secret keys the service reads without OIDC login.
func SecretKeys() []string {
	var c Config
	return c.SecretKeys()
}

// Load reads the configuration files (searched in dirs first, then config/ and the base's own
// places such as /app/config) for SERVICE_ENV and applies SERVICE_ overrides. It does not read
// secrets.
func Load(dirs ...string) (cfg Config, err error) {
	env := strings.TrimSpace(os.Getenv("SERVICE_ENV"))
	if env == "" {
		return Config{}, errors.New("SERVICE_ENV is not set (local or test; it selects config/config.<SERVICE_ENV>.yml)")
	}
	viper.Reset()
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	for _, dir := range dirs {
		viper.AddConfigPath(dir)
	}
	viper.AddConfigPath("config")

	// The base reads the files with the global viper and panics on a missing or broken file.
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("configuration (SERVICE_ENV=%s): %v", env, p)
		}
	}()
	cfg = configuration.SetupConfig[Config]()
	cfg.Env = strings.ToLower(env)
	cfg.Identity.AllowedOrigins = normaliseOrigins(cfg.Identity.AllowedOrigins)
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// LoadSecrets fills cfg.Secrets from the provider SECRETS_PROVIDER selects (files by default,
// from SECRETS_DIR or ~/.cvenhanced-secrets/<env>). Errors name missing keys, never values.
func LoadSecrets(ctx context.Context, cfg *Config, lookupEnv configuration.LookupFunc) (configuration.Source, error) {
	lookup, source, err := configuration.ResolveSecretSource(ctx, cfg.SecretKeys(), configuration.SourceOptions{
		Env:        lookupEnv,
		ReadFile:   os.ReadFile,
		DefaultDir: configuration.DefaultSecretsDir(ServiceName, cfg.Env),
	})
	if err != nil {
		return source, err
	}
	if err := configuration.LoadSecrets(cfg.secretSpecs(), lookup); err != nil {
		return source, err
	}
	return source, ApplyLogin(cfg)
}

// ApplyLogin derives Secrets.JwtPublicKey from Secrets.SessionSigningKey when Login.Enabled is
// true. Without Login.Enabled it leaves Secrets untouched.
func ApplyLogin(cfg *Config) error {
	if !cfg.Login.Enabled {
		return nil
	}
	pub, err := oidclogin.PublicKeyPEM(cfg.Secrets.SessionSigningKey)
	if err != nil {
		return fmt.Errorf("secret %s: %w", KeySessionSigningKey, err)
	}
	cfg.Secrets.JwtPublicKey = pub
	return nil
}

// Validate checks the values that would otherwise fail later or silently.
func (c Config) Validate() error {
	var problems []string
	if c.HTTP.Port <= 0 || c.HTTP.Port > 65535 {
		problems = append(problems, "http.port must be 1-65535")
	}
	if c.Database.Host == "" || c.Database.Name == "" || c.Database.User == "" {
		problems = append(problems, "database.host, database.name and database.user are required")
	}
	if c.Database.Port <= 0 || c.Database.Port > 65535 {
		problems = append(problems, "database.port must be 1-65535")
	}
	if len(c.Identity.AllowedOrigins) == 0 {
		problems = append(problems, "identity.allowedOrigins needs at least the web app's origin")
	}
	for _, o := range c.Identity.AllowedOrigins {
		if !validOrigin(o) {
			problems = append(problems, fmt.Sprintf("identity.allowedOrigins: %q is not an origin (scheme://host[:port])", o))
		}
	}
	problems = append(problems, c.loginProblems()...)
	problems = append(problems, c.AI.problems()...)
	if !validBaseURL(c.Render.GotenbergURL) {
		problems = append(problems, fmt.Sprintf("render.gotenbergUrl: %q is not an http(s) URL without query", c.Render.GotenbergURL))
	}
	if c.Render.Timeout <= 0 {
		problems = append(problems, "render.timeout must be positive (e.g. 45s)")
	}
	if strings.TrimSpace(c.Storage.Path) == "" {
		problems = append(problems, "storage.path is required (the folder of uploaded files)")
	}
	if c.Shutdown.Timeout < MinShutdownTimeout {
		problems = append(problems, fmt.Sprintf("shutdown.timeout must be at least %s (e.g. 120s)", MinShutdownTimeout))
	}
	if c.Jobs.Reminders.Interval < MinReminderInterval {
		problems = append(problems, fmt.Sprintf("jobs.reminders.interval must be at least %s (e.g. 5m)", MinReminderInterval))
	}
	if c.BrowserURL != "" && !validBaseURL(c.BrowserURL) {
		problems = append(problems, fmt.Sprintf("browserUrl: %q is not an http(s) URL without query", c.BrowserURL))
	}
	if c.Listings.RetentionDays < 0 {
		problems = append(problems, "listings.retentionDays cannot be negative")
	}
	if c.Alerts.MatchIntervalSeconds < 0 {
		problems = append(problems, "alerts.matchIntervalSeconds cannot be negative")
	}
	if c.Alerts.MessagesPerMinute < 0 {
		problems = append(problems, "alerts.messagesPerMinute cannot be negative")
	}
	if len(problems) > 0 {
		return errors.New("invalid configuration: " + strings.Join(problems, "; "))
	}
	return nil
}

func (c Config) loginProblems() []string {
	if !c.Login.Enabled {
		return nil
	}
	var problems []string
	if c.Identity.LocalOwner {
		problems = append(problems, "login.enabled and identity.localOwner cannot both be true")
	}
	if !validBaseURL(c.Login.IssuerURL) {
		problems = append(problems, "login.issuerUrl must be an http(s) URL")
	}
	if c.Login.BackchannelURL != "" && !validBaseURL(c.Login.BackchannelURL) {
		problems = append(problems, "login.backchannelUrl must be an http(s) URL")
	}
	if strings.TrimSpace(c.Login.ClientID) == "" {
		problems = append(problems, "login.clientId is required when login.enabled is true")
	}
	if !validBaseURL(c.Login.RedirectURL) {
		problems = append(problems, "login.redirectUrl must be an http(s) URL")
	}
	if c.Login.PostLogoutRedirectURL != "" && !validBaseURL(c.Login.PostLogoutRedirectURL) {
		problems = append(problems, "login.postLogoutRedirectUrl must be an http(s) URL")
	}
	if strings.TrimSpace(c.Login.RequiredGroup) == "" {
		problems = append(problems, "login.requiredGroup is required when login.enabled is true")
	}
	if strings.TrimSpace(c.Jwt.Issuer) == "" || strings.TrimSpace(c.Jwt.Audience) == "" {
		problems = append(problems, "jwt.issuer and jwt.audience are required when login.enabled is true")
	}
	if c.Login.BasePath != "" && !strings.HasPrefix(c.Login.BasePath, "/") {
		problems = append(problems, "login.basePath must start with /")
	}
	for _, m := range c.Login.RoleMappings {
		if strings.TrimSpace(m.Group) == "" || len(m.Roles) == 0 {
			problems = append(problems, "every login.roleMappings entry needs a group and roles")
		}
	}
	return problems
}

// problems lists what is wrong with the AI settings. Missing keys are not a problem: AI is then
// simply not configured.
func (a AI) problems() []string {
	var problems []string
	switch a.Provider {
	case AIProviderAuto, AIProviderOpenAI, AIProviderAnthropic, AIProviderGemini, AIProviderFake:
	default:
		problems = append(problems, fmt.Sprintf("ai.provider: %q is not one of openai, anthropic, gemini, fake or empty (auto)", a.Provider))
	}
	for name, v := range map[string]string{"openai": a.Models.OpenAI, "anthropic": a.Models.Anthropic, "gemini": a.Models.Gemini} {
		if strings.TrimSpace(v) == "" {
			problems = append(problems, "ai.models."+name+" is required")
		}
	}
	for name, v := range map[string]string{"openai": a.BaseURLs.OpenAI, "anthropic": a.BaseURLs.Anthropic, "gemini": a.BaseURLs.Gemini} {
		if !validBaseURL(v) {
			problems = append(problems, fmt.Sprintf("ai.baseUrls.%s: %q is not an http(s) URL without query", name, v))
		}
	}
	if a.Timeout <= 0 {
		problems = append(problems, "ai.timeout must be positive (e.g. 90s)")
	}
	if a.MaxRetries < 0 || a.MaxRetries > 10 {
		problems = append(problems, "ai.maxRetries must be 0-10")
	}
	if a.MaxOutputTokens < 16 {
		problems = append(problems, "ai.maxOutputTokens must be at least 16")
	}
	if a.MaxInputChars < 1 {
		problems = append(problems, "ai.maxInputChars must be positive")
	}
	slices.Sort(problems)
	return problems
}

// DatabaseURL is the owner's connection string (with the password from the secrets).
func (c Config) DatabaseURL() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.Database.User, c.Secrets.DBOwnerPassword),
		Host:   net.JoinHostPort(c.Database.Host, strconv.Itoa(c.Database.Port)),
		Path:   "/" + c.Database.Name,
	}
	if c.Database.SSLMode != "" {
		u.RawQuery = url.Values{"sslmode": {c.Database.SSLMode}}.Encode()
	}
	return u.String()
}

// Base is the configuration the shared base reads, for the given database URL.
func (c Config) Base(databaseURL string) configuration.Config {
	var base configuration.Config
	base.Manifest.MetaData = configuration.MetaData{Name: ServiceName, Port: c.HTTP.Port}
	base.Manifest.Data.ConnectionString = databaseURL
	base.Manifest.Storage.Path = c.Storage.Path
	base.Manifest.Jwt = configuration.JwtConfig{
		PublicKey:     c.Secrets.JwtPublicKey,
		Issuer:        c.Jwt.Issuer,
		Audience:      c.Jwt.Audience,
		SessionCookie: SessionCookie,
	}
	return base
}

// OriginAllowed reports whether origin is one of the web app's own origins.
func (i Identity) OriginAllowed(origin string) bool {
	return slices.Contains(i.AllowedOrigins, normaliseOrigin(origin))
}

func normaliseOrigins(in []string) []string {
	out := make([]string, 0, len(in))
	for _, o := range in {
		if o = normaliseOrigin(o); o != "" && !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return out
}

func normaliseOrigin(o string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(o)), "/")
}

func validOrigin(o string) bool {
	u, err := url.Parse(o)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" &&
		u.Path == "" && u.RawQuery == "" && u.Fragment == "" && u.User == nil
}

// validBaseURL accepts an http(s) URL with an optional path prefix, never a query, a fragment or
// credentials (API keys travel only in headers).
func validBaseURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" &&
		u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.User == nil
}
