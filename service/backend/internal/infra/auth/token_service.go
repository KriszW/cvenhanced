package auth

import (
	"errors"
	"fmt"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/golang-jwt/jwt/v5"
)

type JwtService interface {
	ValidateToken(
		token string,
	) (*TokenIdentity, error)
}

// ErrLoginNotConfigured is what every token gets when the service has no JWT public key.
var ErrLoginNotConfigured = errors.New("login is not configured")

// NewJwtService validates RS256 tokens with the configured public key. Without a key (login not
// configured) it returns a service that rejects every token, so every request is anonymous.
func NewJwtService(jwtConfig *configuration.JwtConfig) (JwtService, error) {
	if strings.TrimSpace(jwtConfig.PublicKey) == "" {
		return noLogin{}, nil
	}
	publicKey, err := jwt.ParseRSAPublicKeyFromPEM([]byte(jwtConfig.PublicKey))
	if err != nil {
		return nil, fmt.Errorf("JWT public key is not a valid PEM: %w", err)
	}

	return &jwtService{
		PublicKey: publicKey,

		Issuer:   jwtConfig.Issuer,
		Audience: jwtConfig.Audience,
	}, nil
}

type noLogin struct{}

func (noLogin) ValidateToken(string) (*TokenIdentity, error) { return nil, ErrLoginNotConfigured }

// LoginConfigured reports whether s can accept any token: false for the service NewJwtService
// returns without a public key.
func LoginConfigured(s JwtService) bool {
	_, off := s.(noLogin)
	return s != nil && !off
}
