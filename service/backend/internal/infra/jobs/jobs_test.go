package jobs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestLoopRunsRepeatedlyUntilCancelled(t *testing.T) {
	var runs atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Loop(ctx, Job{Name: "test.tick", Interval: time.Millisecond, Run: func(context.Context) error {
			if runs.Add(1) == 3 {
				cancel()
			}
			return nil
		}}, zap.NewNop())
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("loop did not stop after cancel")
	}
	if n := runs.Load(); n < 3 {
		t.Errorf("runs = %d, want >= 3", n)
	}
}

func TestLoopKeepsRunningAfterAFailedRun(t *testing.T) {
	var runs atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Loop(ctx, Job{Name: "test.fail", Interval: time.Millisecond, Run: func(context.Context) error {
		runs.Add(1)
		return errors.New("boom")
	}}, zap.NewNop())

	deadline := time.Now().Add(5 * time.Second)
	for runs.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if runs.Load() < 2 {
		t.Fatal("job was not retried after failing")
	}
}

func TestRunOnceReturnsTheJobError(t *testing.T) {
	want := errors.New("boom")
	if err := RunOnce(context.Background(), Job{Name: "test.once", Run: func(context.Context) error { return want }}, zap.NewNop()); !errors.Is(err, want) {
		t.Errorf("err = %v", err)
	}
}
