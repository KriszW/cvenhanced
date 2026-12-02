package utils

import (
	"testing"
	"time"
)

// The provider reads the clock on every call. In v0.1.0 it returned the method value
// time.Now().UTC, bound to the instant it was built, so every call gave the startup time.
func TestUtcNowTimeProviderReadsTheClockOnEveryCall(t *testing.T) {
	now := AddUtcNowTimeProvider()
	built := time.Now().Round(0) // wall clock only
	for !time.Now().Round(0).After(built) {
		// wait (without sleeping) until the wall clock has moved past the provider's construction
	}
	before := time.Now().Round(0)

	got := now()
	if got.Before(before) {
		t.Fatalf("now() = %v, before the call at %v: the provider returns the time it was built", got, before)
	}
	if got.Location() != time.UTC {
		t.Errorf("now() is in %v, want UTC", got.Location())
	}
	if later := now(); later.Before(got) {
		t.Errorf("second call %v is before the first %v", later, got)
	}

	if p := AddUtcNoPointerwTimeProvider(now)(); p.Before(before) || p.Location() != time.UTC {
		t.Errorf("pointer provider = %v, want UTC at or after %v", *p, before)
	}
}
