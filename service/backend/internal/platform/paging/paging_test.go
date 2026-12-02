package paging

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

func TestCursorRoundTrip(t *testing.T) {
	c := Cursor{Time: time.Date(2026, 11, 28, 9, 15, 0, 123456000, time.UTC), ID: uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41")}
	got, err := Decode(c.Encode())
	if err != nil || !got.Time.Equal(c.Time) || got.ID != c.ID {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestDecodeRejects(t *testing.T) {
	b64 := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	tests := map[string]string{
		"not base64":       "%%%",
		"empty":            "",
		"other version":    b64("2|2026-11-28T09:15:00Z|0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41"),
		"missing parts":    b64("1|2026-11-28T09:15:00Z"),
		"bad time":         b64("1|yesterday|0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41"),
		"bad id":           b64("1|2026-11-28T09:15:00Z|42"),
		"too many parts":   b64("1|2026-11-28T09:15:00Z|0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41|x"),
		"padding is wrong": b64("1|2026-11-28T09:15:00Z|0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41") + "==",
	}
	for name, s := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode(s); err == nil {
				t.Errorf("Decode(%q) accepted", s)
			}
		})
	}
}

func TestParse(t *testing.T) {
	ptr := func(i int) *int { return &i }
	valid := Cursor{Time: time.Now().UTC(), ID: uuid.New()}.Encode()
	bad := "nope"
	tests := []struct {
		name   string
		limit  *int
		before *string
		want   int
		cursor bool
		err    bool
	}{
		{"defaults", nil, nil, DefaultLimit, false, false},
		{"limit", ptr(5), nil, 5, false, false},
		{"limit clamped up", ptr(0), nil, 1, false, false},
		{"limit clamped down", ptr(1000), nil, MaxLimit, false, false},
		{"cursor", nil, &valid, DefaultLimit, true, false},
		{"unreadable cursor", nil, &bad, 0, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := Parse(tt.limit, tt.before)
			if tt.err {
				var apiErr *apierrors.Error
				if !errors.As(err, &apiErr) || apiErr.Entry != apierrors.ValidationFailed {
					t.Fatalf("got %v", err)
				}
				return
			}
			if err != nil || req.Limit != tt.want || (req.Before != nil) != tt.cursor {
				t.Errorf("got %+v %v", req, err)
			}
		})
	}
}

func TestPage(t *testing.T) {
	key := func(i int) Cursor { return Cursor{Time: time.Unix(int64(i), 0).UTC(), ID: uuid.Nil} }
	items, next := Page([]int{5, 4, 3}, 2, key)
	if len(items) != 2 || next == nil {
		t.Fatalf("got %v %v", items, next)
	}
	if c, err := Decode(*next); err != nil || !c.Time.Equal(time.Unix(4, 0)) {
		t.Errorf("next cursor %+v %v points after the last item", c, err)
	}
	if items, next := Page([]int{5, 4}, 2, key); len(items) != 2 || next != nil {
		t.Errorf("last page: %v %v", items, next)
	}
	if items, next := Page([]int(nil), 2, key); len(items) != 0 || next != nil {
		t.Errorf("empty: %v %v", items, next)
	}
}
