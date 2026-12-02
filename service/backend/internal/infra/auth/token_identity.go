package auth

import "time"

type TokenIdentity struct {
	Id        string
	UserName  string
	Nickname  string
	AvatarUrl string
	Roles     []string
	// SessionId and ExpiresAt come from a validated token; empty for identities built elsewhere.
	SessionId string
	ExpiresAt time.Time
}

// DisplayName is the name shown to other users: the nickname, else the provider username.
func (identity *TokenIdentity) DisplayName() string {
	if identity.Nickname != "" {
		return identity.Nickname
	}
	return identity.UserName
}
