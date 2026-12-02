package utils

import "time"

// AddUtcNowTimeProvider provides the service clock: every call returns the current time in UTC.
//
// It must read the clock on every call. `time.Now().UTC` (a method value, without the call) would
// be bound to the instant the provider was built and return the startup time forever.
func AddUtcNowTimeProvider() func() time.Time {
	return func() time.Time { return time.Now().UTC() }
}

// AddUtcNoPointerwTimeProvider provides the clock as a pointer; every call reads timeProvider again.
func AddUtcNoPointerwTimeProvider(timeProvider func() time.Time) func() *time.Time {
	return func() *time.Time {
		t := timeProvider()
		return &t
	}
}

func IsTimeInBetween(timeToCheck time.Time, start *time.Time, end *time.Time) bool {
	switch {
	case start == nil && end == nil:
		return true
	case start == nil && end != nil && timeToCheck.Before(*end):
		return true
	case end == nil && start != nil && timeToCheck.After(*start):
		return true
	case start != nil && timeToCheck.After(*start) && end != nil && timeToCheck.Before(*end):
		return true
	}

	return false
}
