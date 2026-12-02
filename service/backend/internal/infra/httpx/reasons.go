package httpx

import "net/http"

// Reasons are the stable names of the errors the base writes, part of its public contract: a
// consumer maps them to its own catalogue. Removing or renaming one, or changing its status, is a
// breaking change (CHANGELOG.md). Services may use these and their own reasons.
const (
	// Generic outcomes, one per HTTP status; their name is also the default body's "code".
	ReasonBadRequest       = "bad_request"
	ReasonUnauthorized     = "unauthorized"
	ReasonForbidden        = "forbidden"
	ReasonNotFound         = "not_found"
	ReasonMethodNotAllowed = "method_not_allowed"
	ReasonConflict         = "conflict"
	ReasonGone             = "gone"
	ReasonPayloadTooLarge  = "payload_too_large"
	ReasonTooManyRequests  = "too_many_requests"
	ReasonNotImplemented   = "not_implemented"
	ReasonUnavailable      = "unavailable"
	ReasonInternal         = "internal"

	// Specific outcomes that share a status with a generic one.

	// ReasonValidationFailed: the request does not match the API contract. Written by the
	// service's own validator through WriteError (the base does not validate).
	ReasonValidationFailed = "validation_failed"
	// ReasonFeatureDisabled: the route exists but is switched off for this deployment.
	ReasonFeatureDisabled = "feature_disabled"
	// ReasonLimitReached: a quota or count limit of the resource is reached.
	ReasonLimitReached = "limit_reached"
	// ReasonLoginRequired: the route needs a signed-in user and the request is anonymous.
	ReasonLoginRequired = "login_required"
	// ReasonInvalidAuthorizationHeader: the Authorization header is not "Bearer <token>".
	ReasonInvalidAuthorizationHeader = "invalid_authorization_header"
	// ReasonInvalidToken: the bearer token is not valid (signature, issuer, audience, expiry), or
	// login is not configured at all.
	ReasonInvalidToken = "invalid_token"
	// ReasonSessionEnded: the token is valid but its session was ended or revoked.
	ReasonSessionEnded = "session_ended"
	// ReasonSessionCheckUnavailable: the session store could not be asked; try again later.
	ReasonSessionCheckUnavailable = "session_check_unavailable"
	// ReasonPermissionMissing: signed in, but without the permission (Details["permission"]).
	ReasonPermissionMissing = "permission_missing"
)

// ReasonSpec describes one reason: the HTTP status it is written with and its generic code.
type ReasonSpec struct {
	Reason string
	Status int
	// Code is the generic reason for Status, written as "code" by DefaultErrorWriter.
	Code string
}

var reasons = []ReasonSpec{
	{ReasonBadRequest, http.StatusBadRequest, ReasonBadRequest},
	{ReasonUnauthorized, http.StatusUnauthorized, ReasonUnauthorized},
	{ReasonForbidden, http.StatusForbidden, ReasonForbidden},
	{ReasonNotFound, http.StatusNotFound, ReasonNotFound},
	{ReasonMethodNotAllowed, http.StatusMethodNotAllowed, ReasonMethodNotAllowed},
	{ReasonConflict, http.StatusConflict, ReasonConflict},
	{ReasonGone, http.StatusGone, ReasonGone},
	{ReasonPayloadTooLarge, http.StatusRequestEntityTooLarge, ReasonPayloadTooLarge},
	{ReasonTooManyRequests, http.StatusTooManyRequests, ReasonTooManyRequests},
	{ReasonNotImplemented, http.StatusNotImplemented, ReasonNotImplemented},
	{ReasonUnavailable, http.StatusServiceUnavailable, ReasonUnavailable},
	{ReasonInternal, http.StatusInternalServerError, ReasonInternal},

	{ReasonValidationFailed, http.StatusBadRequest, ReasonBadRequest},
	{ReasonFeatureDisabled, http.StatusNotFound, ReasonNotFound},
	{ReasonLimitReached, http.StatusConflict, ReasonConflict},
	{ReasonLoginRequired, http.StatusUnauthorized, ReasonUnauthorized},
	{ReasonInvalidAuthorizationHeader, http.StatusUnauthorized, ReasonUnauthorized},
	{ReasonInvalidToken, http.StatusUnauthorized, ReasonUnauthorized},
	{ReasonSessionEnded, http.StatusUnauthorized, ReasonUnauthorized},
	{ReasonSessionCheckUnavailable, http.StatusServiceUnavailable, ReasonUnavailable},
	{ReasonPermissionMissing, http.StatusForbidden, ReasonForbidden},
}

// Reasons returns every reason the base defines, in a fixed order.
func Reasons() []ReasonSpec {
	return append([]ReasonSpec(nil), reasons...)
}

// CodeFor returns the generic code of a reason: itself for a generic or unknown reason (a
// service's own), the generic reason of its status for a specific one.
func CodeFor(reason string) string {
	for _, s := range reasons {
		if s.Reason == reason {
			return s.Code
		}
	}
	return reason
}
