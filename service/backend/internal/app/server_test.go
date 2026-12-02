package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"go.uber.org/zap"
)

// serveForTest runs handler on a free local port with the given stop timeout.
func serveForTest(t *testing.T, handler http.Handler, stopTimeout time.Duration) (*httpServer, string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := newHTTPServer(handler, zap.NewNop(), 0, stopTimeout)
	s.serve(listener, func() { t.Error("the server failed") })
	t.Cleanup(func() { _ = s.server.Close() })
	return s, "http://" + listener.Addr().String()
}

type answer struct {
	status int
	err    error
}

func getAsync(url string) <-chan answer {
	out := make(chan answer, 1)
	go func() {
		resp, err := http.Get(url)
		if err != nil {
			out <- answer{err: err}
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		out <- answer{status: resp.StatusCode}
	}()
	return out
}

// A request in flight when the service stops (an AI call) finishes and is answered; the stop
// waits for it.
func TestStopLetsARequestInFlightFinish(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	causes := make(chan error, 1)
	s, url := serveForTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		causes <- context.Cause(r.Context())
		w.WriteHeader(http.StatusOK)
	}), 4*time.Second)
	got := getAsync(url)
	<-started
	time.AfterFunc(200*time.Millisecond, func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	begin := time.Now()
	if err := s.stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if a := <-got; a.err != nil || a.status != http.StatusOK {
		t.Errorf("the request in flight: %+v", a)
	}
	if cause := <-causes; cause != nil {
		t.Errorf("the request was cancelled: %v", cause)
	}
	if elapsed := time.Since(begin); elapsed < 150*time.Millisecond || elapsed > 2*time.Second {
		t.Errorf("stop took %s", elapsed)
	}
}

// A request that outlives the drain is cancelled (its context ends with ErrStopping), still gets
// its answer, and the stop returns before the reserve that the later stop hooks need.
func TestStopCancelsARequestThatOutlivesTheDrain(t *testing.T) {
	const timeout = time.Second // reserve 250 ms, cancel grace 125 ms
	started := make(chan struct{})
	causes := make(chan error, 1)
	s, url := serveForTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		causes <- context.Cause(r.Context())
		w.WriteHeader(http.StatusServiceUnavailable)
	}), timeout)
	got := getAsync(url)
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	begin := time.Now()
	if err := s.stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	elapsed := time.Since(begin)
	if cause := <-causes; !errors.Is(cause, ErrStopping) {
		t.Errorf("cause %v", cause)
	}
	if a := <-got; a.err != nil || a.status != http.StatusServiceUnavailable {
		t.Errorf("the cancelled request was not answered: %+v", a)
	}
	if elapsed < timeout-drainReserve(timeout)-100*time.Millisecond || elapsed > timeout-drainReserve(timeout)+cancelGrace(drainReserve(timeout)) {
		t.Errorf("stop took %s", elapsed)
	}
	if resp, err := http.Get(url); err == nil {
		_ = resp.Body.Close()
		t.Error("the stopped server still takes requests")
	}
}

// A handler that ignores its cancelled context does not hold the shutdown: its connection is
// closed after the grace.
func TestStopClosesWhatIgnoresTheCancel(t *testing.T) {
	const timeout = 600 * time.Millisecond
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	s, url := serveForTest(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(started)
		<-release
	}), timeout)
	got := getAsync(url)
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_ = s.stop(ctx)
	if ctx.Err() != nil {
		t.Error("the stop used up the whole timeout")
	}
	if a := <-got; a.err == nil {
		t.Errorf("the connection was not closed: %+v", a)
	}
}

func TestTheReserve(t *testing.T) {
	for _, tt := range []struct{ timeout, reserve, grace time.Duration }{
		{120 * time.Second, 15 * time.Second, 5 * time.Second},
		{40 * time.Second, 10 * time.Second, 5 * time.Second},
		{10 * time.Second, 2500 * time.Millisecond, 1250 * time.Millisecond},
	} {
		if r := drainReserve(tt.timeout); r != tt.reserve || cancelGrace(r) != tt.grace {
			t.Errorf("%s: reserve %s, grace %s", tt.timeout, r, cancelGrace(r))
		}
	}
}
