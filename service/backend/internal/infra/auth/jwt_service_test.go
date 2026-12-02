package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/golang-jwt/jwt/v5"
)

func newKeyPair(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return key, string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func sign(t *testing.T, key *rsa.PrivateKey, claims JwtClaims) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func validClaims() JwtClaims {
	now := time.Now()
	return JwtClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: "123", Issuer: "myservice", Audience: jwt.ClaimStrings{"myservice"},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute)),
		},
		Id: "123", UserName: "krisz", Nickname: "Nick", AvatarUrl: "https://cdn/a", Roles: []string{"Member", "Trader"},
		SessionId: "session-1",
	}
}

func TestValidateTokenMapsEveryClaim(t *testing.T) {
	key, public := newKeyPair(t)
	service, err := NewJwtService(&configuration.JwtConfig{PublicKey: public, Issuer: "myservice", Audience: "myservice"})
	if err != nil {
		t.Fatal(err)
	}

	identity, err := service.ValidateToken(sign(t, key, validClaims()))
	if err != nil {
		t.Fatal(err)
	}
	want := TokenIdentity{Id: "123", UserName: "krisz", Nickname: "Nick", AvatarUrl: "https://cdn/a", Roles: []string{"Member", "Trader"}}
	if identity.Id != want.Id || identity.UserName != want.UserName || identity.Nickname != want.Nickname ||
		identity.AvatarUrl != want.AvatarUrl || len(identity.Roles) != 2 || identity.SessionId != "session-1" || identity.ExpiresAt.IsZero() {
		t.Errorf("identity = %+v, want %+v", *identity, want)
	}
}

func TestValidateTokenRejects(t *testing.T) {
	key, public := newKeyPair(t)
	otherKey, _ := newKeyPair(t)
	service, err := NewJwtService(&configuration.JwtConfig{PublicKey: public, Issuer: "myservice", Audience: "myservice"})
	if err != nil {
		t.Fatal(err)
	}

	expired := validClaims()
	expired.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))
	wrongAudience := validClaims()
	wrongAudience.Audience = jwt.ClaimStrings{"someone-else"}
	noExpiry := validClaims()
	noExpiry.ExpiresAt = nil

	for name, token := range map[string]string{
		"expired":        sign(t, key, expired),
		"wrong audience": sign(t, key, wrongAudience),
		"no expiry":      sign(t, key, noExpiry),
		"other key":      sign(t, otherKey, validClaims()),
		"garbage":        "not.a.jwt",
	} {
		if _, err := service.ValidateToken(token); err == nil {
			t.Errorf("%s: token accepted", name)
		}
	}
}

func TestNewJwtServiceRejectsInvalidKey(t *testing.T) {
	if _, err := NewJwtService(&configuration.JwtConfig{PublicKey: "not a key"}); err == nil {
		t.Error("expected an error")
	}
}

func TestNoPublicKeyMeansNoLogin(t *testing.T) {
	svc, err := NewJwtService(&configuration.JwtConfig{PublicKey: "  \n", Issuer: "svc", Audience: "svc"})
	if err != nil {
		t.Fatal(err)
	}
	if LoginConfigured(svc) {
		t.Error("LoginConfigured without a key")
	}
	if id, err := svc.ValidateToken("anything"); id != nil || !errors.Is(err, ErrLoginNotConfigured) {
		t.Errorf("ValidateToken = %v, %v", id, err)
	}
}
