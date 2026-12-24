package agentshttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

// ── in-memory fakes ───────────────────────────────────────────────────────────

type fakeClock255 struct{}

func (fakeClock255) Now() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

type fakeProfileRepo255 struct {
	store                     map[domain.AgentProfileID]domain.AgentProfile
	rejectNextSaveConditional bool
}

func newFakePR() *fakeProfileRepo255 {
	return &fakeProfileRepo255{store: make(map[domain.AgentProfileID]domain.AgentProfile)}
}

func (r *fakeProfileRepo255) Save(_ context.Context, p domain.AgentProfile) error {
	if p.BuiltIn {
		if _, ok := r.store[p.ID]; ok {
			return nil
		}
	}
	r.store[p.ID] = p
	return nil
}

func (r *fakeProfileRepo255) SaveConditional(_ context.Context, p domain.AgentProfile, expectedUpdatedAt time.Time) (bool, error) {
	if r.rejectNextSaveConditional {
		r.rejectNextSaveConditional = false
		return false, nil
	}
	existing, ok := r.store[p.ID]
	if !ok {
		r.store[p.ID] = p
		return true, nil
	}
	if existing.BuiltIn {
		return false, nil
	}
	if !existing.UpdatedAt.Equal(expectedUpdatedAt) {
		return false, nil
	}
	r.store[p.ID] = p
	return true, nil
}

func (r *fakeProfileRepo255) FindByID(_ context.Context, id domain.AgentProfileID) (domain.AgentProfile, error) {
	p, ok := r.store[id]
	if !ok {
		return domain.AgentProfile{}, domain.ErrProfileNotFound
	}
	return p, nil
}

func (r *fakeProfileRepo255) FindByCapability(_ context.Context, cap string) ([]domain.AgentProfile, error) {
	var out []domain.AgentProfile
	for _, p := range r.store {
		for _, c := range p.Capabilities {
			if c == cap {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}

func (r *fakeProfileRepo255) FindByStatus(_ context.Context, s domain.AgentStatus) ([]domain.AgentProfile, error) {
	var out []domain.AgentProfile
	for _, p := range r.store {
		if p.Status == s {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *fakeProfileRepo255) FindAll(_ context.Context) ([]domain.AgentProfile, error) {
	out := make([]domain.AgentProfile, 0, len(r.store))
	for _, p := range r.store {
		out = append(out, p)
	}
	return out, nil
}

func (r *fakeProfileRepo255) Delete(_ context.Context, id domain.AgentProfileID) error {
	delete(r.store, id)
	return nil
}

func (r *fakeProfileRepo255) Exists(_ context.Context, id domain.AgentProfileID) (bool, error) {
	_, ok := r.store[id]
	return ok, nil
}

type fakeAuditRepo255 struct{}

func (a *fakeAuditRepo255) Append(_ context.Context, _ domain.AuditEntry) error { return nil }
func (a *fakeAuditRepo255) ListByAgent(_ context.Context, _ domain.AgentProfileID, _ int) ([]domain.AuditEntry, error) {
	return nil, nil
}
func (a *fakeAuditRepo255) ListByEvent(_ context.Context, _ string, _ int) ([]domain.AuditEntry, error) {
	return nil, nil
}

// ── test helpers ──────────────────────────────────────────────────────────────

func newTestServer() (*httptest.Server, *fakeProfileRepo255) {
	profiles := newFakePR()
	svc := appregistry.NewAgentRegistryService(profiles, &fakeAuditRepo255{}, fakeClock255{})
	h := agentshttp.NewAgentRegistryHandlers(svc)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux), profiles
}

func postJSON(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

func getURL(t *testing.T, srv *httptest.Server, path string) *http.Response {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return resp
}

// ── tests ─────────────────────────────────────────────────────────────────────

func TestAgentRegister_OK(t *testing.T) {
	srv, _ := newTestServer()
	defer srv.Close()

	resp := postJSON(t, srv, "/tools/agent.register", map[string]any{
		"id":   "my-agent",
		"role": "specialist",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("want 201, got %d", resp.StatusCode)
	}
}

func TestAgentRegister_Duplicate_409(t *testing.T) {
	srv, _ := newTestServer()
	defer srv.Close()

	body := map[string]any{"id": "dup-agent", "role": "specialist"}
	postJSON(t, srv, "/tools/agent.register", body)
	resp := postJSON(t, srv, "/tools/agent.register", body)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("want 409 Conflict, got %d", resp.StatusCode)
	}
}

// TestAgentUpdate_ConcurrentWrite_409 covers the HTTP-level mapping of
// ErrConcurrentUpdate to 409 Conflict (CD-AGENTREGISTRY-UPDATE-FOLLOWUPS
// review finding — the prior diff added the fake's SaveConditional but had
// no test actually exercising the 409 response through handleUpdate).
func TestAgentUpdate_ConcurrentWrite_409(t *testing.T) {
	srv, profiles := newTestServer()
	defer srv.Close()

	profiles.store["concurrent-http-agent"] = domain.AgentProfile{
		ID: "concurrent-http-agent", Role: domain.RoleSpecialist, Status: domain.StatusActive,
	}
	profiles.rejectNextSaveConditional = true

	resp := postJSON(t, srv, "/tools/agent.update", map[string]any{
		"id":           "concurrent-http-agent",
		"systemPrompt": "new prompt",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("want 409 Conflict, got %d", resp.StatusCode)
	}
}

func TestAgentRegister_UnknownRole_400(t *testing.T) {
	srv, _ := newTestServer()
	defer srv.Close()

	resp := postJSON(t, srv, "/tools/agent.register", map[string]any{
		"id":   "valid-id",
		"role": "hacker",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("want 400, got %d", resp.StatusCode)
	}
}

func TestAgentDeactivate_BuiltIn_403(t *testing.T) {
	srv, profiles := newTestServer()
	defer srv.Close()

	profiles.store["built-in-agent"] = domain.AgentProfile{
		ID:      "built-in-agent",
		Role:    domain.RoleOrchestrator,
		Status:  domain.StatusActive,
		BuiltIn: true,
	}

	resp := postJSON(t, srv, "/tools/agent.deactivate", map[string]any{"id": "built-in-agent"})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("want 403 Forbidden, got %d", resp.StatusCode)
	}
}

func TestAgentList_NoSystemPrompt(t *testing.T) {
	srv, profiles := newTestServer()
	defer srv.Close()

	profiles.store["secret-agent"] = domain.AgentProfile{
		ID:           "secret-agent",
		Role:         domain.RoleSpecialist,
		SystemPrompt: "top secret instructions",
		Status:       domain.StatusActive,
	}

	resp := getURL(t, srv, "/tools/agent.list")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var env struct {
		Count int              `json:"count"`
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, item := range env.Items {
		if _, ok := item["system_prompt"]; ok {
			t.Error("agent-list response contains 'system_prompt'")
		}
		if _, ok := item["systemPrompt"]; ok {
			t.Error("agent-list response contains 'systemPrompt'")
		}
	}

}

func TestAgentProfile_HasSystemPrompt(t *testing.T) {
	srv, profiles := newTestServer()
	defer srv.Close()

	profiles.store["full-agent"] = domain.AgentProfile{
		ID:           "full-agent",
		Role:         domain.RoleSpecialist,
		SystemPrompt: "my system prompt",
		Status:       domain.StatusActive,
	}

	resp := getURL(t, srv, "/tools/agent.profile?id=full-agent")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// CD-715: agent family is camelCase end-to-end — key is systemPrompt.
	sp, ok := raw["systemPrompt"]
	if !ok {
		t.Fatal("agent-profile response missing 'systemPrompt'")
	}
	if !strings.Contains(sp.(string), "my system prompt") {
		t.Errorf("unexpected systemPrompt value: %q", sp)
	}
	// Confirm snake_case key is not present.
	if _, bad := raw["system_prompt"]; bad {
		t.Error("agent-profile must not expose snake_case 'system_prompt'")
	}
}
