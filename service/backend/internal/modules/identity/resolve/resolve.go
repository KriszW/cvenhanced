// Package resolve identifies requests while login is off (D-19), as two hooks around the base's
// authentication:
//
//   - BeforeAuthentication: `Authorization: Bearer cve_…` is a personal access token. A valid one
//     makes the request the owner's (from any origin) and the header is removed, because with login
//     off the base refuses every bearer token. A malformed, unknown or revoked one is answered 401
//     ACCESS_TOKEN_INVALID at once. Without a token, a state-changing request (not GET, HEAD,
//     OPTIONS) whose Origin is present and not one of identity.allowedOrigins is answered 403
//     ORIGIN_NOT_ALLOWED; a read from such an origin stays anonymous. Otherwise, in local-owner
//     mode, the request is the owner's.
//   - AfterAuthentication: sets the base's auth state to the owner for such requests, unless the
//     base already signed the request in (login on, a session token), which then wins.
//
// No token, hash or cookie value is ever logged.
package resolve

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
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/zap"
)

// Params are the resolver's dependencies.
type Params struct {
	Store        store.Store
	Owner        domain.Owner
	Config       config.Identity
	AuthBasePath string
	Clock        func() time.Time
	Metrics      metrics.Metrics
	Logger       *zap.Logger
}

// Resolver identifies requests.
type Resolver struct {
	p            Params
	identity     *auth.TokenIdentity
	authBasePath string
}

// New returns the resolver for the owner.
func New(p Params) *Resolver {
	if p.Logger == nil {
		p.Logger = zap.NewNop()
	}
	return &Resolver{
		p:            p,
		identity:     domain.OwnerIdentity(p.Owner),
		authBasePath: strings.TrimSuffix(p.AuthBasePath, "/"),
	}
}

// Hooks returns the two middlewares for access.Chain.
func (r *Resolver) Hooks() access.Hooks {
	return access.Hooks{BeforeAuthentication: r.beforeAuthentication, AfterAuthentication: r.afterAuthentication}
}

// Reasons a request is refused, for logs and the refused-requests metric.
const (
	reasonMalformed   = "token_malformed"
	reasonUnknown     = "token_unknown"
	reasonRevoked     = "token_revoked"
	reasonOrigin      = "origin_not_allowed"
	reasonUnavailable = "token_check_unavailable"
)

type refusal struct{ reason string }

func (e refusal) Error() string { return e.reason }

func (r *Resolver) beforeAuthentication(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		if token, ok := accessToken(req.Header.Get("Authorization")); ok {
			if err := r.checkToken(ctx, token); err != nil {
				r.refuse(w, req, err)
				return
			}
			req = req.Clone(domain.WithAuthMethod(ctx, domain.AuthToken))
			req.Header.Del("Authorization")
			next.ServeHTTP(w, req)
			return
		}
		// Browser POSTs to /api/auth/* (refresh, logout) must carry a matching same-origin Origin header.
		if req.Method == http.MethodPost && r.isAuthRoute(req.URL.Path) {
			if origin := req.Header.Get("Origin"); origin == "" || !r.p.Config.OriginAllowed(origin) {
				r.refuse(w, req, refusal{reasonOrigin})
				return
			}
		}
		if origin := req.Header.Get("Origin"); origin != "" && !r.p.Config.OriginAllowed(origin) {
			if !safeMethod(req.Method) {
				r.refuse(w, req, refusal{reasonOrigin})
				return
			}
			next.ServeHTTP(w, req)
			return
		}
		if r.p.Config.LocalOwner {
			req = req.WithContext(domain.WithAuthMethod(ctx, domain.AuthOwnerMode))
		}
		next.ServeHTTP(w, req)
	})
}

func (r *Resolver) afterAuthentication(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		if method, ok := domain.AuthMethodFrom(ctx); ok && method == domain.AuthToken {
			ctx = auth.NewContext(ctx, auth.AuthState{LoggedIn: true, Identity: r.identity})
			telemetry.SetUserID(ctx, r.identity.Id)
			next.ServeHTTP(w, req.WithContext(ctx))
			return
		}
		if state, ok := auth.FromContext(ctx); ok && state.LoggedIn && state.Identity != nil {
			if r.isAuthRoute(req.URL.Path) {
				next.ServeHTTP(w, req)
				return
			}
			mapped := *state.Identity
			mapped.Id = r.identity.Id
			if mapped.UserName == "" {
				mapped.UserName = r.identity.UserName
			}
			ctx = domain.WithAuthMethod(ctx, domain.AuthSession)
			ctx = auth.NewContext(ctx, auth.AuthState{LoggedIn: true, Identity: &mapped})
			telemetry.SetUserID(ctx, mapped.Id)
			next.ServeHTTP(w, req.WithContext(ctx))
			return
		}
		if _, ok := domain.AuthMethodFrom(ctx); ok {
			ctx = auth.NewContext(ctx, auth.AuthState{LoggedIn: true, Identity: r.identity})
			telemetry.SetUserID(ctx, r.identity.Id)
			req = req.WithContext(ctx)
		}
		next.ServeHTTP(w, req)
	})
}

func (r *Resolver) isAuthRoute(path string) bool {
	return r.authBasePath != "" && strings.HasPrefix(path, r.authBasePath+"/")
}

// checkToken accepts an active token of the owner, found by its hash (never by comparing
// secrets), and records its use at most once a minute.
func (r *Resolver) checkToken(ctx context.Context, plaintext string) error {
	if !domain.WellFormedToken(plaintext) {
		return refusal{reasonMalformed}
	}
	tok, err := r.p.Store.TokenByHash(ctx, domain.HashToken(plaintext))
	switch {
	case errors.Is(err, store.ErrNotFound):
		return refusal{reasonUnknown}
	case err != nil:
		return err
	case !tok.Active() || tok.OwnerID != r.p.Owner.ID:
		return refusal{reasonRevoked}
	}
	now := domain.Now(r.p.Clock)
	if tok.NeedsTouch(now) {
		if err := r.p.Store.TouchToken(ctx, tok.ID, now); err != nil {
			logging.FromContext(ctx, r.p.Logger).Warn("token use not recorded", zap.String("token_id", tok.ID.String()), zap.Error(err))
		}
	}
	return nil
}

func (r *Resolver) refuse(w http.ResponseWriter, req *http.Request, err error) {
	ctx := req.Context()
	var ref refusal
	if !errors.As(err, &ref) {
		r.p.Metrics.RequestsRefused.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reasonUnavailable)))
		telemetry.SetError(ctx, err)
		httpx.WriteError(w, req, apierrors.Unavailable.Err().Problem())
		return
	}
	r.p.Metrics.RequestsRefused.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", ref.reason)))
	logging.FromContext(ctx, r.p.Logger).Warn("request refused", zap.String("reason", ref.reason),
		zap.String("method", req.Method), zap.String("path", req.URL.Path))
	if ref.reason == reasonOrigin {
		httpx.WriteError(w, req, apierrors.OriginNotAllowed.Err().Problem())
		return
	}
	httpx.WriteError(w, req, apierrors.AccessTokenInvalid.Err().Problem())
}

// accessToken returns the bearer token when it is a personal access token (TokenPrefix); other
// Authorization headers are left to the base.
func accessToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(strings.TrimSpace(header), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, strings.HasPrefix(token, domain.TokenPrefix)
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}
