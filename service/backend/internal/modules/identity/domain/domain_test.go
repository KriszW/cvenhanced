package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestGenerateToken(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		s, err := GenerateToken(nil)
		if err != nil {
			t.Fatal(err)
		}
		p := s.Plaintext.Reveal()
		if !WellFormedToken(p) || len(p) != len(TokenPrefix)+43 || seen[p] {
			t.Fatalf("token %q is malformed or repeated", p)
		}
		seen[p] = true
		if s.Hash != HashToken(p) || len(s.Hash) != 64 || strings.Contains(s.Hash, p) {
			t.Errorf("hash %q", s.Hash)
		}
		if s.DisplayPrefix != p[len(TokenPrefix):len(TokenPrefix)+DisplayPrefixLength] {
			t.Errorf("display prefix %q of %q", s.DisplayPrefix, p)
		}
	}
}

func TestGenerateTokenIsDeterministicForItsRandomness(t *testing.T) {
	random := bytes.Repeat([]byte{0xff}, 32)
	s, err := GenerateToken(bytes.NewReader(random))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Plaintext.Reveal(); got != "cve_"+strings.Repeat("_", 42)+"8" {
		t.Errorf("got %s", got)
	}
	if _, err := GenerateToken(bytes.NewReader(random[:5])); err == nil {
		t.Error("short randomness must fail")
	}
}

func TestWellFormedToken(t *testing.T) {
	ok := "cve_" + strings.Repeat("A", 43)
	tests := map[string]bool{
		ok: true,
		"cve_" + strings.Repeat("a-_9", 10) + "abc": true,
		"cve_" + strings.Repeat("A", 42):            false,
		"cve_" + strings.Repeat("A", 44):            false,
		"CVE_" + strings.Repeat("A", 43):            false,
		"cve_" + strings.Repeat("A", 42) + "=":      false,
		"cve_" + strings.Repeat("A", 42) + "+":      false,
		"":                                          false,
		"eyJhbGciOiJSUzI1NiJ9.e30.sig":              false,
	}
	for s, want := range tests {
		if WellFormedToken(s) != want {
			t.Errorf("WellFormedToken(%q) != %v", s, want)
		}
	}
}

func TestNeedsTouch(t *testing.T) {
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	tests := []struct {
		name string
		last *time.Time
		want bool
	}{
		{"never used", nil, true},
		{"used just now", at(time.Second), false},
		{"used 59s ago", at(59 * time.Second), false},
		{"used a minute ago", at(time.Minute), true},
		{"used an hour ago", at(time.Hour), true},
	}
	for _, tt := range tests {
		if got := (Token{LastUsedAt: tt.last}).NeedsTouch(now); got != tt.want {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
}

// The plaintext never shows in formatted output, JSON or log lines.
func TestPlaintextIsRedacted(t *testing.T) {
	s, err := GenerateToken(nil)
	if err != nil {
		t.Fatal(err)
	}
	secret := s.Plaintext.Reveal()
	core, logs := observer.New(zap.DebugLevel)
	zap.New(core).Info("created", zap.Any("secret", s), zap.Stringer("plaintext", s.Plaintext), zap.Any("p", s.Plaintext))
	data, _ := json.Marshal(s)
	outputs := []string{
		fmt.Sprintf("%v %+v %#v %s", s, s, s, s.Plaintext),
		string(data),
	}
	for _, entry := range logs.All() {
		for k, v := range entry.ContextMap() {
			outputs = append(outputs, fmt.Sprintf("%s=%v", k, v))
		}
	}
	for _, out := range outputs {
		if strings.Contains(out, secret) || strings.Contains(out, secret[len(TokenPrefix):]) {
			t.Errorf("the secret leaked: %s", out)
		}
	}
}

func TestLocale(t *testing.T) {
	for l, want := range map[Locale]bool{"en": true, "hu": true, "de": true, "fr": false, "": false, "EN": false} {
		if l.Valid() != want {
			t.Errorf("%q.Valid() != %v", l, want)
		}
	}
}

func TestNowIsMicrosecondsInUTC(t *testing.T) {
	cet := time.FixedZone("CET", 3600)
	got := Now(func() time.Time { return time.Date(2026, 11, 28, 9, 0, 0, 123456789, cet) })
	if got.Location() != time.UTC || got.Nanosecond() != 123456000 || got.Hour() != 8 {
		t.Errorf("got %v", got)
	}
}
