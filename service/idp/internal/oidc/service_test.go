package oidc

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/idp/internal/config"
	"github.com/KriszW/cvenhanced/service/idp/internal/store"
	"github.com/google/uuid"
)

func setupService(t *testing.T) (*Service, *store.MemoryStore, store.User) {
	t.Helper()
	st := store.NewMemoryStore()
	now := time.Now().UTC()
	cfg := config.Config{
		Port:                   8081,
		BasePath:               "/idp",
		IssuerURL:              "http://localhost:8480/idp",
		ClientID:               "cvenhanced",
		ClientSecret:           "super-secret",
		RedirectURIs:           []string{"http://localhost:8480/api/auth/callback"},
		PostLogoutRedirectURIs: []string{"http://localhost:8480/"},
		DefaultGroup:           "cvenhanced-member",
		DefaultRole:            "owner",
		SessionTTL:             24 * time.Hour,
		CodeTTL:                5 * time.Minute,
		AccessTTL:              5 * time.Minute,
		RefreshTTL:             24 * time.Hour,
	}
	ctx := context.Background()
	if err := st.UpsertClient(ctx, store.Client{
		ClientID:               cfg.ClientID,
		ClientSecretHash:       store.HashToken(cfg.ClientSecret),
		RedirectURIs:           cfg.RedirectURIs,
		PostLogoutRedirectURIs: cfg.PostLogoutRedirectURIs,
	}, now); err != nil {
		t.Fatal(err)
	}
	u := store.User{
		ID: uuid.Must(uuid.NewV7()), Username: "alice", DisplayName: "Alice",
		Email: "alice@example.com", PasswordHash: "hash",
		Groups: []string{"cvenhanced-member"}, Roles: []string{"owner"},
		IsAdmin: true, CreatedAt: now, UpdatedAt: now,
	}
	if _, err := st.CreateInitialAdmin(ctx, u); err != nil {
		t.Fatal(err)
	}
	return New(cfg, st, func() time.Time { return now }), st, u
}

func pkcePair(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestOIDCAuthorizationCodePKCEAndRefreshFlow(t *testing.T) {
	svc, st, u := setupService(t)
	ctx := context.Background()
	verifier := "a-very-long-pkce-code-verifier-of-at-least-43-characters"

	// Invalid redirect URI must not become a redirect target.
	_, err := svc.ValidateAuthorizeRequest(ctx, AuthRequestParams{
		ClientID: "cvenhanced", RedirectURI: "https://evil.example/cb",
		ResponseType: "code", Scope: "openid profile",
		CodeChallenge: pkcePair(verifier), CodeChallengeMethod: "S256",
	})
	if err == nil || err.RedirectURI != "" {
		t.Fatalf("unexpected error for unknown redirect_uri: %+v", err)
	}

	req, err := svc.ValidateAuthorizeRequest(ctx, AuthRequestParams{
		ClientID: "cvenhanced", RedirectURI: "http://localhost:8480/api/auth/callback",
		ResponseType: "code", Scope: "openid profile", State: "st-1", Nonce: "nn-1",
		CodeChallenge: pkcePair(verifier), CodeChallengeMethod: "S256",
	})
	if err != nil {
		t.Fatalf("ValidateAuthorizeRequest: %+v", err)
	}

	code, issueErr := svc.IssueAuthorizationCode(ctx, u, req)
	if issueErr != nil {
		t.Fatal(issueErr)
	}

	// Wrong verifier rejected.
	if _, exErr := svc.ExchangeAuthorizationCode(ctx, "cvenhanced", "super-secret", code, req.RedirectURI, "wrong-verifier-of-at-least-43-characters-long"); exErr == nil {
		t.Fatal("expected PKCE mismatch failure")
	}
	// Code already consumed on failed exchange or make a fresh one and test happy path:
	code2, issueErr := svc.IssueAuthorizationCode(ctx, u, req)
	if issueErr != nil {
		t.Fatal(issueErr)
	}
	toks, exErr := svc.ExchangeAuthorizationCode(ctx, "cvenhanced", "super-secret", code2, req.RedirectURI, verifier)
	if exErr != nil {
		t.Fatalf("ExchangeAuthorizationCode: %+v", exErr)
	}
	if toks.IDToken == "" || toks.AccessToken == "" || toks.RefreshToken == "" {
		t.Fatalf("incomplete token response: %+v", toks)
	}

	// Code replay rejected cleanly.
	if _, exErr := svc.ExchangeAuthorizationCode(ctx, "cvenhanced", "super-secret", code2, req.RedirectURI, verifier); exErr == nil {
		t.Fatal("expected replayed auth code failure")
	}

	// Re-mint after replay-detection revocation for refresh & userinfo checks.
	code3, _ := svc.IssueAuthorizationCode(ctx, u, req)
	toks, exErr = svc.ExchangeAuthorizationCode(ctx, "cvenhanced", "super-secret", code3, req.RedirectURI, verifier)
	if exErr != nil {
		t.Fatal(exErr)
	}

	info, uiErr := svc.UserInfo(ctx, toks.AccessToken)
	if uiErr != nil {
		t.Fatalf("UserInfo: %+v", uiErr)
	}
	if info["preferred_username"] != "alice" {
		t.Fatalf("userinfo preferred_username = %v", info["preferred_username"])
	}

	refreshed, rErr := svc.RefreshTokenGrant(ctx, "cvenhanced", "super-secret", toks.RefreshToken)
	if rErr != nil {
		t.Fatalf("RefreshTokenGrant: %+v", rErr)
	}
	if refreshed.RefreshToken == "" || refreshed.RefreshToken == toks.RefreshToken {
		t.Fatal("refresh token did not rotate")
	}

	// Disabled user loses userinfo and refresh capability immediately.
	if err := st.SetUserDisabled(ctx, u.ID, true, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, uiErr := svc.UserInfo(ctx, refreshed.AccessToken); uiErr == nil {
		t.Fatal("disabled user should fail userinfo")
	}
	if _, rErr := svc.RefreshTokenGrant(ctx, "cvenhanced", "super-secret", refreshed.RefreshToken); rErr == nil {
		t.Fatal("disabled user should fail refresh")
	}
}
