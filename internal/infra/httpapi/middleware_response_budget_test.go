package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The test server's write limit is far shorter than the slow handler, which
// stands in for the real one-minute limit against a slow model.
const (
	budgetTestWriteLimit  = 100 * time.Millisecond
	budgetTestSlowHandler = 400 * time.Millisecond
)

func newBudgetTestServer(t *testing.T, budgets map[string]time.Duration, inner http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(NewResponseBudgetMiddleware(inner, budgets))
	srv.Config.WriteTimeout = budgetTestWriteLimit
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

func budgetSlowHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/fast" {
			time.Sleep(budgetTestSlowHandler)
		}
		w.Header().Set("X-Budget-Test", "kept")
		io.WriteString(w, "done") //nolint:errcheck
	})
}

func budgetGet(t *testing.T, url string) (*http.Response, string, error) {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp, string(body), err
}

func TestResponseBudget_SlowBudgetedRouteStillAnswers(t *testing.T) {
	srv := newBudgetTestServer(t, map[string]time.Duration{"/slow": 5 * time.Second}, budgetSlowHandler())

	resp, body, err := budgetGet(t, srv.URL+"/slow")
	if err != nil {
		t.Fatalf("a budgeted route that outlasts the server write limit must still answer, got: %v", err)
	}
	if resp.StatusCode != http.StatusOK || body != "done" {
		t.Fatalf("want 200 done, got %d %q", resp.StatusCode, body)
	}
	if got := resp.Header.Get("X-Budget-Test"); got != "kept" {
		t.Fatalf("handler header lost on flush: %q", got)
	}
}

func TestResponseBudget_ExceededBudgetAnswers504NamingTheLimit(t *testing.T) {
	blocked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		io.WriteString(w, "partial") //nolint:errcheck
	})
	srv := newBudgetTestServer(t, map[string]time.Duration{"/tools/kanban.grooming-validate": 200 * time.Millisecond}, blocked)

	start := time.Now()
	resp, body, err := budgetGet(t, srv.URL+"/tools/kanban.grooming-validate")
	if err != nil {
		t.Fatalf("an exceeded budget must answer, not drop the connection: %v", err)
	}
	if resp.StatusCode != http.StatusGatewayTimeout {
		t.Fatalf("want 504, got %d %q", resp.StatusCode, body)
	}
	for _, want := range []string{"200ms", "kanban.grooming-validate"} {
		if !strings.Contains(body, want) {
			t.Fatalf("timeout answer must name %q, got %q", want, body)
		}
	}
	if strings.Contains(body, "partial") {
		t.Fatalf("the late answer must be replaced, got %q", body)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("answered after %s, the budget was 200ms", elapsed)
	}
}

func TestResponseBudget_OrdinaryRouteKeepsServerLimit(t *testing.T) {
	srv := newBudgetTestServer(t, map[string]time.Duration{"/slow": 5 * time.Second}, budgetSlowHandler())

	if _, body, err := budgetGet(t, srv.URL+"/fast"); err != nil || body != "done" {
		t.Fatalf("control: a fast ordinary route must answer, got %q %v", body, err)
	}
	if _, body, err := budgetGet(t, srv.URL+"/other"); err == nil {
		t.Fatalf("an unlisted route that outlasts the server write limit must still be cut off, got %q", body)
	}
}

func TestResponseBudget_PassesStatusAndBodyThrough(t *testing.T) {
	unprocessable := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		io.WriteString(w, `{"error":"nope"}`) //nolint:errcheck
	})
	srv := newBudgetTestServer(t, map[string]time.Duration{"/b": time.Second}, unprocessable)

	resp, body, err := budgetGet(t, srv.URL+"/b")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusUnprocessableEntity || body != `{"error":"nope"}` {
		t.Fatalf("want 422 and the same body, got %d %q", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type lost: %q", ct)
	}
}

func TestResponseBudget_HandlerContextCarriesTheBudget(t *testing.T) {
	var remaining time.Duration
	var hasDeadline bool
	probe := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dl, ok := r.Context().Deadline()
		hasDeadline, remaining = ok, time.Until(dl)
	})
	srv := newBudgetTestServer(t, map[string]time.Duration{"/b": 3 * time.Second}, probe)

	if _, _, err := budgetGet(t, srv.URL+"/b"); err != nil {
		t.Fatal(err)
	}
	if !hasDeadline || remaining <= 0 || remaining > 3*time.Second {
		t.Fatalf("handler context must carry the 3s budget, got deadline=%v remaining=%s", hasDeadline, remaining)
	}
}

type budgetMarkerHandler struct{}

func (*budgetMarkerHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

func TestResponseBudget_NothingToBudgetReturnsNextUnchanged(t *testing.T) {
	next := &budgetMarkerHandler{}
	if got := NewResponseBudgetMiddleware(next, nil); got != http.Handler(next) {
		t.Fatalf("no budgets must return next itself, got %T", got)
	}
	if got := NewResponseBudgetMiddleware(next, map[string]time.Duration{}); got != http.Handler(next) {
		t.Fatalf("empty budgets must return next itself, got %T", got)
	}
	if NewResponseBudgetMiddleware(nil, map[string]time.Duration{"/b": time.Second}) != nil {
		t.Fatal("nil next must stay nil")
	}
}

func TestModelBackedRouteBudgets_GroomingValidateOutlastsServerLimitUnderProxyWait(t *testing.T) {
	const serverWideLimit = 60 * time.Second // internal/app/server.go WriteTimeout
	const proxyHeaderWait = 5 * time.Minute  // default wait of the MCP proxy's HTTP client

	budget, ok := ModelBackedRouteBudgets()["/tools/kanban.grooming-validate"]
	if !ok {
		t.Fatal("the grooming validation route must have a budget")
	}
	if budget <= serverWideLimit || budget >= proxyHeaderWait {
		t.Fatalf("budget %s must exceed %s and stay under %s", budget, serverWideLimit, proxyHeaderWait)
	}
}
