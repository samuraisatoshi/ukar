package agentshttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// recordingDelivery records the instances a broadcast fanned out to.
type recordingDelivery struct{ delivered []string }

func (d *recordingDelivery) Deliver(_ context.Context, instanceID domain.InstanceID, _ string, _ []byte) error {
	d.delivered = append(d.delivered, string(instanceID))
	return nil
}
func (d *recordingDelivery) Subscribe(domain.InstanceID) (<-chan string, error) { return nil, nil }

func broadcastHandler(roster *appregistry.SessionRoster, del appregistry.AgentDeliveryPort) *AgentSessionHandlers {
	return NewAgentSessionHandlers(nil, nil, nil, nil, nil, roster, del, "")
}

func postBroadcast(t *testing.T, h *AgentSessionHandlers, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/tools/agent.broadcast", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.handleBroadcast(rec, req)
	return rec
}

// EP-120 W6: workspace fan-out reaches residents; include_spawned widens it.
func TestBroadcast_WorkspaceFanout(t *testing.T) {
	roster := appregistry.NewSessionRoster(0)
	roster.Announce(appregistry.RosterEntry{SessionID: "h", WorkspaceID: "WS", Alias: "WS-AGENT", Kind: appregistry.KindFixed})
	roster.Announce(appregistry.RosterEntry{SessionID: "s", WorkspaceID: "WS", Alias: "worker", Kind: appregistry.KindSpawned})
	roster.Announce(appregistry.RosterEntry{SessionID: "other", WorkspaceID: "OTHER", Alias: "OTHER-AGENT", Kind: appregistry.KindFixed})

	del := &recordingDelivery{}
	h := broadcastHandler(roster, del)

	rec := postBroadcast(t, h, `{"workspace":"WS","message":"hi"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("residents-only broadcast: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var resp agentBroadcastResp
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Delivered != 1 { // only the resident, not the spawned worker, not OTHER
		t.Fatalf("residents-only must deliver to 1, got %d", resp.Delivered)
	}

	del.delivered = nil
	rec = postBroadcast(t, h, `{"workspace":"ws","include_spawned":true,"message":"hi"}`) // casing-insensitive
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Delivered != 2 {
		t.Fatalf("include_spawned must deliver to 2, got %d", resp.Delivered)
	}
}

// EP-120 W6: all_workspaces is gated by the blast-radius guard.
func TestBroadcast_AllWorkspacesRequiresConfirm(t *testing.T) {
	roster := appregistry.NewSessionRoster(0)
	roster.Announce(appregistry.RosterEntry{SessionID: "h", WorkspaceID: "WS", Alias: "WS-AGENT", Kind: appregistry.KindFixed})
	h := broadcastHandler(roster, &recordingDelivery{})

	if rec := postBroadcast(t, h, `{"all_workspaces":true,"message":"hi"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("all_workspaces without confirm: want 422, got %d", rec.Code)
	}
	if rec := postBroadcast(t, h, `{"all_workspaces":true,"confirm_all_workspaces":true,"message":"hi"}`); rec.Code != http.StatusOK {
		t.Fatalf("all_workspaces with confirm: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
}

// EP-120 W6: exactly one selector mode is required.
func TestBroadcast_SelectorExclusive(t *testing.T) {
	h := broadcastHandler(appregistry.NewSessionRoster(0), &recordingDelivery{})
	if rec := postBroadcast(t, h, `{"message":"hi"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("no selector: want 400, got %d", rec.Code)
	}
	if rec := postBroadcast(t, h, `{"workspace":"WS","all_workspaces":true,"message":"hi"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("two selectors: want 400, got %d", rec.Code)
	}
}
