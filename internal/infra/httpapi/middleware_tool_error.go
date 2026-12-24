package httpapi

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/toolerror"
)

// toolErrorBodyCap bounds how much of an error body is persisted — enough
// for a useful message, never enough to make the telemetry table itself a
// growth risk (mirrors the intent of oracle_misses' bounded ListMisses).
const toolErrorBodyCap = 500

// ToolErrorMiddleware wraps an HTTP handler: for every /tools/* request that
// responds with status>=400, it fires an async Recorder.Record with the
// tool name (from the path) and a capped error message — never blocking or
// altering the original response (CD-ORACLE-ERROR-CONSULT). Every other
// path (/health, /a2a/*, /swarm/*, /ui/*, /v1/*) passes through untouched.
type ToolErrorMiddleware struct {
	next     http.Handler
	recorder *toolerror.Recorder
}

// NewToolErrorMiddleware returns the middleware. Returns next unchanged when
// next or recorder is nil — fail-open, never blocks the server from starting.
func NewToolErrorMiddleware(next http.Handler, recorder *toolerror.Recorder) http.Handler {
	if next == nil || recorder == nil {
		return next
	}
	return &ToolErrorMiddleware{next: next, recorder: recorder}
}

// toolErrorStreamingExemptPaths lists /tools/* routes that are long-lived
// SSE streams rather than buffered JSON responses. responseRecorder embeds
// the http.ResponseWriter interface (not the concrete type), so Go never
// promotes Flush() onto it — wrapping these routes made every connection to
// them fail immediately with "streaming unsupported" (regression against
// CD-756's A2A idle-wake path, found via CD-A2A-RECEIVE-SSE-MIDDLEWARE-BYPASS).
// Every other /tools/* route returns a normal bufferable JSON body and must
// keep going through the recorder so oracle.tool-error-report stays accurate.
var toolErrorStreamingExemptPaths = map[string]bool{
	"/tools/agent.receive": true,
}

func (m *ToolErrorMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/tools/") || toolErrorStreamingExemptPaths[r.URL.Path] {
		m.next.ServeHTTP(w, r)
		return
	}

	rec := &responseRecorder{ResponseWriter: w, buf: &bytes.Buffer{}, code: http.StatusOK}
	m.next.ServeHTTP(rec, r)

	body := rec.buf.Bytes()
	if rec.code >= 400 {
		msg := string(body)
		if len(msg) > toolErrorBodyCap {
			msg = msg[:toolErrorBodyCap]
		}
		m.recorder.Record(toolNameFromPath(r.URL.Path), r.Header.Get("X-Ukar-Workspace"), rec.code, msg)
	}

	w.WriteHeader(rec.code)
	w.Write(body) //nolint:errcheck
}
