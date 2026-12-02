package notifications

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/migrationrules"
	notificationsstore "github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications/store"
)

type namedSender string

func (s namedSender) Channel() string                      { return string(s) }
func (s namedSender) Send(context.Context, Delivery) error { return nil }

func TestMigrationsFollowTheExpandContractRules(t *testing.T) {
	migrationrules.Check(t, ".", nil)
	if s := Migrations(); s.Name != MigrationName || !s.Shared {
		t.Errorf("source = %+v", s)
	}
}

func TestErrorCode(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		code      string
		permanent bool
	}{
		{"temporary", Temporary("rate_limited", errors.New("429 for user@example.com")), "rate_limited", false},
		{"permanent", Permanent("no_address", nil), "no_address", true},
		{"wrapped", fmt.Errorf("send: %w", Permanent("bounced", nil)), "bounced", true},
		{"free text code is not stored", Temporary("Hello Alice, your bottle is low", nil), "invalid_code", false},
		{"plain error", errors.New("smtp: 550 mailbox for alice@example.com full: 'Your bottle is low'"), "error", false},
		{"timeout", fmt.Errorf("send: %w", context.DeadlineExceeded), "timeout", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, permanent := errorCode(tt.err)
			if code != tt.code || permanent != tt.permanent {
				t.Errorf("errorCode = %q, %v; want %q, %v", code, permanent, tt.code, tt.permanent)
			}
		})
	}
}

func TestBackoff(t *testing.T) {
	d := &Dispatcher{cfg: DeliveryConfig{RetryBase: 30 * time.Second, RetryMax: 5 * time.Minute}.withDefaults()}
	tests := []struct {
		attempt int
		want    time.Duration
	}{{1, 30 * time.Second}, {2, time.Minute}, {3, 2 * time.Minute}, {4, 4 * time.Minute}, {5, 5 * time.Minute}, {40, 5 * time.Minute}}
	for _, tt := range tests {
		if got := d.backoff(tt.attempt); got != tt.want {
			t.Errorf("backoff(%d) = %v, want %v", tt.attempt, got, tt.want)
		}
	}
}

func TestChannelEnabled(t *testing.T) {
	typ := Type{Name: "dispenser.bottle_low", DefaultChannels: []string{"email"}}
	tests := []struct {
		name    string
		channel string
		prefs   []notificationsstore.TypePreferencesRow
		want    bool
	}{
		{"default on", "email", nil, true},
		{"default off", "push", nil, false},
		{"switched off", "email", []notificationsstore.TypePreferencesRow{{Channel: "email", Enabled: false}}, false},
		{"switched on", "push", []notificationsstore.TypePreferencesRow{{Channel: "push", Enabled: true}}, true},
		{"other channel's choice", "email", []notificationsstore.TypePreferencesRow{{Channel: "push", Enabled: false}}, true},
	}
	for _, tt := range tests {
		if got := channelEnabled(typ, tt.channel, tt.prefs); got != tt.want {
			t.Errorf("%s: %v", tt.name, got)
		}
	}
}

func TestNewNotifierValidates(t *testing.T) {
	tests := []struct {
		name    string
		types   []Type
		senders []Sender
		want    string
	}{
		{"ok", []Type{{Name: "a.b"}}, []Sender{namedSender("email"), namedSender("push")}, ""},
		{"duplicate type", []Type{{Name: "a.b"}, {Name: "a.b"}}, nil, "registered twice"},
		{"unnamed type", []Type{{}}, nil, "needs a name"},
		{"duplicate channel", nil, []Sender{namedSender("email"), namedSender("email")}, "registered twice"},
	}
	for _, tt := range tests {
		_, err := NewNotifier(tt.types, tt.senders, time.Now)
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: err = %v", tt.name, err)
		}
	}
}

// Invalid notifications are rejected before the database is touched (tx is nil).
func TestNotifyValidates(t *testing.T) {
	n, err := NewNotifier([]Type{{Name: "dispenser.bottle_low"}}, nil, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		note Notification
		want string
	}{
		{"unknown type", Notification{UserID: "u", Type: "x.y", Title: "t"}, "unknown type"},
		{"no user", Notification{Type: "dispenser.bottle_low", Title: "t"}, "needs a user"},
		{"no title", Notification{UserID: "u", Type: "dispenser.bottle_low"}, "title"},
		{"foreign link", Notification{UserID: "u", Type: "dispenser.bottle_low", Title: "t", Link: "https://evil.example"}, "same-origin"},
		{"protocol-relative link", Notification{UserID: "u", Type: "dispenser.bottle_low", Title: "t", Link: "//evil.example"}, "same-origin"},
		{"unencodable data", Notification{UserID: "u", Type: "dispenser.bottle_low", Title: "t", Data: func() {}}, "encode"},
	}
	for _, tt := range tests {
		if _, err := n.Notify(context.Background(), nil, tt.note); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
	}
}
