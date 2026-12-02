package ai

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"
)

// Fixture files of the fake provider (ai.provider: fake), looked up per call in ai.fixturesDir:
//
//	<task>.error  one word: the failure to simulate (rate_limited, timeout, provider_failed,
//	              key_rejected, quota_exhausted, input_too_large, refused); never retried
//	<task>.json   the answer (validated against the request's schema like a real one)
//	<task>.txt    a text answer
//
// The first that exists wins. A task without a file fails with AI_PROVIDER_FAILED, and a warning
// names the files that were looked for. Files are read on every call, so a test can change them
// while the service runs.
type fixtures struct {
	dir    string
	logger *zap.Logger
}

// FakeModel is the model name the fakes report.
const FakeModel = "fake"

func newFixtures(dir string, logger *zap.Logger) *fixtures {
	return &fixtures{dir: dir, logger: logger}
}

func (p *fixtures) Name() string  { return "fake" }
func (p *fixtures) Model() string { return FakeModel }

// fixtureFailures maps a .error file's word to the failure it simulates.
var fixtureFailures = map[string]ProviderError{
	"rate_limited":    {Kind: KindRateLimited, Status: 429, Code: "fixture", RetryAfter: time.Second},
	"timeout":         {Kind: KindTimeout, Code: "fixture"},
	"provider_failed": {Kind: KindServer, Status: 500, Code: "fixture"},
	"key_rejected":    {Kind: KindKeyRejected, Status: 401, Code: "fixture"},
	"quota_exhausted": {Kind: KindQuota, Status: 429, Code: "fixture"},
	"input_too_large": {Kind: KindInputTooLarge, Status: 400, Code: "fixture"},
}

func (p *fixtures) Call(_ context.Context, call Call) (Reply, error) {
	if p.dir == "" {
		p.logger.Warn("the fake AI provider has no fixtures folder (ai.fixturesDir)", zap.String("task", call.Task))
		return Reply{}, &ProviderError{Kind: KindBadRequest, Code: "no_fixture", Retry: NoRetry()}
	}
	// The task pattern (lower case, digits, _ and .) keeps the names inside the folder.
	base := filepath.Join(p.dir, call.Task)
	if word, ok := p.read(base + ".error"); ok {
		word = strings.TrimSpace(word)
		if word == "refused" {
			return Reply{Refused: true, Model: FakeModel}, nil
		}
		failure, known := fixtureFailures[word]
		if !known {
			failure = ProviderError{Kind: KindBadRequest, Code: "unknown_fixture_error"}
		}
		failure.Retry = NoRetry()
		return Reply{}, &failure
	}
	for _, ext := range []string{".json", ".txt"} {
		if text, ok := p.read(base + ext); ok {
			return Reply{Text: text, Model: FakeModel, InputTokens: estimateTokens(call), OutputTokens: len(text)/4 + 1}, nil
		}
	}
	p.logger.Warn("the fake AI provider has no answer for the task",
		zap.String("task", call.Task), zap.Strings("looked_for", []string{call.Task + ".error", call.Task + ".json", call.Task + ".txt"}))
	return Reply{}, &ProviderError{Kind: KindBadRequest, Code: "no_fixture", Retry: NoRetry()}
}

func (p *fixtures) read(path string) (string, bool) {
	data, err := os.ReadFile(path) //nolint:gosec // the folder is configured, the name is a checked task name
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			p.logger.Warn("a fixture of the fake AI provider cannot be read", zap.String("file", filepath.Base(path)))
		}
		return "", false
	}
	return string(data), true
}

// estimateTokens is a deterministic stand-in for a tokenizer: a quarter of the characters.
func estimateTokens(call Call) int {
	return inputChars(call.System, call.Messages)/4 + 1
}
