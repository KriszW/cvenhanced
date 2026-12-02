package profession

import (
	"testing"
	"time"
)

func TestParsePosted(t *testing.T) {
	cet := time.FixedZone("CET", 3600)
	tests := []struct {
		in   string
		now  time.Time
		want time.Time
		ok   bool
	}{
		// Budapest's today, also just after its midnight (still yesterday in UTC).
		{"Ma 00:10", time.Date(2026, 11, 28, 0, 30, 0, 0, cet), time.Date(2026, 11, 27, 23, 10, 0, 0, time.UTC), true},
		{"Tegnap 16:55", time.Date(2026, 11, 28, 11, 0, 0, 0, cet), time.Date(2026, 11, 27, 15, 55, 0, 0, time.UTC), true},
		// A day without a year is in the last twelve months.
		{"December 31.", time.Date(2027, 1, 2, 9, 0, 0, 0, cet), time.Date(2026, 12, 30, 23, 0, 0, 0, time.UTC), true},
		{"Július 1.", time.Date(2026, 11, 28, 9, 0, 0, 0, cet), time.Date(2026, 6, 30, 22, 0, 0, 0, time.UTC), true}, // summer time
		{"2025. December 3.", time.Date(2026, 11, 28, 9, 0, 0, 0, cet), time.Date(2025, 12, 2, 23, 0, 0, 0, time.UTC), true},
		{"Holnap 10:00", time.Date(2026, 11, 28, 9, 0, 0, 0, cet), time.Time{}, false},
		{"Smarch 3.", time.Date(2026, 11, 28, 9, 0, 0, 0, cet), time.Time{}, false},
		{"", time.Date(2026, 11, 28, 9, 0, 0, 0, cet), time.Time{}, false},
	}
	for _, tt := range tests {
		got, ok := parsePosted(tt.in, tt.now)
		if ok != tt.ok || !got.Equal(tt.want) {
			t.Errorf("%q: %v %v, want %v %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}
