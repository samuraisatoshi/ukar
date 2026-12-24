package httpapi

import (
	"net/http"
	"testing"
	"time"
)

const docSummarizeBudgetPath = "/tools/doc.summarize"

func TestResponseBudget_DocSummarizeRouteIsListed(t *testing.T) {
	got, ok := ModelBackedRouteBudgets()[docSummarizeBudgetPath]
	if !ok || got != docSummarizeBudget {
		t.Fatalf("budget of %s = %s, listed %v: want %s", docSummarizeBudgetPath, got, ok, docSummarizeBudget)
	}
}

func TestResponseBudget_DocSummarizeBudgetStaysUnderTheProxyWait(t *testing.T) {
	// The MCP proxy waits five minutes for the headers. The budget and the grace must end before that.
	if limit := 5 * time.Minute; docSummarizeBudget+responseBudgetGrace >= limit {
		t.Fatalf("budget %s and grace %s reach the proxy wait of %s", docSummarizeBudget, responseBudgetGrace, limit)
	}
}

func TestResponseBudget_DocSummarizeSlowCallStillAnswers(t *testing.T) {
	// The handler outlasts the server write limit, as a call with a retry does.
	srv := newBudgetTestServer(t, ModelBackedRouteBudgets(), budgetSlowHandler())

	resp, body, err := budgetGet(t, srv.URL+docSummarizeBudgetPath)
	if err != nil {
		t.Fatalf("the listed route must answer after the server write limit, got: %v", err)
	}
	if resp.StatusCode != http.StatusOK || body != "done" {
		t.Fatalf("want 200 done, got %d %q", resp.StatusCode, body)
	}
}

func TestResponseBudget_DocSummarizeControlWithoutTheEntryIsCut(t *testing.T) {
	// The same server and handler, with the route missing from the table, hit the write limit.
	// This proves that the test above depends on the entry.
	without := map[string]time.Duration{"/tools/kanban.grooming-validate": groomingValidateBudget}
	srv := newBudgetTestServer(t, without, budgetSlowHandler())

	if resp, body, err := budgetGet(t, srv.URL+docSummarizeBudgetPath); err == nil {
		t.Fatalf("a route that is not in the table must hit the write limit, got %d %q", resp.StatusCode, body)
	}
}
