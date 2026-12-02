// Package oidclogin is a provider-neutral OpenID Connect login for a browser app behind one
// origin: authorization code flow with PKCE, state and nonce, ID token validation against the
// provider's rotating JWKS, group-based admission, group → app role mapping, server-side sessions
// and logout.
//
// It plugs into the base's existing auth: after login the browser holds a short-lived access
// token (the service's own RS256 JWT, validated by auth.JwtService from
// configuration.JwtConfig) in the session cookie and an opaque refresh handle in a second cookie
// that only the auth routes see. Every request is checked against the session row through the
// auth.SessionChecker this package provides, so a revoked session or changed roles apply at once.
// On refresh the user is re-checked at the provider (refresh token grant): lost membership ends
// the session, changed groups change the roles.
//
// Provider tokens never reach the browser, URLs (after the callback) or logs.
package oidclogin

import (
	"context"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"golang.org/x/oauth2"
	"golang.org/x/sync/singleflight"
)

const instrumentationName = "github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"

// Audit actions.
const (
	ActionLogin         = "auth.login"
	ActionDenied        = "auth.denied"
	ActionRefreshDenied = "auth.refresh_denied"
	ActionRolesChanged  = "auth.roles_changed"
	ActionLogout        = "auth.logout"
)

// Codes in ErrorPath?login_error=<code>.
const (
	ErrorCancelled      = "cancelled"
	ErrorInvalidRequest = "invalid_request"
	ErrorNotAllowed     = "not_allowed"
	ErrorUnavailable    = "unavailable"
	ErrorFailed         = "failed"
)

const (
	flowCookie   = "oidc_flow"
	flowLifetime = 10 * time.Minute
	// refreshReuseWindow: a refresh within this long of the previous one (another tab, a retry)
	// reuses its provider check instead of spending the provider refresh token again.
	refreshReuseWindow = 10 * time.Second
)

var errSessionEnded = errors.New("session ended")

// Params are New's dependencies; fx fills them.
type Params struct {
	fx.In
	Config    Config
	JwtConfig *configuration.JwtConfig
	Store     SessionStore
	Recorder  audit.Recorder
	Logger    *zap.Logger
	Now       func() time.Time
	// HTTPClient for calls to the provider; default: 10 s timeout.
	HTTPClient *http.Client `name:"oidclogin" optional:"true"`
}

// Login holds the routes and the session checker.
type Login struct {
	cfg       Config
	jwt       *configuration.JwtConfig
	key       *rsa.PrivateKey
	store     SessionStore
	record    audit.Recorder
	logger    *zap.Logger
	now       func() time.Time
	provider  *provider
	refreshes singleflight.Group

	logins    metric.Int64Counter
	refreshed metric.Int64Counter
	logouts   metric.Int64Counter
}

// New validates the config (a missing secret fails startup naming its key) and builds the login.
// The provider is discovered on first use, so a provider outage doesn't stop the app starting.
func New(p Params) (*Login, error) {
	cfg := p.Config.WithDefaults()
	key, err := cfg.validate(p.JwtConfig)
	if err != nil {
		return nil, err
	}
	now := p.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	meter := otel.Meter(instrumentationName)
	logins, _ := meter.Int64Counter(telemetry.MetricName("oidc_logins"),
		metric.WithDescription("OIDC login callbacks, by result (ok, denied, error) and reason"))
	refreshed, _ := meter.Int64Counter(telemetry.MetricName("oidc_refreshes"),
		metric.WithDescription("Session refreshes, by result (ok, ended, error) and reason"))
	logouts, _ := meter.Int64Counter(telemetry.MetricName("oidc_logouts"), metric.WithDescription("Logouts"))
	return &Login{
		cfg: cfg, jwt: p.JwtConfig, key: key, store: p.Store, record: p.Recorder, logger: p.Logger, now: now,
		provider: newProvider(cfg, p.HTTPClient, now),
		logins:   logins, refreshed: refreshed, logouts: logouts,
	}, nil
}

// SessionChecker is the auth.SessionChecker for the base's authentication middleware.
func (l *Login) SessionChecker() auth.SessionChecker {
	return sessionChecker{store: l.store, now: l.now}
}

// Routes mounts GET login, GET callback, POST refresh, POST logout and GET me under BasePath.
func (l *Login) Routes(r chi.Router) {
	r.Route(l.cfg.BasePath, func(r chi.Router) {
		r.Use(noStore)
		r.Get("/login", l.login)
		r.Get("/callback", l.callback)
		r.Post("/refresh", l.refresh)
		r.Post("/logout", l.logout)
		r.Get("/me", l.me)
	})
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// flowClaims travel in a signed, short-lived cookie between login and callback.
type flowClaims struct {
	jwt.RegisteredClaims
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	ReturnTo string `json:"return_to"`
}

func (l *Login) flowAudience() string { return l.jwt.Audience + "#oidc-flow" }

// login starts the authorization code flow: GET {base}/login?return_to=/some/page.
func (l *Login) login(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	returnTo := r.URL.Query().Get("return_to")
	if !isLocalPath(returnTo) {
		returnTo = l.cfg.AfterLoginPath
	}
	d, err := l.provider.get(ctx)
	if err != nil {
		l.loginResult(ctx, "error", "provider_unavailable", err)
		l.redirectError(w, r, ErrorUnavailable)
		return
	}
	state, err1 := randomString(32)
	nonce, err2 := randomString(32)
	if err := errors.Join(err1, err2); err != nil {
		l.loginResult(ctx, "error", "random", err)
		l.redirectError(w, r, ErrorFailed)
		return
	}
	verifier := oauth2.GenerateVerifier()
	now := l.now()
	flow, err := jwt.NewWithClaims(jwt.SigningMethodRS256, flowClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: l.jwt.Issuer, Audience: jwt.ClaimStrings{l.flowAudience()},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(flowLifetime)),
		},
		State: state, Nonce: nonce, Verifier: verifier, ReturnTo: returnTo,
	}).SignedString(l.key)
	if err != nil {
		l.loginResult(ctx, "error", "sign_flow", err)
		l.redirectError(w, r, ErrorFailed)
		return
	}
	http.SetCookie(w, l.cookie(flowCookie, flow, l.cfg.BasePath+"/callback", flowLifetime))
	http.Redirect(w, r, d.oauth2.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}

// callback completes the flow: GET {base}/callback?code=…&state=…
func (l *Login) callback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	http.SetCookie(w, l.cookie(flowCookie, "", l.cfg.BasePath+"/callback", -1))

	flow, err := l.readFlow(r)
	if err != nil {
		l.loginResult(ctx, "denied", "flow_missing", err)
		l.redirectError(w, r, ErrorInvalidRequest)
		return
	}
	if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(flow.State)) != 1 {
		l.loginResult(ctx, "denied", "state_mismatch", nil)
		l.redirectError(w, r, ErrorInvalidRequest)
		return
	}
	if code := query.Get("error"); code != "" {
		// The provider's error code is a fixed vocabulary; its description is not logged.
		l.loginResult(ctx, "denied", "provider_error", errors.New(safeCode(code)))
		if code == "access_denied" {
			l.redirectError(w, r, ErrorCancelled)
		} else {
			l.redirectError(w, r, ErrorFailed)
		}
		return
	}
	d, err := l.provider.get(ctx)
	if err != nil {
		l.loginResult(ctx, "error", "provider_unavailable", err)
		l.redirectError(w, r, ErrorUnavailable)
		return
	}
	token, err := d.oauth2.Exchange(l.provider.context(ctx), query.Get("code"), oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		l.loginResult(ctx, "denied", "exchange_failed", sanitize(err))
		l.redirectError(w, r, ErrorFailed)
		return
	}
	c, err := l.verifyIDToken(ctx, d, token)
	if err != nil {
		l.loginResult(ctx, "denied", "token_invalid", err)
		l.redirectError(w, r, ErrorFailed)
		return
	}
	if subtle.ConstantTimeCompare([]byte(c.Nonce), []byte(flow.Nonce)) != 1 {
		l.loginResult(ctx, "denied", "nonce_mismatch", nil)
		l.redirectError(w, r, ErrorFailed)
		return
	}
	if !hasGroup(c.Groups, l.cfg.RequiredGroup) {
		l.loginResult(ctx, "denied", "not_member", nil)
		l.auditDenied(ctx, ActionDenied, c, "not_member")
		l.redirectError(w, r, ErrorNotAllowed)
		return
	}

	session, refreshToken, err := l.startSession(ctx, c, token.RefreshToken)
	if err != nil {
		l.loginResult(ctx, "error", "session", err)
		l.redirectError(w, r, ErrorFailed)
		return
	}
	if err := l.setSessionCookies(w, session, refreshToken); err != nil {
		l.loginResult(ctx, "error", "sign_access", err)
		l.redirectError(w, r, ErrorFailed)
		return
	}
	l.loginResult(ctx, "ok", "", nil)
	logging.FromContext(ctx, l.logger).Info("login", zap.String("subject", c.Subject), zap.String("session_id", session.ID),
		zap.Strings("roles", session.Roles))
	http.Redirect(w, r, flow.ReturnTo, http.StatusSeeOther)
}

func (l *Login) readFlow(r *http.Request) (*flowClaims, error) {
	cookie, err := r.Cookie(flowCookie)
	if err != nil || cookie.Value == "" {
		return nil, errors.New("no login flow cookie (expired, or the login started elsewhere)")
	}
	flow := &flowClaims{}
	_, err = jwt.ParseWithClaims(cookie.Value, flow, func(*jwt.Token) (any, error) { return &l.key.PublicKey, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}), jwt.WithIssuer(l.jwt.Issuer),
		jwt.WithAudience(l.flowAudience()), jwt.WithExpirationRequired(), jwt.WithTimeFunc(l.now))
	if err != nil {
		return nil, fmt.Errorf("login flow cookie rejected: %w", err)
	}
	if !isLocalPath(flow.ReturnTo) {
		flow.ReturnTo = l.cfg.AfterLoginPath
	}
	return flow, nil
}

// verifyIDToken checks the token's signature (JWKS, refetched when the provider rotates keys),
// issuer, audience and expiry, and reads the claims. The nonce is checked by the caller.
func (l *Login) verifyIDToken(ctx context.Context, d *discovered, token *oauth2.Token) (claims, error) {
	raw, _ := token.Extra("id_token").(string)
	if raw == "" {
		return claims{}, errors.New("no id_token in the token response")
	}
	idToken, err := d.verifier.Verify(l.provider.context(ctx), raw)
	if err != nil {
		return claims{}, err
	}
	var fields map[string]json.RawMessage
	if err := idToken.Claims(&fields); err != nil {
		return claims{}, err
	}
	return l.provider.claimsFrom(fields)
}

// startSession stores the session and audits the login. A login that can't be audited doesn't
// happen: the session is revoked again.
func (l *Login) startSession(ctx context.Context, c claims, providerRefreshToken string) (Session, string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Session{}, "", err
	}
	refreshToken, refreshHash, err := newRefreshToken()
	if err != nil {
		return Session{}, "", err
	}
	now := l.now()
	absolute := now.Add(l.cfg.AbsoluteLifetime)
	s := Session{
		ID: id.String(), Subject: c.Subject, Username: c.Username, DisplayName: c.DisplayName,
		Roles: rolesFor(c.Groups, l.cfg.RoleMappings), RefreshTokenHash: refreshHash, ProviderRefreshToken: providerRefreshToken,
		CreatedAt: now, LastRefreshedAt: now, IdleExpiresAt: minTime(now.Add(l.cfg.IdleTimeout), absolute), AbsoluteExpiresAt: absolute,
	}
	if err := l.store.CreateSession(ctx, s); err != nil {
		return Session{}, "", fmt.Errorf("create session: %w", err)
	}
	err = l.record(withActor(ctx, s), audit.Entry{Action: ActionLogin, TargetType: "session", TargetID: s.ID,
		After: map[string]any{"roles": s.Roles}})
	if err != nil {
		revokeErr := l.store.RevokeSession(context.WithoutCancel(ctx), s.ID, "audit_failed", now)
		return Session{}, "", errors.Join(fmt.Errorf("audit login: %w", err), revokeErr)
	}
	return s, refreshToken, nil
}

// refresh issues a new access token: POST {base}/refresh with the refresh cookie. It re-checks the
// user at the provider, so lost membership ends the session and changed groups change the roles.
// 204 with new cookies; 401 when the session has ended; 503 when the provider can't be reached.
func (l *Login) refresh(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	token := l.refreshToken(r)
	if token == "" {
		l.refreshResult(ctx, "ended", "no_cookie", nil)
		httpx.WriteError(w, r, httpx.Problem{Status: http.StatusUnauthorized, Reason: httpx.ReasonLoginRequired, Message: "Not signed in"})
		return
	}
	hash := hashRefreshToken(token)
	// Tabs refreshing at once share one provider round trip.
	v, err, _ := l.refreshes.Do(hex.EncodeToString(hash), func() (any, error) {
		return l.refreshSession(context.WithoutCancel(ctx), hash)
	})
	switch {
	case errors.Is(err, errSessionEnded):
		l.clearCookies(w)
		httpx.WriteError(w, r, httpx.Problem{Status: http.StatusUnauthorized, Reason: httpx.ReasonSessionEnded, Message: "The session has ended"})
		return
	case err != nil:
		l.refreshResult(ctx, "error", "unavailable", err)
		httpx.WriteError(w, r, httpx.Problem{Status: http.StatusServiceUnavailable, Reason: httpx.ReasonSessionCheckUnavailable, Message: "The sign-in could not be checked, try again later"})
		return
	}
	if err := l.setSessionCookies(w, v.(Session), token); err != nil {
		l.refreshResult(ctx, "error", "sign_access", err)
		httpx.WriteError(w, r, httpx.Problem{Status: http.StatusInternalServerError, Reason: httpx.ReasonInternal, Message: "Could not issue a token"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (l *Login) refreshSession(ctx context.Context, hash []byte) (Session, error) {
	s, found, err := l.store.SessionByRefreshHash(ctx, hash)
	if err != nil {
		return Session{}, fmt.Errorf("load session: %w", err)
	}
	now := l.now()
	if !found || !s.Active(now) {
		l.refreshResult(ctx, "ended", "session_inactive", nil)
		return Session{}, errSessionEnded
	}

	if now.Sub(s.LastRefreshedAt) >= refreshReuseWindow {
		d, err := l.provider.get(ctx)
		if err != nil {
			return Session{}, err
		}
		token, err := d.oauth2.TokenSource(l.provider.context(ctx),
			&oauth2.Token{RefreshToken: s.ProviderRefreshToken, Expiry: time.Unix(1, 0)}).Token()
		var retrieve *oauth2.RetrieveError
		if errors.As(err, &retrieve) && retrieve.Response != nil && retrieve.Response.StatusCode < 500 {
			// invalid_grant and friends: the provider ended the session or disabled the user.
			return Session{}, l.endSession(ctx, s, RevokedProviderRejected, sanitize(err))
		}
		if err != nil {
			return Session{}, sanitize(err)
		}
		c, err := l.refreshedClaims(ctx, d, token)
		if err != nil {
			return Session{}, err
		}
		if c.Subject != s.Subject {
			return Session{}, l.endSession(ctx, s, RevokedProviderRejected, errors.New("subject changed"))
		}
		if !hasGroup(c.Groups, l.cfg.RequiredGroup) {
			return Session{}, l.endSession(ctx, s, RevokedNotMember, nil)
		}
		roles := rolesFor(c.Groups, l.cfg.RoleMappings)
		if !slices.Equal(roles, s.Roles) {
			if err := l.record(withActor(ctx, s), audit.Entry{Action: ActionRolesChanged, TargetType: "session", TargetID: s.ID,
				Before: map[string]any{"roles": s.Roles}, After: map[string]any{"roles": roles}}); err != nil {
				return Session{}, fmt.Errorf("audit role change: %w", err)
			}
		}
		s.Roles, s.Username, s.DisplayName = roles, c.Username, c.DisplayName
		if token.RefreshToken != "" {
			s.ProviderRefreshToken = token.RefreshToken
		}
		s.LastRefreshedAt = now
	}
	s.IdleExpiresAt = minTime(now.Add(l.cfg.IdleTimeout), s.AbsoluteExpiresAt)
	if err := l.store.UpdateSession(ctx, s); err != nil {
		return Session{}, fmt.Errorf("update session: %w", err)
	}
	l.refreshResult(ctx, "ok", "", nil)
	return s, nil
}

// refreshedClaims reads the user from the refreshed ID token, or from userinfo when the provider
// doesn't return one on refresh.
func (l *Login) refreshedClaims(ctx context.Context, d *discovered, token *oauth2.Token) (claims, error) {
	if raw, _ := token.Extra("id_token").(string); raw != "" {
		return l.verifyIDToken(ctx, d, token)
	}
	info, err := d.oidc.UserInfo(l.provider.context(ctx), oauth2.StaticTokenSource(token))
	if err != nil {
		return claims{}, fmt.Errorf("userinfo: %w", sanitize(err))
	}
	var fields map[string]json.RawMessage
	if err := info.Claims(&fields); err != nil {
		return claims{}, err
	}
	return l.provider.claimsFrom(fields)
}

// endSession revokes s after a failed re-check and audits it.
func (l *Login) endSession(ctx context.Context, s Session, reason string, cause error) error {
	if err := l.store.RevokeSession(ctx, s.ID, reason, l.now()); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	l.refreshResult(ctx, "ended", reason, cause)
	l.auditDenied(withActor(ctx, s), ActionRefreshDenied, claims{Subject: s.Subject}, reason)
	return errSessionEnded
}

// logout ends the session: POST {base}/logout. It answers {"logoutUrl": "…"} (empty when the
// provider has no end-session endpoint); the frontend navigates there to end the provider's
// single sign-on session too.
func (l *Login) logout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s, found, err := l.currentSession(r)
	if err != nil {
		logging.FromContext(ctx, l.logger).Error("logout: load session", zap.Error(err))
		httpx.WriteError(w, r, httpx.Problem{Status: http.StatusServiceUnavailable, Reason: httpx.ReasonUnavailable, Message: "Logout failed, try again later"})
		return
	}
	if found && s.RevokedAt == nil {
		if err := l.store.RevokeSession(ctx, s.ID, RevokedLogout, l.now()); err != nil {
			logging.FromContext(ctx, l.logger).Error("logout: revoke session", zap.Error(err))
			httpx.WriteError(w, r, httpx.Problem{Status: http.StatusServiceUnavailable, Reason: httpx.ReasonUnavailable, Message: "Logout failed, try again later"})
			return
		}
		l.logouts.Add(ctx, 1)
		if err := l.record(withActor(ctx, s), audit.Entry{Action: ActionLogout, TargetType: "session", TargetID: s.ID}); err != nil {
			// The session is already revoked; losing the record must not keep the user signed in.
			logging.FromContext(ctx, l.logger).Error("logout: audit", zap.Error(err))
		}
		l.revokeAtProvider(ctx, s.ProviderRefreshToken)
	}
	l.clearCookies(w)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"logoutUrl": l.providerLogoutURL(ctx)})
}

func (l *Login) currentSession(r *http.Request) (Session, bool, error) {
	if token := l.refreshToken(r); token != "" {
		s, found, err := l.store.SessionByRefreshHash(r.Context(), hashRefreshToken(token))
		if err != nil || found {
			return s, found, err
		}
	}
	if identity := auth.Current(r.Context()); identity != nil && identity.SessionId != "" {
		s, found, err := l.store.SessionByID(r.Context(), identity.SessionId)
		if err != nil || !found || s.Subject != identity.Id {
			return Session{}, false, err
		}
		return s, true, nil
	}
	return Session{}, false, nil
}

// revokeAtProvider revokes the provider refresh token (RFC 7009) when the provider supports it.
// Best effort: the session is already over here.
func (l *Login) revokeAtProvider(ctx context.Context, refreshToken string) {
	d, err := l.provider.get(ctx)
	if err != nil || d.revocationURL == "" || refreshToken == "" {
		return
	}
	form := url.Values{"token": {refreshToken}, "token_type_hint": {"refresh_token"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.revocationURL, strings.NewReader(form.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(l.cfg.ClientID), url.QueryEscape(l.cfg.ClientSecret))
	resp, err := l.provider.client.Do(req)
	if err != nil {
		logging.FromContext(ctx, l.logger).Warn("logout: provider token revocation failed", zap.Error(sanitize(err)))
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		logging.FromContext(ctx, l.logger).Warn("logout: provider token revocation refused", zap.Int("status", resp.StatusCode))
	}
}

func (l *Login) providerLogoutURL(ctx context.Context) string {
	if l.cfg.PostLogoutRedirectURL == "" {
		return ""
	}
	d, err := l.provider.get(ctx)
	if err != nil || d.endSession == "" {
		return ""
	}
	u, err := url.Parse(d.endSession)
	if err != nil {
		return ""
	}
	// No id_token_hint: tokens never go into URLs. Keycloak then asks the user to confirm.
	q := u.Query()
	q.Set("client_id", l.cfg.ClientID)
	q.Set("post_logout_redirect_uri", l.cfg.PostLogoutRedirectURL)
	u.RawQuery = q.Encode()
	return u.String()
}

// me returns the signed-in user and their permissions: GET {base}/me.
func (l *Login) me(w http.ResponseWriter, r *http.Request) {
	identity := auth.Current(r.Context())
	if identity == nil {
		httpx.WriteError(w, r, httpx.Problem{Status: http.StatusUnauthorized, Reason: httpx.ReasonLoginRequired, Message: "Not signed in"})
		return
	}
	permissions := auth.PermissionsFor(identity.Roles)
	if permissions == nil {
		permissions = []auth.Permission{}
	}
	roles := identity.Roles
	if roles == nil {
		roles = []string{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"id": identity.Id, "userName": identity.UserName, "displayName": identity.DisplayName(),
		"roles": roles, "permissions": permissions,
	})
}

// setSessionCookies issues an access token for s and sets both cookies.
func (l *Login) setSessionCookies(w http.ResponseWriter, s Session, refreshToken string) error {
	now := l.now()
	jti, err := randomString(16)
	if err != nil {
		return err
	}
	access, err := jwt.NewWithClaims(jwt.SigningMethodRS256, auth.JwtClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: l.jwt.Issuer, Audience: jwt.ClaimStrings{l.jwt.Audience}, Subject: s.Subject, ID: jti,
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(l.cfg.AccessTokenTTL)),
		},
		Id: s.Subject, UserName: s.Username, Nickname: s.DisplayName, Roles: s.Roles, SessionId: s.ID,
	}).SignedString(l.key)
	if err != nil {
		return err
	}
	http.SetCookie(w, l.cookie(l.jwt.SessionCookie, access, "/", l.cfg.AccessTokenTTL))
	http.SetCookie(w, l.cookie(l.cfg.RefreshCookie, refreshToken, l.cfg.BasePath, s.IdleExpiresAt.Sub(now)))
	return nil
}

func (l *Login) clearCookies(w http.ResponseWriter) {
	http.SetCookie(w, l.cookie(l.jwt.SessionCookie, "", "/", -1))
	http.SetCookie(w, l.cookie(l.cfg.RefreshCookie, "", l.cfg.BasePath, -1))
}

func (l *Login) refreshToken(r *http.Request) string {
	cookie, err := r.Cookie(l.cfg.RefreshCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// secureCookies reports whether RedirectURL uses HTTPS; local HTTP stacks omit the Secure flag
// so browsers and curl store cookies cleanly over http://localhost.
func (l *Login) secureCookies() bool {
	u, err := url.Parse(strings.TrimSpace(l.cfg.RedirectURL))
	return err == nil && strings.EqualFold(u.Scheme, "https")
}

// cookie builds a same-origin, script-proof cookie. ttl < 0 deletes it.
func (l *Login) cookie(name, value, path string, ttl time.Duration) *http.Cookie {
	maxAge := -1
	if ttl >= 0 {
		maxAge = max(int(ttl/time.Second), 1)
	}
	return &http.Cookie{Name: name, Value: value, Path: path, MaxAge: maxAge, HttpOnly: true, Secure: l.secureCookies(), SameSite: http.SameSiteLaxMode} // #nosec G124 -- Secure matches RedirectURL scheme (true for HTTPS)
}

func (l *Login) redirectError(w http.ResponseWriter, r *http.Request, code string) {
	u, _ := url.Parse(l.cfg.ErrorPath)
	q := u.Query()
	q.Set("login_error", code)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

func (l *Login) loginResult(ctx context.Context, result, reason string, err error) {
	l.logins.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result), attribute.String("reason", reason)))
	if result == "ok" {
		return
	}
	fields := []zap.Field{zap.String("result", result), zap.String("reason", reason)}
	if err != nil {
		fields = append(fields, zap.String("error", err.Error()))
	}
	logging.FromContext(ctx, l.logger).Warn("login failed", fields...)
}

func (l *Login) refreshResult(ctx context.Context, result, reason string, err error) {
	l.refreshed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result), attribute.String("reason", reason)))
	if result == "ended" && reason != "no_cookie" && reason != "session_inactive" {
		fields := []zap.Field{zap.String("reason", reason)}
		if err != nil {
			fields = append(fields, zap.String("error", err.Error()))
		}
		logging.FromContext(ctx, l.logger).Info("session ended on refresh", fields...)
	}
}

// auditDenied records a denial; the subject is the provider's user id.
func (l *Login) auditDenied(ctx context.Context, action string, c claims, reason string) {
	if err := l.record(ctx, audit.Entry{Action: action, TargetType: "oidc_subject", TargetID: c.Subject,
		After: map[string]any{"reason": reason}}); err != nil {
		logging.FromContext(ctx, l.logger).Error("audit denial", zap.String("action", action), zap.Error(err))
	}
}

func withActor(ctx context.Context, s Session) context.Context {
	return auth.NewContext(ctx, auth.AuthState{LoggedIn: true, Identity: &auth.TokenIdentity{
		Id: s.Subject, UserName: s.Username, Nickname: s.DisplayName, Roles: s.Roles, SessionId: s.ID,
	}})
}

// sanitize drops the provider's response body from token endpoint errors (it is a raw provider
// payload); the status and the OAuth error code are kept.
func sanitize(err error) error {
	var retrieve *oauth2.RetrieveError
	if errors.As(err, &retrieve) {
		status := 0
		if retrieve.Response != nil {
			status = retrieve.Response.StatusCode
		}
		return fmt.Errorf("token endpoint answered %d %s", status, safeCode(retrieve.ErrorCode))
	}
	return err
}

// safeCode keeps an OAuth error code only if it looks like one.
func safeCode(code string) string {
	if len(code) > 40 || strings.IndexFunc(code, func(r rune) bool { return r != '_' && (r < 'a' || r > 'z') }) >= 0 {
		return "unrecognised_error"
	}
	return code
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
