package hosting

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
)

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// The old version finishes what it started during a deploy: stopping closes the
// listener at once, then waits for the request in flight.
func TestStoppingWaitsForARequestInFlightAndRefusesNewOnes(t *testing.T) {
	port := freePort(t)
	address := "127.0.0.1:" + strconv.Itoa(port)
	entered, release := make(chan struct{}), make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusAccepted)
	})
	config := &configuration.Config{}
	config.Manifest.MetaData.Port = port

	app := fxtest.New(t,
		fx.Supply(zap.NewNop(), config),
		fx.Provide(func() http.Handler { return handler }),
		fx.Invoke(StartHTTPServer),
	)
	app.RequireStart()

	status := make(chan int, 1)
	go func() {
		response, err := http.Get("http://" + address)
		if err != nil {
			status <- 0
			return
		}
		defer response.Body.Close()
		status <- response.StatusCode
	}()
	<-entered

	stopped := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		stopped <- app.Stop(ctx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		connection, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err != nil {
			break
		}
		connection.Close()
		if time.Now().After(deadline) {
			t.Fatal("still accepting connections while stopping")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case err := <-stopped:
		t.Fatalf("stopped with a request in flight: %v", err)
	default:
	}

	close(release)
	if got := <-status; got != http.StatusAccepted {
		t.Errorf("status = %d, want %d", got, http.StatusAccepted)
	}
	if err := <-stopped; err != nil {
		t.Errorf("stop: %v", err)
	}
}
