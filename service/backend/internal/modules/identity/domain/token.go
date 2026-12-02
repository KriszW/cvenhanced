package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/google/uuid"
)

// TokenPrefix starts every personal access token, so it can be recognised (and found by secret
// scanners) wherever it leaks.
const TokenPrefix = "cve_"

// tokenBytes is the token's randomness: 32 bytes, 43 base64url characters.
const tokenBytes = 32

// DisplayPrefixLength is how many characters after TokenPrefix are kept to recognise a token.
const DisplayPrefixLength = 8

// MaxTokenNameLength is the longest token name, in characters.
const MaxTokenNameLength = 100

// LastUsedResolution is how often last_used_at is written at most, per token.
const LastUsedResolution = time.Minute

var tokenFormat = regexp.MustCompile(`^cve_[A-Za-z0-9_-]{43}$`)

// Token is a personal access token as stored: never its plaintext.
type Token struct {
	ID            uuid.UUID
	OwnerID       uuid.UUID
	Name          string
	Hash          string
	DisplayPrefix string
	CreatedAt     time.Time
	LastUsedAt    *time.Time
	RevokedAt     *time.Time
}

// Active reports whether the token may be used.
func (t Token) Active() bool { return t.RevokedAt == nil }

// NeedsTouch reports whether last_used_at is due to be written at now.
func (t Token) NeedsTouch(now time.Time) bool {
	return t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= LastUsedResolution
}

// TokenSnapshot is what the audit log records of a token: never the hash or the plaintext.
type TokenSnapshot struct {
	Name          string     `json:"name"`
	DisplayPrefix string     `json:"display_prefix"`
	RevokedAt     *time.Time `json:"revoked_at"`
}

// Snapshot returns the audited fields.
func (t Token) Snapshot() TokenSnapshot {
	return TokenSnapshot{Name: t.Name, DisplayPrefix: t.DisplayPrefix, RevokedAt: t.RevokedAt}
}

// Plaintext is a token's secret. It prints as a redacted value, so a stray log line or %v cannot
// leak it; Reveal returns it, for the one answer that hands it to the owner.
type Plaintext struct{ value string }

// Reveal returns the secret.
func (p Plaintext) Reveal() string { return p.value }

// String hides the secret.
func (p Plaintext) String() string { return TokenPrefix + "[redacted]" }

// GoString hides the secret from %#v.
func (p Plaintext) GoString() string { return p.String() }

// MarshalJSON hides the secret from JSON encoders (loggers included).
func (p Plaintext) MarshalJSON() ([]byte, error) { return []byte(`"` + p.String() + `"`), nil }

// NewSecret is a freshly generated token: the plaintext (shown once), its hash and its display
// prefix (stored).
type NewSecret struct {
	Plaintext     Plaintext
	Hash          string
	DisplayPrefix string
}

// GenerateToken makes a token from random (crypto/rand.Reader when nil): TokenPrefix followed by
// 32 random bytes in base64url without padding.
func GenerateToken(random io.Reader) (NewSecret, error) {
	if random == nil {
		random = rand.Reader
	}
	b := make([]byte, tokenBytes)
	if _, err := io.ReadFull(random, b); err != nil {
		return NewSecret{}, fmt.Errorf("generate token: %w", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(b)
	plaintext := TokenPrefix + encoded
	return NewSecret{
		Plaintext:     Plaintext{value: plaintext},
		Hash:          HashToken(plaintext),
		DisplayPrefix: encoded[:DisplayPrefixLength],
	}, nil
}

// HashToken is the stored form of a token: SHA-256 of the whole token, hex. Tokens have 256 bits
// of randomness, so a fast hash is enough; lookups go by hash, never by comparing secrets.
func HashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

// WellFormedToken reports whether s looks like a token (prefix, length, alphabet), before any
// lookup.
func WellFormedToken(s string) bool { return tokenFormat.MatchString(s) }
