package auth

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/myerrors"
)

type TokenProvider struct {
}

func NewTokenProvider() *TokenProvider {
	return &TokenProvider{}
}

func (tokenProvider *TokenProvider) ReadIdentity(ctx context.Context) (*TokenIdentity, error) {
	authState, ok := FromContext(ctx)
	if !ok {
		return nil, myerrors.NewUserNotLoggedIn()
	}

	if !authState.LoggedIn {
		return nil, myerrors.NewUserNotLoggedIn()
	}

	return authState.Identity, nil
}

func (tokenprovider *TokenProvider) UserIdString(ctx context.Context) string {
	if identity, err := tokenprovider.ReadIdentity(ctx); err == nil {
		return identity.Id
	} else {
		return ""
	}
}
