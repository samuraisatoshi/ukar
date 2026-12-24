package httpapi

import (
	"net/http"
	"testing"
	"time"
)

var memoryToolPaths = []string{"/tools/memory.audit", "/tools/memory.index-rebuild"}

func TestResponseBudget_MemoryRoutesAreListedWithTheSameBudget(t *testing.T) {
	for _, p := range memoryToolPaths {
		if got, ok := ModelBackedRouteBudgets()[p]; !ok || got != memoryToolBudget {
			t.Errorf("budget of %s = %s, listed %v: want %s", p, got, ok, memoryToolBudget)
		}
	}
	if memoryToolBudget != 120*time.Second {
		t.Fatalf("memoryToolBudget = %s, the card says 120 s", memoryToolBudget)
	}
}

func TestResponseBudget_MemoryBudgetStaysUnderTheProxyWait(t *testing.T) {
	if limit := 5 * time.Minute; memoryToolBudget+responseBudgetGrace >= limit {
		t.Fatalf("budget %s and grace %s reach the proxy wait of %s", memoryToolBudget, responseBudgetGrace, limit)
	}
}

func TestResponseBudget_MemorySlowCallStillAnswers(t *testing.T) {
	srv := newBudgetTestServer(t, ModelBackedRouteBudgets(), budgetSlowHandler())
	for _, p := range memoryToolPaths {
		resp, body, err := budgetGet(t, srv.URL+p)
		if err != nil {
			t.Fatalf("%s must answer after the server write limit, got: %v", p, err)
		}
		if resp.StatusCode != http.StatusOK || body != "done" {
			t.Fatalf("%s: want 200 done, got %d %q", p, resp.StatusCode, body)
		}
	}
}

func TestResponseBudget_MemoryControlWithoutTheEntriesIsCut(t *testing.T) {
	without := map[string]time.Duration{"/tools/kanban.grooming-validate": groomingValidateBudget}
	srv := newBudgetTestServer(t, without, budgetSlowHandler())
	for _, p := range memoryToolPaths {
		if resp, body, err := budgetGet(t, srv.URL+p); err == nil {
			t.Fatalf("%s is not in the table and must hit the write limit, got %d %q", p, resp.StatusCode, body)
		}
	}
}
