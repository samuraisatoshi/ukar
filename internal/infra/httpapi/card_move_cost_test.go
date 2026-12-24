package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// fakeCardCost is a CardCostSource stub for CD-736 card-move surfacing tests.
type fakeCardCost struct {
	info httpapi.CardCostInfo
	ok   bool
}

func (f fakeCardCost) CardCost(context.Context, string) (httpapi.CardCostInfo, bool) {
	return f.info, f.ok
}

func cardMoveServer(t *testing.T, cc httpapi.CardCostSource) *httptest.Server {
	t.Helper()
	h := httpapi.NewKanbanHandlers(httpapi.KanbanDeps{
		Card:     fakeCardSvc{},
		Cards:    fakeCardReader{},
		CardCost: cc,
	})
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func postCardMove(t *testing.T, srv *httptest.Server) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/tools/kanban.card-move", "application/json",
		bytes.NewBufferString(`{"id":"CD-1","to":"grooming"}`))
	if err != nil {
		t.Fatalf("post card-move: %v", err)
	}
	return resp
}

type cardMoveOut struct {
	OK   bool `json:"ok"`
	Cost *struct {
		CostUSD        float64 `json:"costUsd"`
		CostUSDDisplay string  `json:"costUsdDisplay"`
		TotalTokens    int64   `json:"totalTokens"`
		RecordCount    int64   `json:"recordCount"`
	} `json:"cost"`
}

// TestCardMove_SurfacesCost: a successful move returns the card's cost with a
// 2-decimal US$ display string (CD-736).
func TestCardMove_SurfacesCost(t *testing.T) {
	srv := cardMoveServer(t, fakeCardCost{
		info: httpapi.CardCostInfo{CostUSD: 12.5, TotalTokens: 1202500, RecordCount: 5},
		ok:   true,
	})
	defer srv.Close()

	resp := postCardMove(t, srv)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	var out cardMoveOut
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.OK {
		t.Fatalf("ok=false, want true")
	}
	if out.Cost == nil {
		t.Fatalf("cost missing, want present")
	}
	if out.Cost.CostUSDDisplay != "US$ 12.50" {
		t.Fatalf("costUsdDisplay=%q, want 'US$ 12.50' (2 decimals incl. trailing zero)", out.Cost.CostUSDDisplay)
	}
	if out.Cost.RecordCount != 5 || out.Cost.TotalTokens != 1202500 {
		t.Fatalf("cost fields = %+v, want records=5 tokens=1202500", out.Cost)
	}
}

// TestCardMove_NoCostRecords_StillSucceeds: when the card has no cost data, the
// move still succeeds and the cost field is omitted (best-effort, additive).
func TestCardMove_NoCostRecords_StillSucceeds(t *testing.T) {
	srv := cardMoveServer(t, fakeCardCost{ok: false})
	defer srv.Close()

	resp := postCardMove(t, srv)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	var out cardMoveOut
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.OK {
		t.Fatalf("ok=false, want true")
	}
	if out.Cost != nil {
		t.Fatalf("cost present %+v, want omitted when no records", out.Cost)
	}
}

// TestCardMove_NilCostSource_StillSucceeds: a handler wired without a CardCost
// source still serves card-move (the dependency is optional/nil-safe).
func TestCardMove_NilCostSource_StillSucceeds(t *testing.T) {
	srv := cardMoveServer(t, nil)
	defer srv.Close()

	resp := postCardMove(t, srv)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
}
