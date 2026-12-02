package ai

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

// Error is a failed call: one catalogue entry (1100-1199) and what caused it. A slice returns it as
// it is; the API answers with the entry (errors.As finds the *apierrors.Error in it).
//
// Nothing in it comes from the prompt, the answer, the provider's error message or the API key:
// Cause is built from HTTP statuses, the providers' error type identifiers, schema locations and
// numbers only.
type Error struct {
	Entry    apierrors.Entry
	Task     string
	Provider string
	// Cause is a short, safe description for logs (e.g. "http 429 rate_limit_error").
	Cause string
	// RetryAfter is how long the provider asked to wait (AI_RATE_LIMITED), 0 when unknown.
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString(e.Entry.Name)
	b.WriteString(" (task ")
	b.WriteString(e.Task)
	if e.Provider != "" {
		b.WriteString(", provider ")
		b.WriteString(e.Provider)
	}
	b.WriteString(")")
	if e.Cause != "" {
		b.WriteString(": ")
		b.WriteString(e.Cause)
	}
	return b.String()
}

// APIError is the catalogue error the API answers with; AI_RATE_LIMITED carries
// details.retry_after_seconds when the provider named a wait.
func (e *Error) APIError() *apierrors.Error {
	if e.RetryAfter > 0 {
		return e.Entry.WithDetails(map[string]any{"retry_after_seconds": int(math.Ceil(e.RetryAfter.Seconds()))})
	}
	return e.Entry.Err()
}

// As lets errors.As(err, &apiErr) find the catalogue error, so apierrors.HandleResponseError
// answers with the entry.
func (e *Error) As(target any) bool {
	if t, ok := target.(**apierrors.Error); ok {
		*t = e.APIError()
		return true
	}
	return false
}

// Code returns the catalogue entry of an AI error.
func Code(err error) (apierrors.Entry, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Entry, true
	}
	return apierrors.Entry{}, false
}

// ErrorKind is why a provider call failed.
type ErrorKind int

// The ways a provider call fails. The gateway retries the first four.
const (
	// KindServer: a 5xx, a failed response, an answer that cannot be read. AI_PROVIDER_FAILED.
	KindServer ErrorKind = iota
	// KindConnection: the provider could not be reached or the connection broke.
	// AI_PROVIDER_FAILED.
	KindConnection
	// KindRateLimited: 429, or the provider is overloaded (503, 529). AI_RATE_LIMITED.
	KindRateLimited
	// KindTimeout: the attempt ran out of time, or the provider timed out. AI_TIMEOUT.
	KindTimeout
	// KindKeyRejected: the provider refused the API key (401, 403). AI_KEY_REJECTED.
	KindKeyRejected
	// KindQuota: the account has no quota or credit left. AI_QUOTA_EXHAUSTED.
	KindQuota
	// KindInputTooLarge: the input is over the model's limit. AI_INPUT_TOO_LARGE.
	KindInputTooLarge
	// KindBadRequest: the provider refused the request for another reason (a wrong model name,
	// an unknown field). AI_PROVIDER_FAILED.
	KindBadRequest
)

var kindNames = map[ErrorKind]string{
	KindServer: "server", KindConnection: "connection", KindRateLimited: "rate_limited",
	KindTimeout: "timeout", KindKeyRejected: "key_rejected", KindQuota: "quota",
	KindInputTooLarge: "input_too_large", KindBadRequest: "bad_request",
}

func (k ErrorKind) String() string {
	if n, ok := kindNames[k]; ok {
		return n
	}
	return fmt.Sprintf("kind(%d)", int(k))
}

// ProviderError is a failed attempt as a provider reports it. It never holds the provider's error
// message (it can quote the request or part of the key), only identifiers.
type ProviderError struct {
	Kind ErrorKind
	// Status is the HTTP status, 0 without one.
	Status int
	// Code is the provider's error type or code (an identifier such as "rate_limit_error").
	Code string
	// RetryAfter is the wait the provider asked for, 0 when it named none.
	RetryAfter time.Duration
	// Retry is the provider's own advice (x-should-retry), nil when it gave none.
	Retry *bool
}

func (e *ProviderError) Error() string {
	var parts []string
	if e.Status != 0 {
		parts = append(parts, fmt.Sprintf("http %d", e.Status))
	}
	if e.Code != "" {
		parts = append(parts, e.Code)
	}
	if len(parts) == 0 {
		parts = append(parts, e.Kind.String())
	}
	return strings.Join(parts, " ")
}

// NoRetry is a ProviderError.Retry value that stops the gateway from repeating the attempt.
func NoRetry() *bool {
	v := false
	return &v
}

func (e *ProviderError) retryable() bool {
	if e.Retry != nil && !*e.Retry {
		return false
	}
	switch e.Kind {
	case KindServer, KindConnection, KindRateLimited, KindTimeout:
		return true
	default:
		return false
	}
}

func (e *ProviderError) entry() apierrors.Entry {
	switch e.Kind {
	case KindRateLimited:
		return apierrors.AIRateLimited
	case KindTimeout:
		return apierrors.AITimeout
	case KindKeyRejected:
		return apierrors.AIKeyRejected
	case KindQuota:
		return apierrors.AIQuotaExhausted
	case KindInputTooLarge:
		return apierrors.AIInputTooLarge
	default:
		return apierrors.AIProviderFailed
	}
}

// safeCode keeps a provider's error identifier only when it looks like one (letters, digits, _ . -
// and at most 64 characters), so free text never reaches a log line.
func safeCode(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return ""
	}
	for _, r := range s {
		ok := r == '_' || r == '-' || r == '.' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return ""
		}
	}
	return s
}
