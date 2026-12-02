package ai

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// InstrumentationName scopes the gateway's spans and metrics.
const InstrumentationName = "github.com/KriszW/cvenhanced/ai"

// Defaults for Options left zero.
const (
	DefaultTimeout         = 180 * time.Second
	DefaultMaxOutputTokens = 16384
	DefaultMaxInputChars   = 400_000
)

const (
	baseBackoff = 500 * time.Millisecond
	maxBackoff  = 8 * time.Second
	// A provider asking for a longer wait is not waited for: the call fails with AI_RATE_LIMITED
	// and details.retry_after_seconds.
	maxRetryAfter = 30 * time.Second
)

// Options tune the gateway.
type Options struct {
	// MaxRetries is how often an attempt is repeated after a retryable failure (0 = never).
	MaxRetries int
	// Timeout bounds one attempt (DefaultTimeout when 0).
	Timeout time.Duration
	// MaxOutputTokens applies to requests that set none (DefaultMaxOutputTokens when 0).
	MaxOutputTokens int
	// MaxInputChars refuses larger inputs before sending (DefaultMaxInputChars when 0).
	MaxInputChars int
	// Logger gets one line per call (zap.NewNop when nil).
	Logger *zap.Logger
	// Meter and Tracer default to the global OpenTelemetry providers.
	Meter  metric.Meter
	Tracer trace.Tracer
	// Sleep waits between attempts; nil = a timer that stops early when ctx ends.
	Sleep func(ctx context.Context, d time.Duration) error
	// Jitter returns a random duration in [0, d); nil = math/rand/v2.
	Jitter func(d time.Duration) time.Duration
}

func (o Options) withDefaults() Options {
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.MaxOutputTokens <= 0 {
		o.MaxOutputTokens = DefaultMaxOutputTokens
	}
	if o.MaxInputChars <= 0 {
		o.MaxInputChars = DefaultMaxInputChars
	}
	if o.MaxRetries < 0 {
		o.MaxRetries = 0
	}
	if o.Logger == nil {
		o.Logger = zap.NewNop()
	}
	if o.Meter == nil {
		o.Meter = noop.NewMeterProvider().Meter(InstrumentationName)
	}
	if o.Tracer == nil {
		o.Tracer = otel.Tracer(InstrumentationName)
	}
	if o.Sleep == nil {
		o.Sleep = sleep
	}
	if o.Jitter == nil {
		o.Jitter = func(d time.Duration) time.Duration {
			if d <= 0 {
				return 0
			}
			return rand.N(d) //nolint:gosec // backoff jitter, not a secret
		}
	}
	return o
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type gateway struct {
	provider Provider // nil: not configured
	opts     Options
	schemas  sync.Map // string(schema) -> *compiledSchema

	requests metric.Int64Counter
	duration metric.Float64Histogram
	tokens   metric.Int64Counter
}

// NewGateway returns the gateway over p.
func NewGateway(p Provider, o Options) Client {
	o = o.withDefaults()
	g := &gateway{provider: p, opts: o}
	g.requests, _ = o.Meter.Int64Counter(telemetry.MetricName("ai_requests"),
		metric.WithDescription("AI calls, by provider, task and outcome"))
	g.duration, _ = o.Meter.Float64Histogram(telemetry.MetricName("ai_request_duration"), metric.WithUnit("s"),
		metric.WithDescription("Duration of AI calls (all attempts), by provider, task and outcome"))
	g.tokens, _ = o.Meter.Int64Counter(telemetry.MetricName("ai_tokens"),
		metric.WithDescription("Tokens the AI providers billed, by provider and direction (input, output)"))
	return g
}

// NotConfigured returns a gateway without a provider: every call answers AI_NOT_CONFIGURED and
// nothing is sent anywhere.
func NotConfigured(o Options) Client { return NewGateway(nil, o) }

func (g *gateway) Configured() bool { return g.provider != nil }

func (g *gateway) ProviderName() string {
	if g.provider == nil {
		return ""
	}
	return g.provider.Name()
}

var taskPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)

// outcome is the label of a finished call.
type outcome struct {
	result Result
	err    error
	label  string
	// cause is safe to log (never prompt, answer or key).
	cause    string
	attempts int
}

func (g *gateway) Generate(ctx context.Context, req Request) (Result, error) {
	start := time.Now()
	providerName, model := "none", ""
	if g.provider != nil {
		providerName, model = g.provider.Name(), g.provider.Model()
	}
	ctx, span := g.opts.Tracer.Start(ctx, "ai "+spanTask(req.Task), trace.WithAttributes(
		attribute.String("ai.task", req.Task),
		attribute.String("gen_ai.provider.name", providerName),
		attribute.String("gen_ai.request.model", model),
	))
	defer span.End()

	o := g.run(ctx, req)
	if o.result.Provider == "" && g.provider != nil {
		o.result.Provider = providerName
	}
	if o.result.Model == "" {
		o.result.Model = model
	}
	g.finish(ctx, span, req.Task, providerName, start, o)
	return o.result, o.err
}

func spanTask(task string) string {
	if taskPattern.MatchString(task) && len(task) <= 64 {
		return task
	}
	return "invalid"
}

func (g *gateway) run(ctx context.Context, req Request) outcome {
	messages, err := conversation(req)
	if err != nil {
		return outcome{err: err, label: "error", cause: err.Error()}
	}
	var schema *compiledSchema
	if len(req.Schema) > 0 {
		if schema, err = g.schema(req); err != nil {
			err = fmt.Errorf("ai: task %s: %w", req.Task, err)
			return outcome{err: err, label: "error", cause: err.Error()}
		}
	}
	if g.provider == nil {
		return g.fail(req.Task, "", apierrors.AINotConfigured, "no API key", 0, 0)
	}
	if n := inputChars(req.System, messages); n > g.opts.MaxInputChars {
		return g.fail(req.Task, g.provider.Name(), apierrors.AIInputTooLarge,
			fmt.Sprintf("%d characters, the limit is %d", n, g.opts.MaxInputChars), 0, 0)
	}

	call := Call{
		Task:            req.Task,
		System:          req.System,
		Messages:        messages,
		SchemaName:      strings.ReplaceAll(req.Task, ".", "_"),
		MaxOutputTokens: req.MaxOutputTokens,
		Temperature:     req.Temperature,
	}
	if call.MaxOutputTokens == 0 {
		call.MaxOutputTokens = g.opts.MaxOutputTokens
	}
	if schema != nil {
		call.Schema = schema.forProvider
	}

	var res Result
	attempts := 0
	for round := 0; ; round++ {
		reply, n, err := g.callWithRetries(ctx, call)
		attempts += n
		if err != nil {
			return g.failWith(req.Task, res, attempts, err)
		}
		res.InputTokens += reply.InputTokens
		res.OutputTokens += reply.OutputTokens
		if reply.Model != "" {
			res.Model = reply.Model
		}
		if reply.Refused {
			return g.failResult(req.Task, apierrors.AIRefused, "the model declined", res, attempts, 0)
		}

		var problem *answerProblem
		switch {
		case schema == nil && strings.TrimSpace(reply.Text) != "":
			res.Text, res.Truncated = reply.Text, reply.Truncated
			return outcome{result: res, label: "ok", attempts: attempts}
		case schema == nil:
			problem = &answerProblem{full: "Your answer was empty.", safe: "empty answer"}
		case reply.Truncated:
			// Asking again would stop at the same limit.
			return g.failResult(req.Task, apierrors.AIOutputInvalid, "truncated at the output limit", res, attempts, 0)
		case strings.TrimSpace(reply.Text) == "":
			problem = &answerProblem{full: "Your answer was empty.", safe: "empty answer"}
		default:
			var js []byte
			js, problem = schema.check(reply.Text)
			if problem == nil {
				res.Text, res.JSON = reply.Text, js
				return outcome{result: res, label: "ok", attempts: attempts}
			}
		}
		if round > 0 {
			return g.failResult(req.Task, apierrors.AIOutputInvalid, problem.safe, res, attempts, 0)
		}
		g.opts.Logger.Debug("ai answer invalid, asking once more", append(logging.ContextFields(ctx),
			zap.String("task", req.Task), zap.String("provider", g.provider.Name()), zap.String("cause", problem.safe))...)
		call.Messages = retryConversation(call.Messages, reply.Text, problem.full, schema != nil)
	}
}

// retryConversation appends the invalid answer and what was wrong with it.
func retryConversation(messages []Message, answer, problem string, structured bool) []Message {
	out := slices.Clone(messages)
	if strings.TrimSpace(answer) != "" {
		out = append(out, Message{Role: RoleAssistant, Text: answer})
	}
	ask := problem + "\nAnswer the request again."
	if structured {
		ask = "Your previous answer did not match the required JSON schema:\n" + problem +
			"\nAnswer again with only a JSON value that matches the schema."
	}
	return append(out, Message{Role: RoleUser, Text: ask})
}

func (g *gateway) schema(req Request) (*compiledSchema, error) {
	key := string(req.Schema)
	if s, ok := g.schemas.Load(key); ok {
		return s.(*compiledSchema), nil
	}
	s, err := compileSchema(req.Schema)
	if err != nil {
		return nil, err
	}
	g.schemas.Store(key, s)
	return s, nil
}

func conversation(req Request) ([]Message, error) {
	if !taskPattern.MatchString(req.Task) || len(req.Task) > 64 {
		return nil, fmt.Errorf("ai: task %q is not a lower-case dotted name such as tailoring.tailor", spanTask(req.Task))
	}
	if req.MaxOutputTokens < 0 {
		return nil, fmt.Errorf("ai: task %s: MaxOutputTokens is negative", req.Task)
	}
	messages := slices.Clone(req.Messages)
	if req.Input != "" {
		messages = append(messages, Message{Role: RoleUser, Text: req.Input})
	}
	if len(messages) == 0 {
		return nil, fmt.Errorf("ai: task %s: no input", req.Task)
	}
	for i, m := range messages {
		if m.Role != RoleUser && m.Role != RoleAssistant {
			return nil, fmt.Errorf("ai: task %s: message %d has an unknown role", req.Task, i)
		}
		if strings.TrimSpace(m.Text) == "" {
			return nil, fmt.Errorf("ai: task %s: message %d is empty", req.Task, i)
		}
	}
	if messages[0].Role != RoleUser || messages[len(messages)-1].Role != RoleUser {
		return nil, fmt.Errorf("ai: task %s: the conversation must start and end with a user message", req.Task)
	}
	return messages, nil
}

func inputChars(system string, messages []Message) int {
	n := utf8.RuneCountInString(system)
	for _, m := range messages {
		n += utf8.RuneCountInString(m.Text)
	}
	return n
}

// callWithRetries makes attempts until one succeeds, a failure is not retryable, or the retries
// are used up. It returns the number of attempts.
func (g *gateway) callWithRetries(ctx context.Context, call Call) (Reply, int, error) {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return Reply{}, attempt, err
		}
		actx, cancel := context.WithTimeout(ctx, g.opts.Timeout)
		reply, err := g.provider.Call(actx, call)
		attemptTimedOut := errors.Is(actx.Err(), context.DeadlineExceeded)
		cancel()
		if err == nil {
			return reply, attempt + 1, nil
		}
		if ctx.Err() != nil {
			return Reply{}, attempt + 1, ctx.Err()
		}
		var perr *ProviderError
		if !errors.As(err, &perr) {
			perr = &ProviderError{Kind: KindConnection, Code: "connection"}
		}
		if attemptTimedOut && perr.Kind == KindConnection {
			perr = &ProviderError{Kind: KindTimeout, Code: "attempt_timeout"}
		}
		if !perr.retryable() || attempt >= g.opts.MaxRetries || perr.RetryAfter > maxRetryAfter {
			return Reply{}, attempt + 1, perr
		}
		wait := g.backoff(attempt, perr.RetryAfter)
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < wait {
			return Reply{}, attempt + 1, perr
		}
		g.opts.Logger.Debug("ai attempt failed, retrying", append(logging.ContextFields(ctx),
			zap.String("task", call.Task), zap.String("provider", g.provider.Name()),
			zap.Int("attempt", attempt+1), zap.String("cause", perr.Error()), zap.Duration("wait", wait))...)
		if err := g.opts.Sleep(ctx, wait); err != nil {
			return Reply{}, attempt + 1, err
		}
	}
}

// backoff honours the provider's Retry-After, otherwise waits between half and all of an
// exponentially growing ceiling (0.5 s, 1 s, 2 s, … up to 8 s).
func (g *gateway) backoff(attempt int, retryAfter time.Duration) time.Duration {
	if retryAfter > 0 {
		return retryAfter
	}
	ceiling := maxBackoff
	if attempt < 5 {
		ceiling = min(maxBackoff, baseBackoff<<attempt)
	}
	return ceiling/2 + g.opts.Jitter(ceiling/2)
}

func (g *gateway) failWith(task string, res Result, attempts int, err error) outcome {
	var perr *ProviderError
	switch {
	case errors.As(err, &perr):
		return g.failResult(task, perr.entry(), perr.Error(), res, attempts, perr.RetryAfter)
	case errors.Is(err, context.DeadlineExceeded):
		return g.failResult(task, apierrors.AITimeout, "the caller's deadline passed", res, attempts, 0)
	case errors.Is(err, context.Canceled):
		return outcome{result: res, err: fmt.Errorf("ai: task %s: %w", task, context.Canceled), label: "canceled", cause: "canceled", attempts: attempts}
	default:
		return g.failResult(task, apierrors.AIProviderFailed, "unexpected failure", res, attempts, 0)
	}
}

func (g *gateway) failResult(task string, entry apierrors.Entry, cause string, res Result, attempts int, retryAfter time.Duration) outcome {
	o := g.fail(task, g.ProviderName(), entry, cause, attempts, retryAfter)
	o.result = res
	return o
}

func (g *gateway) fail(task, provider string, entry apierrors.Entry, cause string, attempts int, retryAfter time.Duration) outcome {
	return outcome{
		err:      &Error{Entry: entry, Task: task, Provider: provider, Cause: cause, RetryAfter: retryAfter},
		label:    strings.TrimPrefix(strings.ToLower(entry.Name), "ai_"),
		cause:    cause,
		attempts: attempts,
	}
}

// finish records the call: metrics, the span's attributes and one log line. None of them holds the
// prompt, the answer or the key.
func (g *gateway) finish(ctx context.Context, span trace.Span, task, provider string, start time.Time, o outcome) {
	elapsed := time.Since(start)
	metricTask := spanTask(task)
	attrs := metric.WithAttributes(attribute.String("provider", provider), attribute.String("task", metricTask), attribute.String("outcome", o.label))
	g.requests.Add(ctx, 1, attrs)
	g.duration.Record(ctx, elapsed.Seconds(), attrs)
	if o.result.InputTokens > 0 {
		g.tokens.Add(ctx, int64(o.result.InputTokens), metric.WithAttributes(attribute.String("provider", provider), attribute.String("direction", "input")))
	}
	if o.result.OutputTokens > 0 {
		g.tokens.Add(ctx, int64(o.result.OutputTokens), metric.WithAttributes(attribute.String("provider", provider), attribute.String("direction", "output")))
	}

	span.SetAttributes(
		attribute.String("gen_ai.response.model", o.result.Model),
		attribute.Int("gen_ai.usage.input_tokens", o.result.InputTokens),
		attribute.Int("gen_ai.usage.output_tokens", o.result.OutputTokens),
		attribute.Int("ai.attempts", o.attempts),
		attribute.String("ai.outcome", o.label),
	)
	if o.err != nil {
		span.SetStatus(codes.Error, o.label)
	}

	level := zapcore.InfoLevel
	if o.err != nil && o.label != "not_configured" {
		level = zapcore.WarnLevel
	}
	fields := append(logging.ContextFields(ctx),
		zap.String("task", task),
		zap.String("provider", provider),
		zap.String("model", o.result.Model),
		zap.String("outcome", o.label),
		zap.Int64("duration_ms", elapsed.Milliseconds()),
		zap.Int("input_tokens", o.result.InputTokens),
		zap.Int("output_tokens", o.result.OutputTokens),
		zap.Int("attempts", o.attempts),
	)
	if o.cause != "" {
		fields = append(fields, zap.String("cause", o.cause))
	}
	if o.result.Truncated {
		fields = append(fields, zap.Bool("truncated", true))
	}
	g.opts.Logger.Log(level, "ai call", fields...)
}
