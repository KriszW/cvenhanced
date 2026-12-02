// Package oidc implements OpenID Connect 1.0 protocol flows: discovery metadata, JWKS,
// authorization code + S256 PKCE validation, token exchange/refresh, userinfo, and revocation.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/idp/internal/config"
	"github.com/KriszW/cvenhanced/service/idp/internal/store"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// AuthRequestParams holds incoming /authorize query or form parameters.
type AuthRequestParams struct {
	ClientID            string
	RedirectURI         string
	ResponseType        string
	Scope               string
	State               string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
	Prompt              string
}

// ValidatedAuthRequest has passed client, redirect_uri, PKCE, and scope validation.
type ValidatedAuthRequest struct {
	ClientID            string
	RedirectURI         string
	Scope               string
	State               string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
	PromptLogin         bool
}

// OAuthError represents an OAuth2/OIDC JSON or redirect error.
type OAuthError struct {
	Status      int
	Code        string
	Description string
	RedirectURI string
	State       string
}

func (e *OAuthError) Error() string {
	return e.Code + ": " + e.Description
}

// TokenResponse matches RFC 6749 / OIDC Core token endpoint responses.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	IDToken      string `json:"id_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

// Service executes stateless OIDC protocol operations backed by Store.
type Service struct {
	cfg   config.Config
	store store.Store
	now   func() time.Time
}

// New constructs an OIDC protocol Service.
func New(cfg config.Config, st store.Store, now func() time.Time) *Service {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{cfg: cfg, store: st, now: now}
}

// Discovery returns the OpenID Provider metadata document.
func (s *Service) Discovery() map[string]any {
	iss := s.cfg.IssuerURL
	return map[string]any{
		"issuer":                                iss,
		"authorization_endpoint":                iss + "/authorize",
		"token_endpoint":                        iss + "/token",
		"userinfo_endpoint":                     iss + "/userinfo",
		"jwks_uri":                              iss + "/jwks.json",
		"end_session_endpoint":                  iss + "/logout",
		"revocation_endpoint":                   iss + "/revoke",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"scopes_supported":                      []string{"openid", "profile", "email"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"code_challenge_methods_supported":      []string{"S256"},
		"claims_supported": []string{
			"sub", "iss", "aud", "exp", "iat", "nonce",
			"preferred_username", "name", "email", "groups", "roles",
		},
	}
}

// JWKS returns the public RSA JSON Web Key Set.
func (s *Service) JWKS(ctx context.Context) (map[string]any, error) {
	if _, err := s.store.EnsureSigningKey(ctx, s.now()); err != nil {
		return nil, err
	}
	keys, err := s.store.ListPublicJWKs(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"keys": keys}, nil
}

// ValidateAuthorizeRequest checks client identity, registered redirect_uri, and PKCE rules.
// Unsafe client/redirect errors have an empty RedirectURI on OAuthError so callers never open-redirect.
func (s *Service) ValidateAuthorizeRequest(ctx context.Context, p AuthRequestParams) (ValidatedAuthRequest, *OAuthError) {
	client, err := s.store.ClientByID(ctx, strings.TrimSpace(p.ClientID))
	if err != nil {
		return ValidatedAuthRequest{}, &OAuthError{
			Status: http.StatusBadRequest, Code: "invalid_request", Description: "unknown client_id",
		}
	}
	redirectURI := strings.TrimSpace(p.RedirectURI)
	if redirectURI == "" || !slices.Contains(client.RedirectURIs, redirectURI) {
		return ValidatedAuthRequest{}, &OAuthError{
			Status: http.StatusBadRequest, Code: "invalid_request", Description: "redirect_uri is not registered for this client",
		}
	}
	redirectErr := func(code, desc string) (ValidatedAuthRequest, *OAuthError) {
		return ValidatedAuthRequest{}, &OAuthError{
			Status: http.StatusSeeOther, Code: code, Description: desc, RedirectURI: redirectURI, State: p.State,
		}
	}
	if p.ResponseType != "code" {
		return redirectErr("unsupported_response_type", "only response_type=code is supported")
	}
	scopes := strings.Fields(p.Scope)
	if !slices.Contains(scopes, "openid") {
		return redirectErr("invalid_scope", "openid scope is required")
	}
	if p.CodeChallengeMethod != "S256" || !validChallenge(p.CodeChallenge) {
		return redirectErr("invalid_request", "PKCE S256 code_challenge is required")
	}
	return ValidatedAuthRequest{
		ClientID:            client.ClientID,
		RedirectURI:         redirectURI,
		Scope:               strings.Join(scopes, " "),
		State:               p.State,
		Nonce:               p.Nonce,
		CodeChallenge:       p.CodeChallenge,
		CodeChallengeMethod: p.CodeChallengeMethod,
		PromptLogin:         slices.Contains(strings.Fields(p.Prompt), "login"),
	}, nil
}

// IssueAuthorizationCode mints a single-use short-lived authorization code for user.
func (s *Service) IssueAuthorizationCode(ctx context.Context, user store.User, req ValidatedAuthRequest) (string, error) {
	raw, err := randomToken(32)
	if err != nil {
		return "", err
	}
	now := s.now()
	if err := s.store.CreateAuthCode(ctx, store.AuthCode{
		CodeHash:            store.HashToken(raw),
		ClientID:            req.ClientID,
		UserID:              user.ID,
		RedirectURI:         req.RedirectURI,
		Scope:               req.Scope,
		Nonce:               req.Nonce,
		CodeChallenge:       req.CodeChallenge,
		CodeChallengeMethod: req.CodeChallengeMethod,
		CreatedAt:           now,
		ExpiresAt:           now.Add(s.cfg.CodeTTL),
	}); err != nil {
		return "", err
	}
	return raw, nil
}

// ExchangeAuthorizationCode swaps a single-use PKCE authorization code for ID, access, and refresh tokens.
func (s *Service) ExchangeAuthorizationCode(ctx context.Context, clientID, clientSecret, code, redirectURI, verifier string) (TokenResponse, *OAuthError) {
	if oauthErr := s.verifyClient(ctx, clientID, clientSecret); oauthErr != nil {
		return TokenResponse{}, oauthErr
	}
	if code == "" || !validVerifier(verifier) {
		return TokenResponse{}, &OAuthError{Status: http.StatusBadRequest, Code: "invalid_grant", Description: "invalid code or code_verifier"}
	}
	now := s.now()
	ac, err := s.store.ConsumeAuthCode(ctx, store.HashToken(code), now)
	if err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusBadRequest, Code: "invalid_grant", Description: "invalid or expired authorization code"}
	}
	if ac.ClientID != clientID || ac.RedirectURI != redirectURI {
		return TokenResponse{}, &OAuthError{Status: http.StatusBadRequest, Code: "invalid_grant", Description: "redirect_uri or client_id mismatch"}
	}
	sum := sha256.Sum256([]byte(verifier))
	computedChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(computedChallenge), []byte(ac.CodeChallenge)) != 1 {
		return TokenResponse{}, &OAuthError{Status: http.StatusBadRequest, Code: "invalid_grant", Description: "PKCE verification failed"}
	}

	user, err := s.store.UserByID(ctx, ac.UserID)
	if err != nil || user.Disabled {
		return TokenResponse{}, &OAuthError{Status: http.StatusBadRequest, Code: "invalid_grant", Description: "account unavailable"}
	}

	rawRefresh, err := randomToken(32)
	if err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "token generation failed"}
	}
	rtID, err := uuid.NewV7()
	if err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "id generation failed"}
	}
	famID, err := uuid.NewV7()
	if err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "id generation failed"}
	}
	if err := s.store.CreateRefreshToken(ctx, store.RefreshToken{
		ID: rtID, FamilyID: famID, TokenHash: store.HashToken(rawRefresh),
		ClientID: clientID, UserID: user.ID, Scope: ac.Scope,
		CreatedAt: now, ExpiresAt: now.Add(s.cfg.RefreshTTL),
	}); err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "persist refresh token failed"}
	}

	return s.signTokens(ctx, user, clientID, ac.Nonce, ac.Scope, rawRefresh, now)
}

// RefreshTokenGrant validates client credentials and rotates a refresh token, issuing fresh ID/access tokens.
func (s *Service) RefreshTokenGrant(ctx context.Context, clientID, clientSecret, rawToken string) (TokenResponse, *OAuthError) {
	if oauthErr := s.verifyClient(ctx, clientID, clientSecret); oauthErr != nil {
		return TokenResponse{}, oauthErr
	}
	if rawToken == "" {
		return TokenResponse{}, &OAuthError{Status: http.StatusBadRequest, Code: "invalid_grant", Description: "missing refresh_token"}
	}
	now := s.now()
	nextRaw, err := randomToken(32)
	if err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "token generation failed"}
	}
	nextID, err := uuid.NewV7()
	if err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "id generation failed"}
	}
	rt, user, err := s.store.RotateRefreshToken(ctx, store.HashToken(rawToken), store.HashToken(nextRaw), nextID, now.Add(s.cfg.RefreshTTL), now)
	if err != nil || rt.ClientID != clientID {
		return TokenResponse{}, &OAuthError{Status: http.StatusBadRequest, Code: "invalid_grant", Description: "refresh token expired or revoked"}
	}
	return s.signTokens(ctx, user, clientID, "", rt.Scope, nextRaw, now)
}

// UserInfo verifies an RS256 bearer access token and returns current active user claims.
func (s *Service) UserInfo(ctx context.Context, accessToken string) (map[string]any, *OAuthError) {
	if accessToken == "" {
		return nil, &OAuthError{Status: http.StatusUnauthorized, Code: "invalid_token", Description: "missing bearer token"}
	}
	jwks, err := s.store.ListPublicJWKs(ctx)
	if err != nil {
		return nil, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "unable to load keys"}
	}
	type accessClaims struct {
		jwt.RegisteredClaims
		TokenUse string `json:"token_use"`
	}
	claims := &accessClaims{}
	parsed, err := jwt.ParseWithClaims(accessToken, claims, func(tok *jwt.Token) (any, error) {
		kid, _ := tok.Header["kid"].(string)
		for _, k := range jwks {
			if k.Kid == kid {
				return publicKeyFromJWK(k)
			}
		}
		return nil, errors.New("unknown key id")
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithIssuer(s.cfg.IssuerURL),
		jwt.WithTimeFunc(s.now),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !parsed.Valid || claims.TokenUse != "access" {
		return nil, &OAuthError{Status: http.StatusUnauthorized, Code: "invalid_token", Description: "access token rejected"}
	}
	uid, err := uuid.Parse(claims.Subject)
	if err != nil {
		return nil, &OAuthError{Status: http.StatusUnauthorized, Code: "invalid_token", Description: "invalid subject"}
	}
	user, err := s.store.UserByID(ctx, uid)
	if err != nil || user.Disabled {
		return nil, &OAuthError{Status: http.StatusUnauthorized, Code: "invalid_token", Description: "account unavailable"}
	}
	out := map[string]any{
		"sub":                user.ID.String(),
		"preferred_username": user.Username,
		"name":               user.DisplayName,
		"groups":             slices.Clone(user.Groups),
		"roles":              slices.Clone(user.Roles),
	}
	if user.Email != "" {
		out["email"] = user.Email
	}
	return out, nil
}

// Revoke handles RFC 7009 token revocation for refresh tokens.
func (s *Service) Revoke(ctx context.Context, clientID, clientSecret, rawToken string) *OAuthError {
	if oauthErr := s.verifyClient(ctx, clientID, clientSecret); oauthErr != nil {
		return oauthErr
	}
	if rawToken == "" {
		return nil
	}
	_ = s.store.RevokeRefreshToken(ctx, store.HashToken(rawToken), s.now())
	return nil
}

// IsPostLogoutRedirectAllowed reports whether redirectURI is registered on clientID (or configured defaults).
func (s *Service) IsPostLogoutRedirectAllowed(ctx context.Context, clientID, redirectURI string) bool {
	if redirectURI == "" {
		return false
	}
	c, err := s.store.ClientByID(ctx, clientID)
	if err != nil {
		return false
	}
	return slices.Contains(c.PostLogoutRedirectURIs, redirectURI)
}

func (s *Service) verifyClient(ctx context.Context, clientID, clientSecret string) *OAuthError {
	if clientID == "" || clientSecret == "" {
		return &OAuthError{Status: http.StatusUnauthorized, Code: "invalid_client", Description: "client authentication required"}
	}
	client, err := s.store.ClientByID(ctx, clientID)
	if err != nil {
		return &OAuthError{Status: http.StatusUnauthorized, Code: "invalid_client", Description: "unknown client"}
	}
	if subtle.ConstantTimeCompare(client.ClientSecretHash, store.HashToken(clientSecret)) != 1 {
		return &OAuthError{Status: http.StatusUnauthorized, Code: "invalid_client", Description: "invalid client credentials"}
	}
	return nil
}

func (s *Service) signTokens(ctx context.Context, user store.User, clientID, nonce, scope, refreshToken string, now time.Time) (TokenResponse, *OAuthError) {
	signingKey, err := s.store.EnsureSigningKey(ctx, now)
	if err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "signing key unavailable"}
	}
	idClaims := jwt.MapClaims{
		"iss":                s.cfg.IssuerURL,
		"sub":                user.ID.String(),
		"aud":                clientID,
		"azp":                clientID,
		"iat":                now.Unix(),
		"exp":                now.Add(s.cfg.AccessTTL).Unix(),
		"preferred_username": user.Username,
		"name":               user.DisplayName,
		"groups":             slices.Clone(user.Groups),
		"roles":              slices.Clone(user.Roles),
	}
	if user.Email != "" {
		idClaims["email"] = user.Email
	}
	if nonce != "" {
		idClaims["nonce"] = nonce
	}
	idJwt := jwt.NewWithClaims(jwt.SigningMethodRS256, idClaims)
	idJwt.Header["kid"] = signingKey.Kid
	idSigned, err := idJwt.SignedString(signingKey.PrivateKey)
	if err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "sign id_token failed"}
	}

	atClaims := jwt.MapClaims{
		"iss":       s.cfg.IssuerURL,
		"sub":       user.ID.String(),
		"aud":       clientID,
		"token_use": "access",
		"scope":     scope,
		"iat":       now.Unix(),
		"exp":       now.Add(s.cfg.AccessTTL).Unix(),
	}
	atJwt := jwt.NewWithClaims(jwt.SigningMethodRS256, atClaims)
	atJwt.Header["kid"] = signingKey.Kid
	atSigned, err := atJwt.SignedString(signingKey.PrivateKey)
	if err != nil {
		return TokenResponse{}, &OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "sign access_token failed"}
	}

	return TokenResponse{
		AccessToken:  atSigned,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.cfg.AccessTTL / time.Second),
		IDToken:      idSigned,
		RefreshToken: refreshToken,
		Scope:        scope,
	}, nil
}

func publicKeyFromJWK(jwk store.PublicJWK) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(jwk.N)
	if err != nil {
		return nil, fmt.Errorf("decode jwk n: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(jwk.E)
	if err != nil {
		return nil, fmt.Errorf("decode jwk e: %w", err)
	}
	e := new(big.Int).SetBytes(eBytes)
	if !e.IsInt64() {
		return nil, errors.New("invalid rsa exponent")
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(e.Int64()),
	}, nil
}

func validChallenge(c string) bool {
	return len(c) >= 43 && len(c) <= 128 && !strings.ContainsAny(c, " +/=\r\n")
}

func validVerifier(v string) bool {
	return len(v) >= 43 && len(v) <= 128 && !strings.ContainsAny(v, "\r\n")
}

func randomToken(byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
