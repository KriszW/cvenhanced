package telemetry

import "context"

// RequestInfo collects per-request facts discovered by inner middleware (e.g. the user id found
// by authentication) so the outer telemetry middleware can put them on its access log and span.
type RequestInfo struct {
	UserID string
	Tool   string
	// Set by the telemetry middleware for audit records.
	RequestID string
	IP        string
	UserAgent string
	// Err is an unexpected error the handler hit; logged once on the access log line.
	Err error
}

type requestInfoKey struct{}

func WithRequestInfo(ctx context.Context, info *RequestInfo) context.Context {
	return context.WithValue(ctx, requestInfoKey{}, info)
}

// RequestInfoFrom returns the request's info, or nil outside an instrumented request.
func RequestInfoFrom(ctx context.Context) *RequestInfo {
	info, _ := ctx.Value(requestInfoKey{}).(*RequestInfo)
	return info
}

// SetUserID records the authenticated user for logs and spans.
func SetUserID(ctx context.Context, userID string) {
	if info := RequestInfoFrom(ctx); info != nil {
		info.UserID = userID
	}
}

// SetError records an unexpected error for the access log and the span.
func SetError(ctx context.Context, err error) {
	if info := RequestInfoFrom(ctx); info != nil {
		info.Err = err
	}
}

// SetTool records which tool handled the request.
func SetTool(ctx context.Context, tool string) {
	if info := RequestInfoFrom(ctx); info != nil {
		info.Tool = tool
	}
}
