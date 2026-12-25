package agentshttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

type memSquadStore struct {
	byWS map[string]map[string]agentshttp.SquadDef
}

func (m *memSquadStore) Create(_ context.Context, sq agentshttp.SquadDef) error {
	if m.byWS[sq.WorkspaceID] == nil {
		m.byWS[sq.WorkspaceID] = map[string]agentshttp.SquadDef{}
	}
	m.byWS[sq.WorkspaceID][sq.ID] = sq
	return nil
}

func (m *memSquadStore) Get(_ context.Context, ws, id string) (agentshttp.SquadDef, bool, error) {
	sq, ok := m.byWS[ws][id]
	return sq, ok, nil
}

func (m *memSquadStore) List(_ context.Context, ws string) ([]agentshttp.SquadDef, error) {
	out := []agentshttp.SquadDef{}
	for _, sq := range m.byWS[ws] {
		out = append(out, sq)
	}
	return out, nil
}

func TestSquadHandlers_WorkspaceIsolation(t *testing.T) {
	store := &memSquadStore{byWS: map[string]map[string]agentshttp.SquadDef{}}
	mux := http.NewServeMux()
	agentshttp.NewSquadHandlers().WithStore(store).Register(mux)

	// Create squad in ws-a.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/squad.create",
		strings.NewReader(`{"workspace_id":"ws-a","name":"alpha","members":[{"agent_id":"a1","name":"A1","capabilities":["go"]}]}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	// Route from ws-b must NOT see ws-a's squad.
	recB := httptest.NewRecorder()
	mux.ServeHTTP(recB, httptest.NewRequest(http.MethodPost, "/tools/squad.route",
		strings.NewReader(`{"workspace_id":"ws-b","squad_id":"`+created.ID+`","capability":"go"}`)))
	if recB.Code != http.StatusNotFound {
		t.Fatalf("cross-workspace route should be 404, got %d %s", recB.Code, recB.Body.String())
	}

	// Status from ws-a succeeds.
	recA := httptest.NewRecorder()
	mux.ServeHTTP(recA, httptest.NewRequest(http.MethodGet, "/tools/squad.status?workspace_id=ws-a&squad_id="+created.ID, nil))
	if recA.Code != http.StatusOK {
		t.Fatalf("ws-a status=%d %s", recA.Code, recA.Body.String())
	}

	// Header vs body workspace mismatch must return 403.
	mismatchReq := httptest.NewRequest(http.MethodPost, "/tools/squad.create",
		strings.NewReader(`{"workspace_id":"ws-b","name":"bad","members":[{"agent_id":"a1","name":"A1","capabilities":["go"]}]}`))
	mismatchReq.Header.Set("X-Ukar-Workspace", "ws-a")
	recMis := httptest.NewRecorder()
	mux.ServeHTTP(recMis, mismatchReq)
	if recMis.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on workspace mismatch, got %d %s", recMis.Code, recMis.Body.String())
	}
}

func TestAgentSpawn_DefaultsToNativeBriefWithoutPhantomInstance(t *testing.T) {
	srv, profiles, instances, _, _, _ := newSessionSrv(t)
	defer srv.Close()

	profiles.store["arch-agent"] = domain.AgentProfile{
		ID:           "arch-agent",
		DisplayName:  "Arch Agent",
		Role:         domain.RoleArchitect,
		SystemPrompt: "Follow ADR-016",
		Status:       domain.StatusActive,
	}

	resp := postJSON(t, srv, "/tools/agent.spawn", map[string]any{"agent_id": "arch-agent"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("spawn=%d", resp.StatusCode)
	}
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body["mode"] != "native" || body["health"] != "native" || body["system_prompt"] != "Follow ADR-016" {
		t.Fatalf("unexpected native spawn response: %+v", body)
	}
	if len(instances.store) != 0 {
		t.Fatalf("native spawn must not create phantom instances, got %d", len(instances.store))
	}

	// Invalid mode must be rejected with HTTP 400.
	badMode := postJSON(t, srv, "/tools/agent.spawn", map[string]any{"agent_id": "arch-agent", "mode": "bogus"})
	if badMode.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on bogus mode, got %d", badMode.StatusCode)
	}
}
