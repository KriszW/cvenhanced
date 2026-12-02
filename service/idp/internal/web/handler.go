// Package web exposes the OIDC protocol HTTP endpoints and HTML sign-in / setup / account UI.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/idp/internal/config"
	"github.com/KriszW/cvenhanced/service/idp/internal/oidc"
	"github.com/KriszW/cvenhanced/service/idp/internal/password"
	"github.com/KriszW/cvenhanced/service/idp/internal/store"
	"github.com/google/uuid"
)

const (
	sessionCookieName = "idp_session"
	csrfCookieName    = "idp_csrf"
	maxFailures       = 10
	failureWindow     = 15 * time.Minute
	maxRateBuckets    = 4096
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,63}$`)

// Handler serves the IdP HTTP API and HTML forms cleanly with zero inline JS.
type Handler struct {
	cfg     config.Config
	store   store.Store
	oidc    *oidc.Service
	logger  *slog.Logger
	now     func() time.Time
	limiter *rateLimiter
}

// New constructs a Handler wired to cfg, st, and oidcSvc.
func New(cfg config.Config, st store.Store, oidcSvc *oidc.Service, logger *slog.Logger, now func() time.Time) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Handler{
		cfg:     cfg,
		store:   st,
		oidc:    oidcSvc,
		logger:  logger,
		now:     now,
		limiter: newRateLimiter(),
	}
}

// Routes builds the HTTP handler covering root operational probes and all OIDC/UI paths.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /readyz", h.readyz)
	if h.cfg.BasePath != "" {
		mux.HandleFunc("GET "+h.path("/healthz"), h.healthz)
		mux.HandleFunc("GET "+h.path("/readyz"), h.readyz)
	}

	mux.HandleFunc("GET "+h.path("/.well-known/openid-configuration"), h.discovery)
	mux.HandleFunc("GET "+h.path("/jwks.json"), h.jwks)
	mux.HandleFunc("POST "+h.path("/token"), h.token)
	mux.HandleFunc("GET "+h.path("/userinfo"), h.userinfo)
	mux.HandleFunc("POST "+h.path("/userinfo"), h.userinfo)
	mux.HandleFunc("POST "+h.path("/revoke"), h.revoke)

	mux.HandleFunc("GET "+h.path("/"), h.home)
	mux.HandleFunc("GET "+h.path("/authorize"), h.authorizeGet)
	mux.HandleFunc("GET "+h.path("/setup"), h.setupGet)
	mux.HandleFunc("POST "+h.path("/setup"), h.setupPost)
	mux.HandleFunc("GET "+h.path("/login"), h.loginGet)
	mux.HandleFunc("POST "+h.path("/login"), h.loginPost)
	mux.HandleFunc("GET "+h.path("/logout"), h.logoutGet)
	mux.HandleFunc("POST "+h.path("/logout"), h.logoutPost)
	mux.HandleFunc("GET "+h.path("/account"), h.accountGet)
	mux.HandleFunc("POST "+h.path("/account/password"), h.accountPasswordPost)
	mux.HandleFunc("POST "+h.path("/account/users"), h.accountCreateUserPost)
	mux.HandleFunc("POST "+h.path("/account/users/{id}/status"), h.accountUserStatusPost)
	return h.withSecurityHeaders(mux)
}

func (h *Handler) path(suffix string) string {
	if h.cfg.BasePath == "" {
		return suffix
	}
	if suffix == "/" {
		return h.cfg.BasePath + "/"
	}
	return h.cfg.BasePath + suffix
}

func (h *Handler) cookiePath() string {
	if h.cfg.BasePath == "" {
		return "/"
	}
	return h.cfg.BasePath
}

func (h *Handler) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func (h *Handler) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := h.store.Ping(ctx); err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("database unavailable\n"))
		return
	}
	h.healthz(w, r)
}

func (h *Handler) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.oidc.Discovery())
}

func (h *Handler) jwks(w http.ResponseWriter, r *http.Request) {
	doc, err := h.oidc.JWKS(r.Context())
	if err != nil {
		h.logger.Error("load jwks failed", "err", err)
		writeOAuthError(w, &oidc.OAuthError{Status: http.StatusInternalServerError, Code: "server_error", Description: "keys unavailable"})
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, http.StatusOK, doc)
}

func (h *Handler) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, &oidc.OAuthError{Status: http.StatusBadRequest, Code: "invalid_request", Description: "malformed form body"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	clientID, clientSecret := extractClientCredentials(r)
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		resp, oauthErr := h.oidc.ExchangeAuthorizationCode(
			r.Context(),
			clientID,
			clientSecret,
			r.PostForm.Get("code"),
			r.PostForm.Get("redirect_uri"),
			r.PostForm.Get("code_verifier"),
		)
		if oauthErr != nil {
			writeOAuthError(w, oauthErr)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	case "refresh_token":
		resp, oauthErr := h.oidc.RefreshTokenGrant(r.Context(), clientID, clientSecret, r.PostForm.Get("refresh_token"))
		if oauthErr != nil {
			writeOAuthError(w, oauthErr)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	default:
		writeOAuthError(w, &oidc.OAuthError{Status: http.StatusBadRequest, Code: "unsupported_grant_type", Description: "unsupported grant_type"})
	}
}

func (h *Handler) userinfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token, ok := bearerToken(r)
	if !ok {
		writeOAuthError(w, &oidc.OAuthError{Status: http.StatusUnauthorized, Code: "invalid_token", Description: "missing bearer token"})
		return
	}
	claims, oauthErr := h.oidc.UserInfo(r.Context(), token)
	if oauthErr != nil {
		writeOAuthError(w, oauthErr)
		return
	}
	writeJSON(w, http.StatusOK, claims)
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, &oidc.OAuthError{Status: http.StatusBadRequest, Code: "invalid_request", Description: "malformed form body"})
		return
	}
	clientID, clientSecret := extractClientCredentials(r)
	if oauthErr := h.oidc.Revoke(r.Context(), clientID, clientSecret, r.PostForm.Get("token")); oauthErr != nil {
		writeOAuthError(w, oauthErr)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) home(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.currentUser(r); ok {
		http.Redirect(w, r, h.path("/account"), http.StatusSeeOther)
		return
	}
	count, err := h.store.UserCount(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, "Database error", "Unable to inspect accounts.")
		return
	}
	if count == 0 {
		http.Redirect(w, r, h.path("/setup"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, h.path("/login"), http.StatusSeeOther)
}

func (h *Handler) authorizeGet(w http.ResponseWriter, r *http.Request) {
	params := queryAuthParams(r)
	validated, oauthErr := h.oidc.ValidateAuthorizeRequest(r.Context(), params)
	if oauthErr != nil {
		if oauthErr.RedirectURI != "" {
			redirectOAuthError(w, r, oauthErr)
			return
		}
		h.renderError(w, oauthErr.Status, "Authorization request rejected", oauthErr.Description)
		return
	}

	count, err := h.store.UserCount(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, "Database error", "Unable to inspect accounts.")
		return
	}
	authFields := formFieldsFromParams(params)
	if count == 0 {
		csrf := h.ensureCSRF(w, r)
		h.render(w, http.StatusOK, "setup", pageData{
			BasePath:  h.cfg.BasePath,
			Title:     "Create administrator account",
			Subtitle:  "First-time setup: choose the administrator credentials to unlock CVEnhanced.",
			CSRFToken: csrf,
			Authorize: authFields,
		})
		return
	}

	if !validated.PromptLogin {
		if user, ok := h.currentUser(r); ok {
			h.completeAuthorization(w, r, user, validated)
			return
		}
	}

	csrf := h.ensureCSRF(w, r)
	h.render(w, http.StatusOK, "login", pageData{
		BasePath:  h.cfg.BasePath,
		Title:     "Sign in",
		Subtitle:  "Authenticate to continue to CVEnhanced.",
		CSRFToken: csrf,
		Authorize: authFields,
	})
}

func (h *Handler) setupGet(w http.ResponseWriter, r *http.Request) {
	count, err := h.store.UserCount(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, "Database error", "Unable to check initial setup state.")
		return
	}
	if count > 0 {
		http.Redirect(w, r, h.path("/login"), http.StatusSeeOther)
		return
	}
	csrf := h.ensureCSRF(w, r)
	h.render(w, http.StatusOK, "setup", pageData{
		BasePath:  h.cfg.BasePath,
		Title:     "Create administrator account",
		Subtitle:  "Set up your local administrator account for CVEnhanced.",
		CSRFToken: csrf,
	})
}

func (h *Handler) setupPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		h.renderError(w, http.StatusBadRequest, "Invalid form", "Malformed request body.")
		return
	}
	authFields := formFieldsFromPost(r)
	if !h.verifyCSRF(r) {
		csrf := h.ensureCSRF(w, r)
		h.render(w, http.StatusForbidden, "setup", pageData{
			BasePath: h.cfg.BasePath, Title: "Create administrator account",
			Subtitle: "Set up your local administrator account for CVEnhanced.",
			Error:    "Session verification failed. Please submit the form again.", CSRFToken: csrf, Authorize: authFields,
		})
		return
	}

	username := strings.TrimSpace(r.PostForm.Get("username"))
	displayName := strings.TrimSpace(r.PostForm.Get("display_name"))
	email := strings.TrimSpace(r.PostForm.Get("email"))
	pw := r.PostForm.Get("password")
	confirm := r.PostForm.Get("confirm_password")

	renderInvalid := func(msg string, code int) {
		csrf := h.ensureCSRF(w, r)
		h.render(w, code, "setup", pageData{
			BasePath: h.cfg.BasePath, Title: "Create administrator account",
			Subtitle: "First-time setup: choose the administrator credentials to unlock CVEnhanced.",
			Error:    msg, CSRFToken: csrf, Authorize: authFields,
		})
	}

	if msg := validateAccountInputs(username, displayName, email, pw, confirm); msg != "" {
		renderInvalid(msg, http.StatusBadRequest)
		return
	}

	hash, err := password.Hash(pw)
	if err != nil {
		renderInvalid(err.Error(), http.StatusBadRequest)
		return
	}
	uid, err := uuid.NewV7()
	if err != nil {
		renderInvalid("Unable to generate user id.", http.StatusInternalServerError)
		return
	}
	now := h.now()
	user, err := h.store.CreateInitialAdmin(r.Context(), store.User{
		ID:           uid,
		Username:     username,
		DisplayName:  displayName,
		Email:        email,
		PasswordHash: hash,
		Groups:       []string{h.cfg.DefaultGroup},
		Roles:        []string{h.cfg.DefaultRole},
		IsAdmin:      true,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if errors.Is(err, store.ErrAdminExists) {
		csrf := h.ensureCSRF(w, r)
		h.render(w, http.StatusConflict, "login", pageData{
			BasePath: h.cfg.BasePath, Title: "Sign in",
			Subtitle: "Initial administrator already exists. Please sign in.",
			Error:    "Initial setup has already been completed.", CSRFToken: csrf, Authorize: authFields,
		})
		return
	}
	if err != nil {
		h.logger.Error("create initial admin failed", "err", err)
		renderInvalid("Unable to save administrator account.", http.StatusInternalServerError)
		return
	}

	if err := h.startBrowserSession(w, r, user); err != nil {
		h.renderError(w, http.StatusInternalServerError, "Session error", "Unable to start sign-in session.")
		return
	}
	h.finishPostAuthRedirect(w, r, user, authFields)
}

func (h *Handler) loginGet(w http.ResponseWriter, r *http.Request) {
	count, err := h.store.UserCount(r.Context())
	if err == nil && count == 0 {
		http.Redirect(w, r, h.path("/setup"), http.StatusSeeOther)
		return
	}
	if _, ok := h.currentUser(r); ok {
		http.Redirect(w, r, h.path("/account"), http.StatusSeeOther)
		return
	}
	csrf := h.ensureCSRF(w, r)
	h.render(w, http.StatusOK, "login", pageData{
		BasePath:  h.cfg.BasePath,
		Title:     "Sign in",
		Subtitle:  "Sign in with your CVEnhanced account.",
		CSRFToken: csrf,
	})
}

func (h *Handler) loginPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		h.renderError(w, http.StatusBadRequest, "Invalid form", "Malformed request body.")
		return
	}
	authFields := formFieldsFromPost(r)
	renderFail := func(status int, msg string) {
		csrf := h.ensureCSRF(w, r)
		h.render(w, status, "login", pageData{
			BasePath: h.cfg.BasePath, Title: "Sign in",
			Subtitle: "Authenticate to continue to CVEnhanced.",
			Error:    msg, CSRFToken: csrf, Authorize: authFields,
		})
	}
	if !h.verifyCSRF(r) {
		renderFail(http.StatusForbidden, "Session verification failed. Please try signing in again.")
		return
	}

	username := strings.TrimSpace(r.PostForm.Get("username"))
	pw := r.PostForm.Get("password")
	rateKey := clientIP(r) + "|" + store.NormalizeUsername(username)
	now := h.now()
	if !h.limiter.Allow(rateKey, now) {
		renderFail(http.StatusTooManyRequests, "Too many failed sign-in attempts. Wait a few minutes and try again.")
		return
	}

	user, err := h.store.UserByUsername(r.Context(), username)
	if err != nil {
		h.limiter.RecordFailure(rateKey, now)
		renderFail(http.StatusUnauthorized, "Invalid username or password.")
		return
	}
	if user.Disabled {
		h.limiter.RecordFailure(rateKey, now)
		renderFail(http.StatusForbidden, "This account is disabled.")
		return
	}
	ok, err := password.Verify(pw, user.PasswordHash)
	if err != nil || !ok {
		h.limiter.RecordFailure(rateKey, now)
		renderFail(http.StatusUnauthorized, "Invalid username or password.")
		return
	}
	h.limiter.Reset(rateKey)

	if err := h.startBrowserSession(w, r, user); err != nil {
		h.renderError(w, http.StatusInternalServerError, "Session error", "Unable to create session.")
		return
	}
	h.finishPostAuthRedirect(w, r, user, authFields)
}

func (h *Handler) logoutGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clientID := q.Get("client_id")
	postLogout := q.Get("post_logout_redirect_uri")
	if clientID != "" && postLogout != "" && h.oidc.IsPostLogoutRedirectAllowed(r.Context(), clientID, postLogout) {
		h.endBrowserSession(w, r)
		http.Redirect(w, r, postLogout, http.StatusSeeOther) // #nosec G710 -- exact-matched against registered client post_logout_redirect_uris
		return
	}
	csrf := h.ensureCSRF(w, r)
	back := ""
	if h.oidc.IsPostLogoutRedirectAllowed(r.Context(), h.cfg.ClientID, postLogout) {
		back = postLogout
	}
	h.render(w, http.StatusOK, "logout", pageData{
		BasePath:     h.cfg.BasePath,
		Title:        "Sign out",
		Subtitle:     "Confirm you want to sign out of your identity session.",
		CSRFToken:    csrf,
		RedirectBack: back,
	})
}

func (h *Handler) logoutPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		h.renderError(w, http.StatusBadRequest, "Invalid request", "Malformed request body.")
		return
	}
	if !h.verifyCSRF(r) {
		h.renderError(w, http.StatusForbidden, "Forbidden", "Invalid CSRF token.")
		return
	}
	h.endBrowserSession(w, r)
	postLogout := r.PostForm.Get("post_logout_redirect_uri")
	if postLogout != "" && h.oidc.IsPostLogoutRedirectAllowed(r.Context(), h.cfg.ClientID, postLogout) {
		http.Redirect(w, r, postLogout, http.StatusSeeOther) // #nosec G710 -- exact-matched against registered client post_logout_redirect_uris
		return
	}
	h.render(w, http.StatusOK, "logout", pageData{
		BasePath: h.cfg.BasePath,
		Title:    "Signed out",
		Subtitle: "You have signed out of CVEnhanced Identity.",
	})
}

func (h *Handler) accountGet(w http.ResponseWriter, r *http.Request) {
	user, ok := h.currentUser(r)
	if !ok {
		http.Redirect(w, r, h.path("/login"), http.StatusSeeOther)
		return
	}
	h.renderAccount(w, r, user, http.StatusOK, "", "")
}

func (h *Handler) accountPasswordPost(w http.ResponseWriter, r *http.Request) {
	user, ok := h.currentUser(r)
	if !ok {
		http.Redirect(w, r, h.path("/login"), http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		h.renderAccount(w, r, user, http.StatusBadRequest, "Malformed form body.", "")
		return
	}
	if !h.verifyCSRF(r) {
		h.renderAccount(w, r, user, http.StatusForbidden, "Session verification failed. Please submit again.", "")
		return
	}
	cur := r.PostForm.Get("current_password")
	nextPw := r.PostForm.Get("new_password")
	confPw := r.PostForm.Get("confirm_password")

	matched, err := password.Verify(cur, user.PasswordHash)
	if err != nil || !matched {
		h.renderAccount(w, r, user, http.StatusBadRequest, "Current password is incorrect.", "")
		return
	}
	if nextPw != confPw {
		h.renderAccount(w, r, user, http.StatusBadRequest, "New passwords do not match.", "")
		return
	}
	hash, err := password.Hash(nextPw)
	if err != nil {
		h.renderAccount(w, r, user, http.StatusBadRequest, err.Error(), "")
		return
	}
	now := h.now()
	if err := h.store.UpdatePassword(r.Context(), user.ID, hash, now); err != nil {
		h.renderAccount(w, r, user, http.StatusInternalServerError, "Failed to update password.", "")
		return
	}
	_ = h.store.RevokeUserSessions(r.Context(), user.ID, now)
	_ = h.store.RevokeUserRefreshTokens(r.Context(), user.ID, now)
	if err := h.startBrowserSession(w, r, user); err != nil {
		h.renderError(w, http.StatusInternalServerError, "Session error", "Password updated, please sign in again.")
		return
	}
	h.renderAccount(w, r, user, http.StatusOK, "", "Password updated and prior sessions revoked.")
}

func (h *Handler) accountCreateUserPost(w http.ResponseWriter, r *http.Request) {
	admin, ok := h.currentUser(r)
	if !ok {
		http.Redirect(w, r, h.path("/login"), http.StatusSeeOther)
		return
	}
	if !admin.IsAdmin {
		h.renderAccount(w, r, admin, http.StatusForbidden, "Only administrators can create users.", "")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		h.renderAccount(w, r, admin, http.StatusBadRequest, "Malformed form body.", "")
		return
	}
	if !h.verifyCSRF(r) {
		h.renderAccount(w, r, admin, http.StatusForbidden, "Session verification failed.", "")
		return
	}

	username := strings.TrimSpace(r.PostForm.Get("username"))
	displayName := strings.TrimSpace(r.PostForm.Get("display_name"))
	email := strings.TrimSpace(r.PostForm.Get("email"))
	pw := r.PostForm.Get("password")
	isAdmin := r.PostForm.Get("is_admin") == "1"

	if msg := validateAccountInputs(username, displayName, email, pw, pw); msg != "" {
		h.renderAccount(w, r, admin, http.StatusBadRequest, msg, "")
		return
	}
	hash, err := password.Hash(pw)
	if err != nil {
		h.renderAccount(w, r, admin, http.StatusBadRequest, err.Error(), "")
		return
	}
	uid, err := uuid.NewV7()
	if err != nil {
		h.renderAccount(w, r, admin, http.StatusInternalServerError, "Unable to generate id.", "")
		return
	}
	now := h.now()
	_, err = h.store.CreateUser(r.Context(), store.User{
		ID:           uid,
		Username:     username,
		DisplayName:  displayName,
		Email:        email,
		PasswordHash: hash,
		Groups:       []string{h.cfg.DefaultGroup},
		Roles:        []string{h.cfg.DefaultRole},
		IsAdmin:      isAdmin,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if errors.Is(err, store.ErrUsernameTaken) {
		h.renderAccount(w, r, admin, http.StatusConflict, "That username is already in use.", "")
		return
	}
	if err != nil {
		h.renderAccount(w, r, admin, http.StatusInternalServerError, "Unable to create user.", "")
		return
	}
	h.renderAccount(w, r, admin, http.StatusOK, "", "Created user "+username+".")
}

func (h *Handler) accountUserStatusPost(w http.ResponseWriter, r *http.Request) {
	admin, ok := h.currentUser(r)
	if !ok {
		http.Redirect(w, r, h.path("/login"), http.StatusSeeOther)
		return
	}
	if !admin.IsAdmin {
		h.renderAccount(w, r, admin, http.StatusForbidden, "Only administrators can manage users.", "")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		h.renderAccount(w, r, admin, http.StatusBadRequest, "Malformed form body.", "")
		return
	}
	if !h.verifyCSRF(r) {
		h.renderAccount(w, r, admin, http.StatusForbidden, "Session verification failed.", "")
		return
	}
	targetID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.renderAccount(w, r, admin, http.StatusBadRequest, "Invalid user ID.", "")
		return
	}
	if targetID == admin.ID {
		h.renderAccount(w, r, admin, http.StatusBadRequest, "You cannot disable your own account.", "")
		return
	}
	disabled := r.PostForm.Get("disabled") == "true"
	now := h.now()
	if err := h.store.SetUserDisabled(r.Context(), targetID, disabled, now); err != nil {
		h.renderAccount(w, r, admin, http.StatusNotFound, "User not found.", "")
		return
	}
	if disabled {
		_ = h.store.RevokeUserSessions(r.Context(), targetID, now)
		_ = h.store.RevokeUserRefreshTokens(r.Context(), targetID, now)
	}
	msg := "User enabled."
	if disabled {
		msg = "User disabled and active sessions revoked."
	}
	h.renderAccount(w, r, admin, http.StatusOK, "", msg)
}

func (h *Handler) renderAccount(w http.ResponseWriter, r *http.Request, user store.User, status int, errMsg, notice string) {
	var rows []userRow
	if user.IsAdmin {
		users, err := h.store.ListUsers(r.Context())
		if err == nil {
			for _, u := range users {
				rows = append(rows, userRow{
					ID:          u.ID.String(),
					Username:    u.Username,
					DisplayName: u.DisplayName,
					Email:       u.Email,
					Groups:      strings.Join(u.Groups, ", "),
					IsAdmin:     u.IsAdmin,
					Disabled:    u.Disabled,
					IsSelf:      u.ID == user.ID,
				})
			}
		}
	}
	appURL := ""
	if len(h.cfg.PostLogoutRedirectURIs) > 0 {
		appURL = h.cfg.PostLogoutRedirectURIs[0]
	}
	csrf := h.ensureCSRF(w, r)
	h.render(w, status, "account", pageData{
		BasePath:  h.cfg.BasePath,
		Title:     user.DisplayName,
		CSRFToken: csrf,
		AppURL:    appURL,
		Error:     errMsg,
		Notice:    notice,
		Account: &accountView{
			Username:    user.Username,
			DisplayName: user.DisplayName,
			Email:       user.Email,
			Groups:      strings.Join(user.Groups, ", "),
			Roles:       strings.Join(user.Roles, ", "),
			IsAdmin:     user.IsAdmin,
			Users:       rows,
		},
	})
}

func (h *Handler) finishPostAuthRedirect(w http.ResponseWriter, r *http.Request, user store.User, authFields authFormFields) {
	if !authFields.HasAuth {
		http.Redirect(w, r, h.path("/account"), http.StatusSeeOther)
		return
	}
	validated, oauthErr := h.oidc.ValidateAuthorizeRequest(r.Context(), authFields.params())
	if oauthErr != nil {
		if oauthErr.RedirectURI != "" {
			redirectOAuthError(w, r, oauthErr)
			return
		}
		h.renderError(w, oauthErr.Status, "Authorization request rejected", oauthErr.Description)
		return
	}
	h.completeAuthorization(w, r, user, validated)
}

func (h *Handler) completeAuthorization(w http.ResponseWriter, r *http.Request, user store.User, validated oidc.ValidatedAuthRequest) {
	code, err := h.oidc.IssueAuthorizationCode(r.Context(), user, validated)
	if err != nil {
		h.logger.Error("issue authorization code failed", "err", err)
		redirectOAuthError(w, r, &oidc.OAuthError{
			RedirectURI: validated.RedirectURI,
			State:       validated.State,
			Code:        "server_error",
			Description: "failed to issue authorization code",
		})
		return
	}
	u, _ := url.Parse(validated.RedirectURI)
	q := u.Query()
	q.Set("code", code)
	if validated.State != "" {
		q.Set("state", validated.State)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

func (h *Handler) startBrowserSession(w http.ResponseWriter, r *http.Request, user store.User) error {
	raw, err := randomCSRFToken()
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	now := h.now()
	if err := h.store.CreateSession(r.Context(), store.Session{
		ID:        id,
		TokenHash: store.HashToken(raw),
		UserID:    user.ID,
		CreatedAt: now,
		ExpiresAt: now.Add(h.cfg.SessionTTL),
	}); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure tracks IssuerURL scheme (HTTPS in prod, HTTP for localhost self-hosting)
		Name:     sessionCookieName,
		Value:    raw,
		Path:     h.cookiePath(),
		MaxAge:   int(h.cfg.SessionTTL / time.Second),
		HttpOnly: true,
		Secure:   h.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (h *Handler) currentUser(r *http.Request) (store.User, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return store.User{}, false
	}
	_, u, err := h.store.SessionByTokenHash(r.Context(), store.HashToken(c.Value), h.now())
	if err != nil {
		return store.User{}, false
	}
	return u, true
}

func (h *Handler) endBrowserSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = h.store.RevokeSessionByTokenHash(r.Context(), store.HashToken(c.Value), h.now())
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure tracks IssuerURL scheme
		Name:     sessionCookieName,
		Value:    "",
		Path:     h.cookiePath(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) ensureCSRF(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(csrfCookieName); err == nil && len(c.Value) >= 32 {
		return c.Value
	}
	tok, err := randomCSRFToken()
	if err != nil {
		return ""
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure tracks IssuerURL scheme
		Name:     csrfCookieName,
		Value:    tok,
		Path:     h.cookiePath(),
		MaxAge:   3600,
		HttpOnly: true,
		Secure:   h.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	return tok
}

func (h *Handler) verifyCSRF(r *http.Request) bool {
	c, err := r.Cookie(csrfCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	submitted := r.PostForm.Get("csrf_token")
	return submitted != "" && subtle.ConstantTimeCompare([]byte(c.Value), []byte(submitted)) == 1
}

func (h *Handler) render(w http.ResponseWriter, status int, name string, data pageData) {
	var buf bytes.Buffer
	if err := pageTemplates.ExecuteTemplate(&buf, name, data); err != nil {
		h.logger.Error("template render failed", "template", name, "err", err)
		http.Error(w, "internal template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (h *Handler) renderError(w http.ResponseWriter, status int, title, msg string) {
	h.render(w, status, "error", pageData{BasePath: h.cfg.BasePath, Title: title, Error: msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeOAuthError(w http.ResponseWriter, err *oidc.OAuthError) {
	writeJSON(w, err.Status, map[string]string{
		"error":             err.Code,
		"error_description": err.Description,
	})
}

func redirectOAuthError(w http.ResponseWriter, r *http.Request, err *oidc.OAuthError) {
	u, parseErr := url.Parse(err.RedirectURI)
	if parseErr != nil {
		http.Error(w, err.Code, http.StatusBadRequest)
		return
	}
	q := u.Query()
	q.Set("error", err.Code)
	if err.Description != "" {
		q.Set("error_description", err.Description)
	}
	if err.State != "" {
		q.Set("state", err.State)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther) // #nosec G710 -- RedirectURI exact-matched registered client redirect_uris in ValidateAuthorizeRequest
}

func extractClientCredentials(r *http.Request) (string, string) {
	if id, secret, ok := r.BasicAuth(); ok {
		// RFC 6749 §2.3.1 URL-escapes client_id and client_secret in HTTP Basic auth.
		if uid, err := url.QueryUnescape(id); err == nil {
			id = uid
		}
		if usec, err := url.QueryUnescape(secret); err == nil {
			secret = usec
		}
		return id, secret
	}
	return r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
}

func bearerToken(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	authz := r.Header.Get("Authorization")
	if len(authz) <= len(prefix) || !strings.EqualFold(authz[:len(prefix)], prefix) {
		return "", false
	}
	tok := strings.TrimSpace(authz[len(prefix):])
	return tok, tok != ""
}

func queryAuthParams(r *http.Request) oidc.AuthRequestParams {
	q := r.URL.Query()
	return oidc.AuthRequestParams{
		ClientID:            q.Get("client_id"),
		RedirectURI:         q.Get("redirect_uri"),
		ResponseType:        q.Get("response_type"),
		Scope:               q.Get("scope"),
		State:               q.Get("state"),
		Nonce:               q.Get("nonce"),
		CodeChallenge:       q.Get("code_challenge"),
		CodeChallengeMethod: q.Get("code_challenge_method"),
		Prompt:              q.Get("prompt"),
	}
}

func formFieldsFromParams(p oidc.AuthRequestParams) authFormFields {
	return authFormFields{
		HasAuth:             true,
		ClientID:            p.ClientID,
		RedirectURI:         p.RedirectURI,
		ResponseType:        p.ResponseType,
		Scope:               p.Scope,
		State:               p.State,
		Nonce:               p.Nonce,
		CodeChallenge:       p.CodeChallenge,
		CodeChallengeMethod: p.CodeChallengeMethod,
		Prompt:              p.Prompt,
	}
}

func formFieldsFromPost(r *http.Request) authFormFields {
	if r.PostForm.Get("has_auth") != "1" {
		return authFormFields{}
	}
	return authFormFields{
		HasAuth:             true,
		ClientID:            r.PostForm.Get("client_id"),
		RedirectURI:         r.PostForm.Get("redirect_uri"),
		ResponseType:        r.PostForm.Get("response_type"),
		Scope:               r.PostForm.Get("scope"),
		State:               r.PostForm.Get("state"),
		Nonce:               r.PostForm.Get("nonce"),
		CodeChallenge:       r.PostForm.Get("code_challenge"),
		CodeChallengeMethod: r.PostForm.Get("code_challenge_method"),
	}
}

func (f authFormFields) params() oidc.AuthRequestParams {
	return oidc.AuthRequestParams{
		ClientID:            f.ClientID,
		RedirectURI:         f.RedirectURI,
		ResponseType:        f.ResponseType,
		Scope:               f.Scope,
		State:               f.State,
		Nonce:               f.Nonce,
		CodeChallenge:       f.CodeChallenge,
		CodeChallengeMethod: f.CodeChallengeMethod,
		Prompt:              f.Prompt,
	}
}

func validateAccountInputs(username, displayName, email, pw, confirm string) string {
	if !usernameRe.MatchString(username) {
		return "Username must be 3-64 characters (letters, digits, '.', '_' or '-')."
	}
	if displayName == "" || len(displayName) > 100 {
		return "Display name must be between 1 and 100 characters."
	}
	if len(email) > 200 || (email != "" && !strings.Contains(email, "@")) {
		return "Email address looks invalid."
	}
	if pw != confirm {
		return "Passwords do not match."
	}
	if err := password.Validate(pw); err != nil {
		return err.Error()
	}
	return ""
}

func randomCSRFToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if first, _, _ := strings.Cut(xff, ","); strings.TrimSpace(first) != "" {
			return strings.TrimSpace(first)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type failureBucket struct {
	count   int
	resetAt time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]failureBucket
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{buckets: map[string]failureBucket{}}
}

func (l *rateLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		return true
	}
	if !b.resetAt.After(now) {
		delete(l.buckets, key)
		return true
	}
	return b.count < maxFailures
}

func (l *rateLimiter) RecordFailure(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) >= maxRateBuckets {
		for k, b := range l.buckets {
			if !b.resetAt.After(now) {
				delete(l.buckets, k)
			}
		}
		if len(l.buckets) >= maxRateBuckets {
			l.buckets = map[string]failureBucket{}
		}
	}
	b := l.buckets[key]
	if !b.resetAt.After(now) {
		b = failureBucket{resetAt: now.Add(failureWindow)}
	}
	b.count++
	l.buckets[key] = b
}

func (l *rateLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}
