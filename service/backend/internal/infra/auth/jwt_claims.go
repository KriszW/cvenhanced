package auth

import "github.com/golang-jwt/jwt/v5"

type JwtClaims struct {
	jwt.RegisteredClaims

	Roles     []string `json:"roles,omitempty"`
	AvatarUrl string   `json:"avatarUrl,omitempty"`
	Nickname  string   `json:"nickname,omitempty"`
	UserName  string   `json:"userName,omitempty"`
	Id        string   `json:"id,omitempty"`
	// SessionId is the server-side session (account_session.id) the token was issued for.
	SessionId string `json:"sid,omitempty"`
}
