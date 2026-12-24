package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// groomingValidateBudget stays under the MCP proxy's five-minute header wait,
// so the timeout answer reaches the caller before the proxy gives up.
const groomingValidateBudget = 4 * time.Minute

// docSummarizeBudget covers two model calls of 90 s (the retry on a bad answer) and 10 s for
// the source and the answer. It stays under the proxy's five-minute header wait (CD-DOC-SUMMARIZE-TOOL-D1).
const docSummarizeBudget = 190 * time.Second

// memoryToolBudget covers the embedding calls of memory.audit and memory.index-rebuild: four passes over the memories,
// each in batches of 32. It is at least two embedding timeouts and under the proxy's five-minute header wait.
// A test in the composition root ties it to the timeout of one embedding request (CD-MEMORY-MCP-TOOL-D1).
const memoryToolBudget = 120 * time.Second

// responseBudgetGrace leaves room after the budget to write the timeout answer.
const responseBudgetGrace = 15 * time.Second

// ModelBackedRouteBudgets lists the routes that chain several model calls and
// so need longer than the server-wide response limit (CD-GROOMING-VALIDATE-WRITE-DEADLINE).
func ModelBackedRouteBudgets() map[string]time.Duration {
	return map[string]time.Duration{
		"/tools/kanban.grooming-validate": groomingValidateBudget,
		"/tools/doc.summarize":            docSummarizeBudget,
		"/tools/memory.audit":             memoryToolBudget,
		"/tools/memory.index-rebuild":     memoryToolBudget,
	}
}

// ResponseBudgetMiddleware gives each listed route its own response budget: the
// write deadline is extended past the server-wide limit and the handler is
// bounded by the budget. Other routes pass through untouched.
type ResponseBudgetMiddleware struct {
	next    http.Handler
	budgets map[string]time.Duration
}

// NewResponseBudgetMiddleware returns next unchanged when there is nothing to
// budget, so it never blocks the server from starting.
func NewResponseBudgetMiddleware(next http.Handler, budgets map[string]time.Duration) http.Handler {
	if next == nil || len(budgets) == 0 {
		return next
	}
	return &ResponseBudgetMiddleware{next: next, budgets: budgets}
}

// ServeHTTP must sit outermost: only the connection's own writer accepts a new
// write deadline, and the wrappers inside it do not forward that call.
func (m *ResponseBudgetMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	budget, ok := m.budgets[r.URL.Path]
	if !ok {
		m.next.ServeHTTP(w, r)
		return
	}

	deadline := time.Now().Add(budget + responseBudgetGrace)
	if err := http.NewResponseController(w).SetWriteDeadline(deadline); err != nil {
		slog.WarnContext(r.Context(), "response budget: write deadline not extended, the server-wide limit still applies",
			"path", r.URL.Path, "err", err)
	}

	ctx, cancel := context.WithTimeout(r.Context(), budget)
	defer cancel()

	rec := &budgetRecorder{header: http.Header{}, code: http.StatusOK}
	m.next.ServeHTTP(rec, r.WithContext(ctx))

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		slog.WarnContext(r.Context(), "response budget exceeded", "path", r.URL.Path, "budget", budget.String())
		// WriteError masks 5xx text; this message carries no internals, so the caller gets it as is.
		httputil.WriteJSON(w, http.StatusGatewayTimeout, map[string]string{"error": fmt.Sprintf(
			"%s exceeded its %s response limit while waiting for the model; anything it already saved (such as gates) stays saved, so check the card and call it again",
			toolNameFromPath(r.URL.Path), budget)})
		return
	}
	rec.flushTo(w)
}

// budgetRecorder holds a budgeted response back until the handler finishes, so
// a late answer can be replaced by the timeout answer.
type budgetRecorder struct {
	header http.Header
	buf    bytes.Buffer
	code   int
	wrote  bool
}

func (b *budgetRecorder) Header() http.Header { return b.header }

func (b *budgetRecorder) WriteHeader(code int) {
	if !b.wrote {
		b.code = code
		b.wrote = true
	}
}

func (b *budgetRecorder) Write(p []byte) (int, error) {
	b.wrote = true
	return b.buf.Write(p)
}

func (b *budgetRecorder) flushTo(w http.ResponseWriter) {
	dst := w.Header()
	for k, v := range b.header {
		dst[k] = v
	}
	w.WriteHeader(b.code)
	w.Write(b.buf.Bytes()) //nolint:errcheck
}
