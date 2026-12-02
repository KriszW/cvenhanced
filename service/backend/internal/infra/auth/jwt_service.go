package auth

import (
	"crypto/rsa"
	"errors"
	"fmt"

	"github.com/golang-jwt/jwt/v5"
)

type jwtService struct {
	PublicKey *rsa.PublicKey

	Issuer   string
	Audience string
}

func (s *jwtService) ValidateToken(
	tokenString string,
) (*TokenIdentity, error) {
	claims := &JwtClaims{}

	token, err := jwt.ParseWithClaims(
		tokenString,
		claims,

		func(token *jwt.Token) (any, error) {
			if token.Method != jwt.SigningMethodRS256 {
				return nil, fmt.Errorf(
					"unexpected JWT signing method: %s",
					token.Method.Alg(),
				)
			}

			return s.PublicKey, nil
		},

		jwt.WithIssuer(s.Issuer),
		jwt.WithAudience(s.Audience),
		jwt.WithExpirationRequired(),

		// Restrict accepted algorithms explicitly.
		jwt.WithValidMethods([]string{
			jwt.SigningMethodRS256.Alg(),
		}),
	)

	if err != nil {
		return nil, fmt.Errorf(
			"validate JWT: %w",
			err,
		)
	}

	if !token.Valid {
		return nil, errors.New("invalid JWT")
	}

	return &TokenIdentity{
		Id:        claims.Subject,
		UserName:  claims.UserName,
		Nickname:  claims.Nickname,
		AvatarUrl: claims.AvatarUrl,
		Roles:     claims.Roles,
		SessionId: claims.SessionId,
		ExpiresAt: claims.ExpiresAt.Time,
	}, nil
}
