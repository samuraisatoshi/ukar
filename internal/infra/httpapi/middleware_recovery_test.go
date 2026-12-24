package httpapi

import (
	"bufio"
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/toolerror"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func recoveryLogger() (*slog.Logger, *syncBuffer) {
	buf := &syncBuffer{}
	return slog.New(slog.NewTextHandler(buf, nil)), buf
}

func panicMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/boom", func(http.ResponseWriter, *http.Request) { panic("secret-detail") })
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "fine") })
	return mux
}

func TestRecovery_PanicYieldsMaskedJSON500AndCoreKeepsServing(t *testing.T) {
	log, logs := recoveryLogger()
	srv := httptest.NewServer(NewRecoveryMiddleware(panicMux(), log))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/boom", "application/json", nil)
	if err != nil {
		t.Fatalf("panicking request dropped the connection: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type = %q, want application/json", ct)
	}
	if got := strings.TrimSpace(string(body)); got != `{"error":"internal error"}` {
		t.Fatalf("body = %s, want the masked internal error", got)
	}
	if strings.Contains(string(body), "secret-detail") {
		t.Fatal("panic detail leaked into the response body")
	}
	out := logs.String()
	for _, want := range []string{"handler panic", "/boom", "secret-detail", "goroutine"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log missing %q:\n%s", want, out)
		}
	}

	next, err := http.Get(srv.URL + "/ok")
	if err != nil {
		t.Fatalf("server stopped serving after a panic: %v", err)
	}
	defer next.Body.Close()
	if next.StatusCode != http.StatusOK {
		t.Fatalf("follow-up status = %d, want 200", next.StatusCode)
	}
}

func TestRecovery_PanicBehindToolErrorMiddlewareYields500(t *testing.T) {
	log, _ := recoveryLogger()
	recorder := toolerror.NewRecorder(&teFakeWriter{})
	panicky := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	h := NewRecoveryMiddleware(NewToolErrorMiddleware(panicky, recorder), log)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/rbac.policy-show", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("code = %d, want 500", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"error":"internal error"}` {
		t.Fatalf("body = %s, want the masked internal error", got)
	}
}

func TestRecovery_FlusherReachesRealWriter(t *testing.T) {
	log, _ := recoveryLogger()
	var sawFlusher bool
	h := NewRecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f, ok := w.(http.Flusher)
		sawFlusher = ok
		if !ok {
			return
		}
		_, _ = io.WriteString(w, "data: 1\n\n")
		f.Flush()
	}), log)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tools/agent.receive", nil))
	if !sawFlusher {
		t.Fatal("handler did not receive an http.Flusher through the recovery wrapper")
	}
	if !rec.Flushed {
		t.Fatal("Flush did not reach the underlying writer")
	}
}

// Production order (main.go): recovery outermost, ToolErrorMiddleware inside it.
func TestRecovery_ComposedWithToolErrorKeepsFlusherOnAgentReceive(t *testing.T) {
	log, _ := recoveryLogger()
	var gotFlusher bool
	recorder := toolerror.NewRecorder(&teFakeWriter{})
	h := NewRecoveryMiddleware(NewToolErrorMiddleware(flusherProbeHandler(&gotFlusher), recorder), log)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tools/agent.receive", nil))
	if !gotFlusher {
		t.Fatal("agent.receive lost http.Flusher through Recovery(ToolErrorMiddleware(...))")
	}
}

func TestRecovery_ResponseControllerFlushReachesRealWriter(t *testing.T) {
	log, _ := recoveryLogger()
	h := NewRecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = http.NewResponseController(w).Flush()
	}), log)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if !rec.Flushed {
		t.Fatal("ResponseController.Flush did not reach the underlying writer via Unwrap")
	}
}

// bareWriter deliberately does not implement http.Flusher.
type bareWriter struct{ h http.Header }

func (b *bareWriter) Header() http.Header         { return b.h }
func (b *bareWriter) Write(p []byte) (int, error) { return len(p), nil }
func (b *bareWriter) WriteHeader(int)             {}

func TestRecovery_DoesNotAdvertiseFlusherTheRealWriterLacks(t *testing.T) {
	log, _ := recoveryLogger()
	var sawFlusher bool
	h := NewRecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, sawFlusher = w.(http.Flusher)
	}), log)

	h.ServeHTTP(&bareWriter{h: http.Header{}}, httptest.NewRequest(http.MethodGet, "/x", nil))
	if sawFlusher {
		t.Fatal("wrapper advertised http.Flusher over a writer that cannot flush")
	}
}

// A streamed event must reach the client while the handler is still running.
func TestRecovery_StreamingEventArrivesBeforeHandlerReturns(t *testing.T) {
	log, _ := recoveryLogger()
	release := make(chan struct{})
	srv := httptest.NewServer(NewRecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f, ok := w.(http.Flusher)
		if !ok {
			return
		}
		_, _ = io.WriteString(w, "data: first\n\n")
		f.Flush()
		<-release
	}), log))
	defer srv.Close()
	defer close(release)

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(srv.URL + "/tools/agent.receive")
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	defer resp.Body.Close()
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "data: first" {
		t.Fatalf("first event = %q, err = %v; Flush did not stream through the wrapper", line, err)
	}
}

func TestRecovery_PanicAfterResponseStartedAbortsWithoutWriting500(t *testing.T) {
	starters := map[string]func(http.ResponseWriter){
		"WriteHeader": func(w http.ResponseWriter) { w.WriteHeader(http.StatusAccepted) },
		"Write":       func(w http.ResponseWriter) { _, _ = io.WriteString(w, "partial") },
		"Flush":       func(w http.ResponseWriter) { w.(http.Flusher).Flush() },
	}
	for name, start := range starters {
		t.Run(name, func(t *testing.T) {
			log, logs := recoveryLogger()
			h := NewRecoveryMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				start(w)
				panic("mid-stream")
			}), log)

			rec := httptest.NewRecorder()
			var got any
			func() {
				defer func() { got = recover() }()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
			}()
			if got != http.ErrAbortHandler {
				t.Fatalf("recovered = %v, want http.ErrAbortHandler to abort the started response", got)
			}
			if strings.Contains(rec.Body.String(), "internal error") || rec.Code == http.StatusInternalServerError {
				t.Fatalf("a 500 was written over a started response: code=%d body=%q", rec.Code, rec.Body.String())
			}
			if !strings.Contains(logs.String(), "mid-stream") {
				t.Fatalf("panic was not logged before aborting:\n%s", logs.String())
			}
		})
	}
}

func TestRecovery_ErrAbortHandlerPropagatesUnlogged(t *testing.T) {
	log, logs := recoveryLogger()
	h := NewRecoveryMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}), log)

	rec := httptest.NewRecorder()
	var got any
	func() {
		defer func() { got = recover() }()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	}()
	if got != http.ErrAbortHandler {
		t.Fatalf("recovered = %v, want http.ErrAbortHandler re-panicked", got)
	}
	if rec.Body.Len() != 0 || logs.String() != "" {
		t.Fatalf("abort must be silent: body=%q log=%q", rec.Body.String(), logs.String())
	}
}

func TestRecovery_NoPanicPassesThroughUntouched(t *testing.T) {
	log, logs := recoveryLogger()
	h := NewRecoveryMiddleware(statusHandler(http.StatusTeapot, "tea"), log)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusTeapot || rec.Body.String() != "tea" || logs.String() != "" {
		t.Fatalf("pass-through altered: code=%d body=%q log=%q", rec.Code, rec.Body.String(), logs.String())
	}
}

func TestNewRecoveryMiddleware_NilNextReturnsNil(t *testing.T) {
	if got := NewRecoveryMiddleware(nil, nil); got != nil {
		t.Fatalf("nil next must be returned unchanged, got %v", got)
	}
}
