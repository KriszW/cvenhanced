package middlewares

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/zap"
)

var errSessionEnded = errors.New("session ended")

const BEARER string = "Bearer"
const AUTH_HEADER_KEY string = "Authorization"

// sessionCheckTimeout bounds the per-request session lookup.
const sessionCheckTimeout = time.Second

// NewAuthenticationMiddleware reads the JWT from the Authorization header (API clients) or, when
// there is no header, from the session cookie (browsers; the cookie is HttpOnly so scripts can't
// read it). An invalid header is rejected; an invalid or expired cookie means anonymous, so a
// stale cookie never blocks logging in again.
//
// A token with a valid signature is then checked against its session row, so a revoked session
// stops working at once and the stored roles apply. If that check can't run the
// request fails closed with 503, which the frontend doesn't take for a logout.
//
// Without login (auth.LoginConfigured false: no JWT public key) every request is anonymous: the
// cookie is not read, a bearer token is answered 401 invalid_token. A nil sessions fails closed.
func NewAuthenticationMiddleware(
	logger *zap.Logger,
	tokenService auth.JwtService,
	sessions auth.SessionChecker,
	sessionCookie string,
) func(http.Handler) http.Handler {
	meter := otel.Meter("github.com/KriszW/cvenhanced/service/backend/internal/infra/auth")
	revoked, _ := meter.Int64Counter(telemetry.MetricName("auth_revoked_token_requests"),
		metric.WithDescription("Requests with a valid token whose session has ended"))
	failures, _ := meter.Int64Counter(telemetry.MetricName("auth_session_check_failures"),
		metric.WithDescription("Requests refused because the session check could not run"))

	// check returns the identity with its current roles, nil when the session has ended.
	loginOn := auth.LoginConfigured(tokenService)
	if !loginOn {
		sessionCookie = ""
	}
	check := func(r *http.Request, identity *auth.TokenIdentity) (*auth.TokenIdentity, error) {
		if identity.SessionId == "" || sessions == nil {
			revoked.Add(r.Context(), 1)
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(r.Context(), sessionCheckTimeout)
		defer cancel()
		roles, active, err := sessions.ActiveRoles(ctx, identity.SessionId, identity.Id)
		if err != nil {
			failures.Add(r.Context(), 1)
			return nil, err
		}
		if !active {
			revoked.Add(r.Context(), 1)
			return nil, nil
		}
		current := *identity
		current.Roles = roles
		return &current, nil
	}
	unavailable := func(w http.ResponseWriter, r *http.Request, err error) {
		logging.FromContext(r.Context(), logger).Error("session check failed", zap.Error(err))
		httpx.WriteError(w, r, httpx.Problem{Status: http.StatusServiceUnavailable, Reason: httpx.ReasonSessionCheckUnavailable, Message: "The session could not be checked, try again later"})
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			header := r.Header.Get(AUTH_HEADER_KEY)

			if header == "" {
				state := auth.AuthState{LoggedIn: false, Identity: nil}

				identity, err := identityFromCookie(r, sessionCookie, tokenService)
				if identity != nil {
					identity, err = check(r, identity)
					if err != nil {
						unavailable(w, r, err)
						return
					}
					if identity == nil {
						err = errSessionEnded
					}
				}
				if identity != nil {
					state = auth.AuthState{LoggedIn: true, Identity: identity}
					telemetry.SetUserID(r.Context(), identity.Id)
				} else if err != nil {
					// Still anonymous, but say why: otherwise a broken login is invisible. Never logs the token.
					logger.Warn("session cookie rejected", zap.String("cookie", sessionCookie), zap.String("reason", err.Error()))
				}

				next.ServeHTTP(
					w,
					r.WithContext(auth.NewContext(r.Context(), state)),
				)

				return
			}

			tokenString, ok := getBearerToken(header)
			if !ok {
				httpx.WriteError(w, r, httpx.Problem{Status: http.StatusUnauthorized, Reason: httpx.ReasonInvalidAuthorizationHeader, Message: "Invalid Authorization header"})
				return
			}

			tokenIdentity, err := tokenService.ValidateToken(tokenString)
			if err != nil {
				httpx.WriteError(w, r, httpx.Problem{Status: http.StatusUnauthorized, Reason: httpx.ReasonInvalidToken, Message: "Invalid token"})
				return
			}
			tokenIdentity, err = check(r, tokenIdentity)
			if err != nil {
				unavailable(w, r, err)
				return
			}
			if tokenIdentity == nil {
				httpx.WriteError(w, r, httpx.Problem{Status: http.StatusUnauthorized, Reason: httpx.ReasonSessionEnded, Message: "Invalid token"})
				return
			}
			telemetry.SetUserID(r.Context(), tokenIdentity.Id)

			ctx := auth.NewContext(
				r.Context(),
				auth.AuthState{
					LoggedIn: true,
					Identity: tokenIdentity,
				})

			next.ServeHTTP(
				w,
				r.WithContext(ctx),
			)
		})
	}
}

// identityFromCookie returns the identity in a valid session cookie; (nil, nil) when there is no
// cookie, and (nil, err) when the cookie is there but its token is rejected.
func identityFromCookie(r *http.Request, name string, tokenService auth.JwtService) (*auth.TokenIdentity, error) {
	if name == "" {
		return nil, nil
	}
	cookie, err := r.Cookie(name)
	if err != nil || cookie.Value == "" {
		return nil, nil //nolint:nilerr // missing cookie means anonymous request
	}
	return tokenService.ValidateToken(cookie.Value)
}

func getBearerToken(
	header string,
) (string, bool) {
	scheme, token, found := strings.Cut(
		strings.TrimSpace(header),
		" ",
	)

	if !found {
		return "", false
	}

	if !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}

	token = strings.TrimSpace(token)

	if token == "" {
		return "", false
	}

	return token, true
}
