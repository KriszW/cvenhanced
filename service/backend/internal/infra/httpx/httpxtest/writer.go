// Package httpxtest has a recording httpx.ErrorWriter for tests.
package httpxtest

import (
	"net/http"
	"sync"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
)

// Writer records every Problem and writes {"test_reason": <reason>} with its status, a shape the
// default writer never produces, so a test can tell which writer answered.
type Writer struct {
	mu       sync.Mutex
	problems []httpx.Problem
}

func (w *Writer) WriteError(rw http.ResponseWriter, _ *http.Request, p httpx.Problem) {
	w.mu.Lock()
	w.problems = append(w.problems, p)
	w.mu.Unlock()
	httpx.WriteJSON(rw, p.Status, map[string]string{"test_reason": p.Reason})
}

// Problems returns what was written so far.
func (w *Writer) Problems() []httpx.Problem {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]httpx.Problem(nil), w.problems...)
}

// Last returns the last Problem written, and false when there was none.
func (w *Writer) Last() (httpx.Problem, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.problems) == 0 {
		return httpx.Problem{}, false
	}
	return w.problems[len(w.problems)-1], true
}
