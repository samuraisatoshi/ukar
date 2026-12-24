package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync/atomic"
)

// RecoveryMiddleware turns a handler panic into a masked 500 plus one log
// entry with the stack, so a bad request cannot drop the connection.
type RecoveryMiddleware struct {
	next http.Handler
	log  *slog.Logger
}

// NewRecoveryMiddleware wraps next; a nil logger falls back to slog.Default().
func NewRecoveryMiddleware(next http.Handler, log *slog.Logger) http.Handler {
	if next == nil {
		return next
	}
	if log == nil {
		log = slog.Default()
	}
	return &RecoveryMiddleware{next: next, log: log}
}

func (m *RecoveryMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	guarded, guard := guardWriter(w)
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
			panic(rec)
		}
		m.log.Error("handler panic", "method", r.Method, "path", r.URL.Path,
			"panic", fmt.Sprint(rec), "stack", string(debug.Stack()))
		if guard.started.Load() {
			panic(http.ErrAbortHandler)
		}
		w.Header().Del("Content-Length")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}()
	m.next.ServeHTTP(guarded, r)
}

// panicGuardWriter records whether the response has started, since a 500
// cannot replace a status line that is already on the wire.
type panicGuardWriter struct {
	http.ResponseWriter
	started atomic.Bool
}

func (g *panicGuardWriter) WriteHeader(code int) {
	if code >= http.StatusOK {
		g.started.Store(true)
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *panicGuardWriter) Write(b []byte) (int, error) {
	g.started.Store(true)
	return g.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the real writer.
func (g *panicGuardWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

// flushGuardWriter is returned only when the real writer can flush, so a
// handler's w.(http.Flusher) check answers exactly as it would unwrapped.
type flushGuardWriter struct{ *panicGuardWriter }

func (f flushGuardWriter) Flush() {
	f.started.Store(true)
	f.ResponseWriter.(http.Flusher).Flush()
}

func guardWriter(w http.ResponseWriter) (http.ResponseWriter, *panicGuardWriter) {
	g := &panicGuardWriter{ResponseWriter: w}
	if _, ok := w.(http.Flusher); ok {
		return flushGuardWriter{g}, g
	}
	return g, g
}
