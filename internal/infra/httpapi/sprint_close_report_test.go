package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// sprintSvcWithMetrics embeds fakeSprintSvc and returns controllable metrics so
// the close-report wiring (CD-736) can be asserted on known values.
type sprintSvcWithMetrics struct {
	fakeSprintSvc
	metrics kbapp.SprintMetrics
}

func (f sprintSvcWithMetrics) Metrics(context.Context, string) (kbapp.SprintMetrics, error) {
	return f.metrics, nil
}

type fakeSprintCost struct {
	info httpapi.SprintCostInfo
	ok   bool
}

func (f fakeSprintCost) SprintCost(context.Context, string) (httpapi.SprintCostInfo, bool) {
	return f.info, f.ok
}

func sprintCloseServer(t *testing.T, sprint httpapi.SprintSvc, cost httpapi.SprintCostSource) *httptest.Server {
	t.Helper()
	h := httpapi.NewKanbanHandlers(httpapi.KanbanDeps{
		Sprint:     sprint,
		SprintCost: cost,
	})
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

type sprintCloseOut struct {
	OK          bool `json:"ok"`
	Performance *struct {
		SprintID          string `json:"sprint_id"`
		VelocityPlanned   int    `json:"velocity_planned"`
		VelocityActual    int    `json:"velocity_actual"`
		VelocityDeviation int    `json:"velocity_deviation"`
	} `json:"performance"`
	Cost *struct {
		CostUSD        float64 `json:"costUsd"`
		CostUSDDisplay string  `json:"costUsdDisplay"`
		RecordCount    int64   `json:"recordCount"`
	} `json:"cost"`
}

func postSprintClose(t *testing.T, srv *httptest.Server) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/tools/kanban.sprint-close", "application/json",
		bytes.NewBufferString(`{"id":"SP-1"}`))
	if err != nil {
		t.Fatalf("post sprint-close: %v", err)
	}
	return resp
}

// TestSprintClose_CombinedReport: close returns performance (CD-729) + cost
// (CD-735) with a 2-decimal US$ display (CD-736).
func TestSprintClose_CombinedReport(t *testing.T) {
	sprint := sprintSvcWithMetrics{metrics: kbapp.SprintMetrics{
		SprintID: "SP-1", VelocityPlanned: 5, VelocityActual: 3, VelocityDeviation: -2,
	}}
	cost := fakeSprintCost{info: httpapi.SprintCostInfo{CostUSD: 7.5, TotalTokens: 1000, RecordCount: 4}, ok: true}
	srv := sprintCloseServer(t, sprint, cost)
	defer srv.Close()

	resp := postSprintClose(t, srv)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	var out sprintCloseOut
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.OK {
		t.Fatalf("ok=false")
	}
	if out.Performance == nil {
		t.Fatalf("performance missing")
	}
	if out.Performance.VelocityPlanned != 5 || out.Performance.VelocityDeviation != -2 {
		t.Fatalf("performance = %+v, want planned=5 deviation=-2", out.Performance)
	}
	if out.Cost == nil {
		t.Fatalf("cost missing")
	}
	if out.Cost.CostUSDDisplay != "US$ 7.50" {
		t.Fatalf("costUsdDisplay=%q, want 'US$ 7.50'", out.Cost.CostUSDDisplay)
	}
	if out.Cost.RecordCount != 4 {
		t.Fatalf("recordCount=%d, want 4", out.Cost.RecordCount)
	}
}

// TestSprintClose_NoCost_StillCloses: with no cost source the sprint still
// closes and returns performance; cost is omitted (best-effort/additive).
func TestSprintClose_NoCost_StillCloses(t *testing.T) {
	srv := sprintCloseServer(t, fakeSprintSvc{}, nil)
	defer srv.Close()

	resp := postSprintClose(t, srv)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	var out sprintCloseOut
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.OK {
		t.Fatalf("ok=false")
	}
	if out.Cost != nil {
		t.Fatalf("cost present %+v, want omitted with no cost source", out.Cost)
	}
}
