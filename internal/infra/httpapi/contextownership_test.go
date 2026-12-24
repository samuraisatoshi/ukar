package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// ── test setup ────────────────────────────────────────────────────────────────

// newOwnershipSrv builds a server with a fixed boot workspace ("ws-default").
func newOwnershipSrv(t *testing.T) *httptest.Server {
	t.Helper()
	h := wshttp.NewContextOwnershipHandlersWithBoot("ws-default")
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

// readOwnershipRecords decodes the "records" array from a list response body.
func readOwnershipRecords(t *testing.T, resp *http.Response) []map[string]any {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	var out struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal records: %v", err)
	}
	return out.Records
}

// ── context.ownership-claim tests ────────────────────────────────────────────

// TestContextOwnershipClaim_Fresh_200 verifies that an unclaimed context can be claimed.
func TestContextOwnershipClaim_Fresh_200(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	resp := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-a",
		"agent_name": "agent-alpha",
	}, "ws-default")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("fresh claim: want 200, got %d", resp.StatusCode)
	}
}

// TestContextOwnershipClaim_SameAgent_200 verifies that the same agent can re-claim (re-entrancy).
func TestContextOwnershipClaim_SameAgent_200(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	body := map[string]any{"context_id": "ctx-b", "agent_name": "agent-alpha"}
	postJSONWithHeader(t, srv, "/tools/context.ownership-claim", body, "ws-default")
	resp := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", body, "ws-default")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("same-agent re-claim: want 200, got %d", resp.StatusCode)
	}
}

// TestContextOwnershipClaim_SameAgentForce_200 verifies that force=true by the same agent is allowed.
func TestContextOwnershipClaim_SameAgentForce_200(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	// First claim without force.
	postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-c",
		"agent_name": "agent-alpha",
	}, "ws-default")
	// Re-claim with force=true by the same agent — must succeed.
	resp := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-c",
		"agent_name": "agent-alpha",
		"force":      true,
	}, "ws-default")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("same-agent force re-claim: want 200, got %d", resp.StatusCode)
	}
}

// TestContextOwnershipClaim_DifferentAgent_NoForce_403 verifies that a different agent without
// force cannot steal ownership.
func TestContextOwnershipClaim_DifferentAgent_NoForce_403(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-d",
		"agent_name": "agent-alpha",
	}, "ws-default")
	resp := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-d",
		"agent_name": "agent-beta",
	}, "ws-default")
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-agent no-force: want 403, got %d", resp.StatusCode)
	}
}

// TestContextOwnershipClaim_DifferentAgentForce_403 verifies that force=true does NOT allow
// a different agent to steal ownership (the core security fix for CD-702).
func TestContextOwnershipClaim_DifferentAgentForce_403(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-e",
		"agent_name": "agent-alpha",
	}, "ws-default")
	// Attacker sends force=true hoping to steal the context.
	resp := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-e",
		"agent_name": "agent-attacker",
		"force":      true,
	}, "ws-default")
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-agent force steal: want 403, got %d", resp.StatusCode)
	}
}

// TestContextOwnershipClaim_MissingFields_400 verifies input validation.
func TestContextOwnershipClaim_MissingFields_400(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	resp := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "",
		"agent_name": "agent-alpha",
	}, "ws-default")
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("missing context_id: want 400, got %d", resp.StatusCode)
	}
}

// ── CD-706 workspace isolation tests ─────────────────────────────────────────

// TestContextOwnershipIsolation_ClaimInWS_B_NotVisibleInWS_A verifies that a claim
// made in workspace WS-B is NOT visible in List(WS-A).
func TestContextOwnershipIsolation_ClaimInWS_B_NotVisibleInWS_A(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	// Agent A claims ctx-x in ws-b.
	claimResp := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-x",
		"agent_name": "agent-a",
	}, "ws-b")
	if claimResp.StatusCode != http.StatusOK {
		t.Fatalf("claim in ws-b: want 200, got %d", claimResp.StatusCode)
	}

	// List in ws-a must return empty.
	listResp := postJSONWithHeader(t, srv, "/tools/context.ownership-list", map[string]any{}, "ws-a")
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list ws-a: want 200, got %d", listResp.StatusCode)
	}
	records := readOwnershipRecords(t, listResp)
	for _, rec := range records {
		if rec["context_id"] == "ctx-x" {
			t.Errorf("ctx-x claimed in ws-b leaked into List(ws-a)")
		}
	}
}

// TestContextOwnershipIsolation_SameContextID_TwoWorkspaces_Coexist verifies that the
// same ContextID in different workspaces coexist without collision.
func TestContextOwnershipIsolation_SameContextID_TwoWorkspaces_Coexist(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	// Both workspaces claim the same context-id independently.
	rA := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "shared-ctx",
		"agent_name": "agent-a",
	}, "ws-a")
	if rA.StatusCode != http.StatusOK {
		t.Fatalf("claim in ws-a: want 200, got %d", rA.StatusCode)
	}

	rB := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "shared-ctx",
		"agent_name": "agent-b",
	}, "ws-b")
	if rB.StatusCode != http.StatusOK {
		t.Fatalf("claim in ws-b with different agent: want 200 (isolated), got %d", rB.StatusCode)
	}

	// Each workspace sees its own record only.
	listA := postJSONWithHeader(t, srv, "/tools/context.ownership-list", map[string]any{}, "ws-a")
	recsA := readOwnershipRecords(t, listA)
	if len(recsA) != 1 {
		t.Errorf("ws-a list: want 1 record, got %d", len(recsA))
	} else if recsA[0]["agent_name"] != "agent-a" {
		t.Errorf("ws-a record: want agent-a, got %v", recsA[0]["agent_name"])
	}

	listB := postJSONWithHeader(t, srv, "/tools/context.ownership-list", map[string]any{}, "ws-b")
	recsB := readOwnershipRecords(t, listB)
	if len(recsB) != 1 {
		t.Errorf("ws-b list: want 1 record, got %d", len(recsB))
	} else if recsB[0]["agent_name"] != "agent-b" {
		t.Errorf("ws-b record: want agent-b, got %v", recsB[0]["agent_name"])
	}
}

// TestContextOwnershipIsolation_Release_CrossWorkspace_NoEffect verifies that
// Release from WS-A cannot remove a claim that lives in WS-B.
func TestContextOwnershipIsolation_Release_CrossWorkspace_NoEffect(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	// Agent A claims ctx-z in ws-b.
	postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-z",
		"agent_name": "agent-a",
	}, "ws-b")

	// Attempt to release from ws-a — must be a no-op (released: false).
	releaseResp := postJSONWithHeader(t, srv, "/tools/context.ownership-release", map[string]any{
		"context_id": "ctx-z",
		"agent_name": "agent-a",
	}, "ws-a")
	if releaseResp.StatusCode != http.StatusOK {
		t.Fatalf("cross-ws release: want 200, got %d", releaseResp.StatusCode)
	}
	defer releaseResp.Body.Close()
	var result map[string]bool
	if err := json.NewDecoder(releaseResp.Body).Decode(&result); err != nil {
		t.Fatalf("decode release response: %v", err)
	}
	if result["released"] {
		t.Errorf("cross-workspace release: expected released=false, got true")
	}

	// ctx-z must still be present in ws-b.
	listResp := postJSONWithHeader(t, srv, "/tools/context.ownership-list", map[string]any{}, "ws-b")
	records := readOwnershipRecords(t, listResp)
	found := false
	for _, rec := range records {
		if rec["context_id"] == "ctx-z" {
			found = true
		}
	}
	if !found {
		t.Errorf("ctx-z must still exist in ws-b after cross-workspace release attempt")
	}
}

// TestContextOwnershipIsolation_CrossAgent_CD702_Preserved verifies that the CD-702
// cross-agent conflict rule is still enforced within the same workspace after CD-706.
func TestContextOwnershipIsolation_CrossAgent_CD702_Preserved(t *testing.T) {
	srv := newOwnershipSrv(t)
	defer srv.Close()

	// Agent alpha claims ctx-702 in ws-a.
	postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-702",
		"agent_name": "agent-alpha",
	}, "ws-a")

	// Another agent without force — must be 403.
	resp1 := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-702",
		"agent_name": "agent-beta",
	}, "ws-a")
	if resp1.StatusCode != http.StatusForbidden {
		t.Errorf("CD-702 no-force: want 403, got %d", resp1.StatusCode)
	}

	// Another agent with force=true — must also be 403 (CD-702 preserved).
	resp2 := postJSONWithHeader(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-702",
		"agent_name": "agent-attacker",
		"force":      true,
	}, "ws-a")
	if resp2.StatusCode != http.StatusForbidden {
		t.Errorf("CD-702 force steal: want 403, got %d", resp2.StatusCode)
	}
}

// TestContextOwnershipIsolation_HeaderFallbackToBootWS verifies that when no
// X-Ukar-Workspace header is present the boot workspace is used.
func TestContextOwnershipIsolation_HeaderFallbackToBootWS(t *testing.T) {
	srv := newOwnershipSrv(t) // boot workspace = "ws-default"
	defer srv.Close()

	// Claim with no header → lands in "ws-default".
	postJSON(t, srv, "/tools/context.ownership-claim", map[string]any{
		"context_id": "ctx-boot",
		"agent_name": "agent-boot",
	})

	// List with header "ws-default" must see it.
	listResp := postJSONWithHeader(t, srv, "/tools/context.ownership-list", map[string]any{}, "ws-default")
	records := readOwnershipRecords(t, listResp)
	found := false
	for _, rec := range records {
		if rec["context_id"] == "ctx-boot" {
			found = true
		}
	}
	if !found {
		t.Errorf("ctx-boot claimed with no header must appear in List(ws-default)")
	}

	// List with a different workspace header must NOT see it.
	listResp2 := postJSONWithHeader(t, srv, "/tools/context.ownership-list", map[string]any{}, "ws-other")
	records2 := readOwnershipRecords(t, listResp2)
	for _, rec := range records2 {
		if rec["context_id"] == "ctx-boot" {
			t.Errorf("ctx-boot must not appear in List(ws-other)")
		}
	}
}
