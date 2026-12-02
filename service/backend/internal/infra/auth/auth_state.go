package auth

import "context"

type AuthState struct {
	LoggedIn bool
	Identity *TokenIdentity
}

type contextKey string

const contextAuthStateKey contextKey = "AuthState"

func NewContext(ctx context.Context, authState AuthState) context.Context {
	return context.WithValue(ctx, contextAuthStateKey, authState)
}

func FromContext(ctx context.Context) (AuthState, bool) {
	authState, ok := ctx.Value(contextAuthStateKey).(AuthState)
	return authState, ok
}

// Current returns the logged-in identity of ctx, or nil when anonymous.
func Current(ctx context.Context) *TokenIdentity {
	state, ok := FromContext(ctx)
	if !ok || !state.LoggedIn {
		return nil
	}
	return state.Identity
}
