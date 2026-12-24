package main

import (
	"testing"
	"time"

	dsmodel "github.com/samuraisatoshi/ukar/internal/infra/docsummary/model"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// One doc.summarize request makes 2 model calls at most: the first one and the retry on a bad answer.
// The route budget must cover both, and it must end before the five-minute header wait of the MCP proxy.
func TestDocSummarizeRouteBudgetCoversTwoModelCalls(t *testing.T) {
	budget, ok := httpapi.ModelBackedRouteBudgets()["/tools/doc.summarize"]
	if !ok {
		t.Fatal("/tools/doc.summarize is not in ModelBackedRouteBudgets: the server write limit of 60 s would cut a call with a retry")
	}
	if floor := 2 * dsmodel.CallTimeout; budget < floor {
		t.Fatalf("route budget %s is below 2 model calls of %s (%s)", budget, dsmodel.CallTimeout, floor)
	}
	if ceiling := 4 * time.Minute; budget > ceiling {
		t.Fatalf("route budget %s is above %s: the proxy could give up before the timeout answer", budget, ceiling)
	}
}
