package oidclogin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/oauth2"
)

// provider is the discovered OpenID provider. Discovery is lazy and retried, so the app starts
// (and serves everything else) while the identity provider is down.
type provider struct {
	cfg    Config
	client *http.Client
	now    func() time.Time

	mu         sync.Mutex
	discovered *discovered
}

type discovered struct {
	oauth2        oauth2.Config
	verifier      *oidc.IDTokenVerifier
	oidc          *oidc.Provider
	endSession    string
	revocationURL string
}

func newProvider(cfg Config, client *http.Client, now func() time.Time) *provider {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	var issuerBase, backchannelBase *url.URL
	if cfg.BackchannelURL != "" {
		if iu, err := url.Parse(strings.TrimSuffix(cfg.IssuerURL, "/")); err == nil && iu.Host != "" {
			if bu, err := url.Parse(strings.TrimSuffix(cfg.BackchannelURL, "/")); err == nil && bu.Host != "" {
				issuerBase, backchannelBase = iu, bu
			}
		}
	}
	traced := *client
	traced.Transport = tracingTransport{next: client.Transport, issuerBase: issuerBase, backchannelBase: backchannelBase}
	return &provider{cfg: cfg, client: &traced, now: now}
}

func (p *provider) context(ctx context.Context) context.Context {
	ctx = oidc.ClientContext(ctx, p.client)
	return context.WithValue(ctx, oauth2.HTTPClient, p.client)
}

func (p *provider) get(ctx context.Context) (*discovered, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.discovered != nil {
		return p.discovered, nil
	}
	// The key set keeps this context for its own JWKS requests (it ignores cancellation).
	op, err := oidc.NewProvider(p.context(ctx), p.cfg.IssuerURL)
	if err != nil {
		// A non-200 answer's error carries the response body (a raw provider payload): keep only
		// transport errors.
		var transport *url.Error
		if errors.As(err, &transport) {
			return nil, fmt.Errorf("oidc discovery of %s: %w", p.cfg.IssuerURL, err)
		}
		return nil, fmt.Errorf("oidc discovery of %s: unexpected response", p.cfg.IssuerURL)
	}
	var extra struct {
		EndSession string `json:"end_session_endpoint"`
		Revocation string `json:"revocation_endpoint"`
	}
	if err := op.Claims(&extra); err != nil {
		return nil, fmt.Errorf("oidc discovery: %w", err)
	}
	d := &discovered{
		oauth2: oauth2.Config{
			ClientID:     p.cfg.ClientID,
			ClientSecret: p.cfg.ClientSecret,
			Endpoint:     op.Endpoint(),
			RedirectURL:  p.cfg.RedirectURL,
			Scopes:       append([]string{oidc.ScopeOpenID}, p.cfg.Scopes...),
		},
		verifier:      op.VerifierContext(p.context(context.WithoutCancel(ctx)), &oidc.Config{ClientID: p.cfg.ClientID, Now: p.now}),
		oidc:          op,
		endSession:    extra.EndSession,
		revocationURL: extra.Revocation,
	}
	p.discovered = d
	return d, nil
}

// claims is what the login needs from an ID token or the userinfo response.
type claims struct {
	Subject     string
	Username    string
	DisplayName string
	Groups      []string
	Nonce       string
}

func (p *provider) claimsFrom(raw map[string]json.RawMessage) (claims, error) {
	var c claims
	str := func(name string) string {
		var s string
		_ = json.Unmarshal(raw[name], &s)
		return s
	}
	c.Subject = str("sub")
	c.Username = str(p.cfg.UsernameClaim)
	c.DisplayName = str(p.cfg.DisplayNameClaim)
	c.Nonce = str("nonce")
	if value, ok := raw[p.cfg.GroupsClaim]; ok {
		groups, err := stringList(value)
		if err != nil {
			return claims{}, fmt.Errorf("claim %q: %w", p.cfg.GroupsClaim, err)
		}
		c.Groups = groups
	}
	if c.Subject == "" {
		return claims{}, fmt.Errorf("no subject")
	}
	return c, nil
}

// stringList accepts a JSON string array or a single string.
func stringList(raw json.RawMessage) ([]string, error) {
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, nil
	}
	var single string
	if err := json.Unmarshal(raw, &single); err != nil {
		return nil, fmt.Errorf("not a string or a list of strings")
	}
	return []string{single}, nil
}

// normalizeGroup drops one leading slash, so Keycloak's full group paths ("/example-app-users") and
// plain names ("example-app-users") match the same config.
func normalizeGroup(g string) string { return strings.TrimPrefix(g, "/") }

func hasGroup(groups []string, want string) bool {
	want = normalizeGroup(want)
	return slices.ContainsFunc(groups, func(g string) bool { return normalizeGroup(g) == want })
}

// rolesFor maps groups to app roles, sorted and without duplicates.
func rolesFor(groups []string, mappings []RoleMapping) []string {
	roles := []string{}
	for _, m := range mappings {
		if hasGroup(groups, m.Group) {
			roles = append(roles, m.Roles...)
		}
	}
	slices.Sort(roles)
	return slices.Compact(roles)
}

// tracingTransport spans every outbound call to the provider and optionally rewrites
// IssuerURL-addressed backchannel calls to BackchannelURL. URLs carry no tokens (codes and tokens
// travel in POST bodies), but the query is dropped anyway.
type tracingTransport struct {
	next            http.RoundTripper
	issuerBase      *url.URL
	backchannelBase *url.URL
}

func (t tracingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = http.DefaultTransport
	}
	req := r
	if t.issuerBase != nil && t.backchannelBase != nil &&
		strings.EqualFold(r.URL.Scheme, t.issuerBase.Scheme) &&
		strings.EqualFold(r.URL.Host, t.issuerBase.Host) {
		issPath := strings.TrimSuffix(t.issuerBase.Path, "/")
		if issPath == "" || r.URL.Path == issPath || strings.HasPrefix(r.URL.Path, issPath+"/") {
			cloned := r.Clone(r.Context())
			cloned.URL.Scheme = t.backchannelBase.Scheme
			cloned.URL.Host = t.backchannelBase.Host
			cloned.URL.Path = strings.TrimSuffix(t.backchannelBase.Path, "/") + strings.TrimPrefix(r.URL.Path, issPath)
			cloned.Host = ""
			req = cloned
		}
	}
	ctx, span := otel.Tracer(instrumentationName).Start(req.Context(), "oidc "+req.Method+" "+req.URL.Path,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("http.request.method", req.Method), attribute.String("server.address", req.URL.Host),
			attribute.String("url.path", req.URL.Path)))
	defer span.End()
	resp, err := next.RoundTrip(req.WithContext(ctx))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "request failed")
		return nil, err
	}
	span.SetAttributes(attribute.Int("http.response.status_code", resp.StatusCode))
	if resp.StatusCode >= 500 {
		span.SetStatus(codes.Error, resp.Status)
	}
	return resp, nil
}
