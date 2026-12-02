// Package discord is the `discord` channel of the base's notifications outbox (D-12, D-15): it
// posts one message per matched listing, and a daily digest as one message or a few (A-18 item 5),
// to the user's Discord webhook, paced under Discord's webhook limits. The webhook address is read from the mounted secrets folder at every send, so a
// file the user creates later is used without a restart; it is never logged or returned, and
// errors carry codes only.
package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

// WebhookKey is the secret file's name in the user's secrets folder (D-15).
const WebhookKey = "DISCORD_WEBHOOK_URL"

// Result codes of one send (the API's AlertSendResult). Only these are stored, never text.
const (
	ResultOK                  = "ok"
	ResultNotConfigured       = "not_configured"
	ResultWebhookInvalid      = "webhook_invalid"
	ResultRateLimited         = "rate_limited"
	ResultNetwork             = "network"
	ResultTimeout             = "timeout"
	ResultDiscordUnavailable  = "discord_unavailable"
	ResultInvalidPayload      = "invalid_payload"
	ResultWebhookUnauthorized = "webhook_unauthorized"
	ResultWebhookNotFound     = "webhook_not_found"
	ResultDiscordRejected     = "discord_rejected"
)

// Config tunes the sender.
type Config struct {
	// SecretsDir is the mounted user secrets folder; empty: never configured.
	SecretsDir string
	// MessagesPerMinute paces every send of this process (default 25, under Discord's webhook
	// limit of 30 a minute).
	MessagesPerMinute int
	// RequestTimeout bounds one HTTP request (default 10s).
	RequestTimeout time.Duration
	// Client is the HTTP client (default: traced, with RequestTimeout).
	Client *http.Client
	// Now is the clock (default time.Now).
	Now func() time.Time
}

// Recorder keeps the last attempt's time and result for GET /api/v1/alerts/delivery-status.
type Recorder func(ctx context.Context, at time.Time, result string) error

// Sender implements notifications.Sender for the channel "discord".
type Sender struct {
	cfg    Config
	msgs   messages.Catalogue
	pace   *pacer
	record Recorder
}

var _ notifications.Sender = (*Sender)(nil)

// New builds the sender; record may be nil.
func New(cfg Config, msgs messages.Catalogue, record Recorder) *Sender {
	if cfg.MessagesPerMinute <= 0 {
		cfg.MessagesPerMinute = 25
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 10 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: cfg.RequestTimeout,
			// A webhook never redirects; following one could send the message elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return &Sender{cfg: cfg, msgs: msgs, record: record,
		pace: &pacer{interval: time.Minute / time.Duration(cfg.MessagesPerMinute), now: cfg.Now, margin: cfg.RequestTimeout}}
}

// Channel is the notifications channel name.
func (s *Sender) Channel() string { return notice.Channel }

// Send delivers one matched listing. Temporary errors (not configured, rate limited, network,
// Discord unavailable) leave the delivery pending for a retry; only Discord's refusal of the
// message or the webhook is permanent.
//
// A digest of several messages is sent in order; when one fails, the retry sends the digest again
// from its first message (the base delivers at least once).
func (s *Sender) Send(ctx context.Context, d notifications.Delivery) error {
	if d.Type == notice.DigestType {
		var digest notice.Digest
		if err := json.Unmarshal(d.Data, &digest); err != nil {
			return notifications.Permanent(ResultInvalidPayload, errors.New("unreadable digest"))
		}
		return s.postAll(ctx, DigestMessages(s.msgs, digest))
	}
	var snap notice.Snapshot
	if err := json.Unmarshal(d.Data, &snap); err != nil {
		return notifications.Permanent(ResultInvalidPayload, errors.New("unreadable listing snapshot"))
	}
	return s.post(ctx, ListingMessage(s.msgs, snap))
}

// SendTest sends the test message right away (paced like every send) and returns its result code.
func (s *Sender) SendTest(ctx context.Context) string {
	return Code(s.post(ctx, TestMessage(s.msgs)))
}

// SendTestDigest sends d as a test digest right away (paced like every send) and returns the
// result code: ok when every message went out, else the first failure's.
func (s *Sender) SendTestDigest(ctx context.Context, d notice.Digest) string {
	d.Test = true
	return Code(s.postAll(ctx, DigestMessages(s.msgs, d)))
}

func (s *Sender) postAll(ctx context.Context, messages []Payload) error {
	for _, p := range messages {
		if err := s.post(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// Configured reports whether the webhook file holds a web address (never what it is).
func (s *Sender) Configured() bool {
	_, err := s.webhook()
	return err == nil
}

// Code is the result code of a send's error (ResultOK for nil).
func Code(err error) string {
	if err == nil {
		return ResultOK
	}
	var e *notifications.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ResultNetwork
}

func (s *Sender) post(ctx context.Context, p Payload) (err error) {
	defer func() {
		if s.record != nil {
			// The last attempt is bookkeeping; failing to note it does not change the result.
			_ = s.record(context.WithoutCancel(ctx), s.cfg.Now().UTC(), Code(err))
		}
	}()
	target, err := s.webhook()
	if err != nil {
		return err
	}
	body, err := json.Marshal(p)
	if err != nil {
		return notifications.Permanent(ResultInvalidPayload, errors.New("message not encodable"))
	}
	// A 429 is waited out within the time the send has (at most half the base's lease); a longer
	// wait leaves the delivery for the next run.
	for range 3 {
		if err := s.pace.wait(ctx); err != nil {
			return err
		}
		retry, err := s.once(ctx, target, body)
		if !retry {
			return err
		}
	}
	return notifications.Temporary(ResultRateLimited, errors.New("still rate limited"))
}

// once posts the body; retry is true after a 429 (the pacer then holds the next send back).
func (s *Sender) once(ctx context.Context, target string, body []byte) (retry bool, err error) {
	// The span names the host only: the address's path is the webhook's secret.
	ctx, span := otel.Tracer("github.com/KriszW/cvenhanced/alerts/discord").Start(ctx, "discord webhook POST")
	defer func() {
		if err != nil {
			span.SetStatus(codes.Error, Code(err))
		}
		span.End()
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return false, notifications.Temporary(ResultWebhookInvalid, errors.New("webhook address not usable"))
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.cfg.Client.Do(req)
	if err != nil {
		return false, requestError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	span.SetAttributes(attribute.Int("http.response.status_code", resp.StatusCode))
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	s.pace.observe(resp.Header)

	switch code := resp.StatusCode; {
	case code >= 200 && code < 300:
		return false, nil
	case code == http.StatusTooManyRequests:
		s.pace.holdFor(retryAfter(resp.Header, raw))
		return true, nil
	case code >= 500:
		return false, notifications.Temporary(ResultDiscordUnavailable, errors.New("discord answered "+strconv.Itoa(code)))
	case code == http.StatusBadRequest || code == http.StatusRequestEntityTooLarge:
		return false, notifications.Permanent(ResultInvalidPayload, errors.New("discord refused the message"))
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return false, notifications.Permanent(ResultWebhookUnauthorized, errors.New("discord refused the webhook"))
	case code == http.StatusNotFound:
		return false, notifications.Permanent(ResultWebhookNotFound, errors.New("discord does not know the webhook"))
	default:
		return false, notifications.Permanent(ResultDiscordRejected, errors.New("discord answered "+strconv.Itoa(code)))
	}
}

// webhook reads the address from the secrets folder at send time (D-15).
func (s *Sender) webhook() (string, error) {
	if s.cfg.SecretsDir == "" {
		return "", notifications.Temporary(ResultNotConfigured, errors.New("no secrets folder"))
	}
	raw, err := os.ReadFile(filepath.Join(s.cfg.SecretsDir, WebhookKey))
	if err != nil || strings.TrimSpace(string(raw)) == "" {
		return "", notifications.Temporary(ResultNotConfigured, errors.New("no webhook file"))
	}
	target := strings.TrimSpace(string(raw))
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		// The user can fix the file, so this is retried, never final.
		return "", notifications.Temporary(ResultWebhookInvalid, errors.New("webhook file is not a web address"))
	}
	return target, nil
}

// requestError classifies a failed request without its text: a *url.Error names the address.
func requestError(err error) error {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return notifications.Temporary(ResultTimeout, errors.New("request timed out"))
	}
	return notifications.Temporary(ResultNetwork, errors.New("request failed"))
}

// retryAfter reads Discord's wait: the JSON body's retry_after (seconds, fractional), else the
// Retry-After header, else one second.
func retryAfter(h http.Header, body []byte) time.Duration {
	var b struct {
		RetryAfter float64 `json:"retry_after"`
	}
	if json.Unmarshal(body, &b) == nil && b.RetryAfter > 0 {
		return time.Duration(b.RetryAfter * float64(time.Second))
	}
	if secs, err := strconv.ParseFloat(h.Get("Retry-After"), 64); err == nil && secs > 0 {
		return time.Duration(secs * float64(time.Second))
	}
	return time.Second
}

// pacer spaces the sends of this process (at most MessagesPerMinute) and holds them back while
// Discord asks to wait (429, or X-RateLimit-Remaining 0 until X-RateLimit-Reset-After). It never
// waits past the context's deadline less margin (the request's own time).
type pacer struct {
	mu       sync.Mutex
	interval time.Duration
	margin   time.Duration
	next     time.Time
	now      func() time.Time
}

func (p *pacer) wait(ctx context.Context) error {
	p.mu.Lock()
	now := p.now()
	at := now
	if p.next.After(at) {
		at = p.next
	}
	delay := at.Sub(now)
	// The wait plus the request must end before the send's deadline (measured on the real clock).
	if deadline, ok := ctx.Deadline(); ok && delay+p.margin > time.Until(deadline) {
		p.mu.Unlock()
		return notifications.Temporary(ResultRateLimited, errors.New("the wait would outlast the send"))
	}
	p.next = at.Add(p.interval)
	p.mu.Unlock()
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return notifications.Temporary(ResultTimeout, errors.New("cancelled while pacing"))
	case <-timer.C:
		return nil
	}
}

func (p *pacer) holdFor(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if until := p.now().Add(d); until.After(p.next) {
		p.next = until
	}
}

func (p *pacer) observe(h http.Header) {
	if h.Get("X-RateLimit-Remaining") != "0" {
		return
	}
	if secs, err := strconv.ParseFloat(h.Get("X-RateLimit-Reset-After"), 64); err == nil && secs > 0 {
		p.holdFor(time.Duration(secs * float64(time.Second)))
	}
}
