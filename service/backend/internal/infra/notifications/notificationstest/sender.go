// Package notificationstest has a test double for notifications.Sender. Tests only.
package notificationstest

import (
	"context"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
)

// Sender records deliveries. Fail decides per delivery whether to return an error (nil: always
// succeed); Delay makes each send take that long (to overlap concurrent runs).
type Sender struct {
	ChannelName string
	Fail        func(d notifications.Delivery) error
	Delay       time.Duration

	mu   sync.Mutex
	sent []notifications.Delivery
}

func NewSender(channel string) *Sender { return &Sender{ChannelName: channel} }

func (s *Sender) Channel() string { return s.ChannelName }

func (s *Sender) Send(ctx context.Context, d notifications.Delivery) error {
	if s.Delay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.Delay):
		}
	}
	s.mu.Lock()
	fail := s.Fail
	s.mu.Unlock()
	if fail != nil {
		if err := fail(d); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, d)
	return nil
}

// SetFail replaces Fail safely while the sender is in use.
func (s *Sender) SetFail(fn func(d notifications.Delivery) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Fail = fn
}

// Sent returns the successful deliveries so far.
func (s *Sender) Sent() []notifications.Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]notifications.Delivery(nil), s.sent...)
}
