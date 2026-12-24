//go:build smoke

package agentshttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

// ── smoke audit repo (records entries for count assertions) ──────────────────

type smokeAuditRepo struct {
	entries []domain.AuditEntry
}

func (a *smokeAuditRepo) Append(_ context.Context, e domain.AuditEntry) error {
	a.entries = append(a.entries, e)
	return nil
}
func (a *smokeAuditRepo) ListByAgent(_ context.Context, _ domain.AgentProfileID, _ int) ([]domain.AuditEntry, error) {
	return a.entries, nil
}
func (a *smokeAuditRepo) ListByEvent(_ context.Context, _ string, _ int) ([]domain.AuditEntry, error) {
	return a.entries, nil
}

// ── smoke clock ───────────────────────────────────────────────────────────────

type smokeClock struct{}

func (smokeClock) Now() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// ── smoke server setup ────────────────────────────────────────────────────────

type smokeSetup struct {
	srv      *httptest.Server
	svc      *appregistry.AgentRegistryService
	profiles *fakeProfileRepo255
	audit    *smokeAuditRepo
}

func newSmokeSetup(t *testing.T) *smokeSetup {
	t.Helper()
	profiles := newFakePR()
	audit := &smokeAuditRepo{}
	svc := appregistry.NewAgentRegistryService(profiles, audit, smokeClock{})

	mux := http.NewServeMux()
	agentshttp.NewAgentRegistryHandlers(svc).Register(mux)

	// agentconfig with a valid fixture (SEC-012)
	validYAML := filepath.Join("testdata", "agentconfig", "valid.yaml")
	agentshttp.NewAgentConfigHandlers(validYAML).Register(mux)

	return &smokeSetup{
		srv:      httptest.NewServer(mux),
		svc:      svc,
		profiles: profiles,
		audit:    audit,
	}
}

// builtInProfiles returns the canonical 8 built-in profiles (one per role).
func builtInProfiles() []domain.AgentProfile {
	roles := []domain.AgentRole{
		domain.RoleOrchestrator, domain.RoleSpecialist, domain.RoleReviewer,
		domain.RoleTester, domain.RoleDocumenter, domain.RoleSecurityAuditor,
		domain.RoleArchitect, domain.RoleDevOps,
	}
	profiles := make([]domain.AgentProfile, len(roles))
	for i, r := range roles {
		profiles[i] = domain.AgentProfile{
			ID:      domain.AgentProfileID(string(r) + "-built-in"),
			Role:    r,
			Status:  domain.StatusActive,
			BuiltIn: true,
		}
	}
	return profiles
}

// ── main flow test ────────────────────────────────────────────────────────────

func TestAgentRegistry034a_MainFlow(t *testing.T) {
	s := newSmokeSetup(t)
	defer s.srv.Close()
	ctx := context.Background()

	// Bootstrap 8 built-in profiles before any HTTP call (simulates startup).
	if err := s.svc.BootstrapBuiltInProfiles(ctx, builtInProfiles()); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	// 1. Register a new agent.
	resp := postJSON(t, s.srv, "/tools/agent.register", map[string]any{
		"id": "smoke-agent", "role": "specialist",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: want 201, got %d", resp.StatusCode)
	}

	// 2. List — agent must appear.
	listResp := getURL(t, s.srv, "/tools/agent.list")
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list: want 200, got %d", listResp.StatusCode)
	}
	var agents []map[string]any
	_ = json.NewDecoder(listResp.Body).Decode(&agents)
	found := false
	for _, a := range agents {
		if a["id"] == "smoke-agent" {
			found = true
			if _, ok := a["systemPrompt"]; ok {
				t.Error("agent.list exposed systemPrompt")
			}
			if _, ok := a["system_prompt"]; ok {
				t.Error("agent.list exposed system_prompt")
			}
		}
	}
	if !found {
		t.Error("smoke-agent not found in list after register")
	}

	// 3. Profile — must return systemPrompt field.
	profResp := getURL(t, s.srv, "/tools/agent.profile?id=smoke-agent")
	if profResp.StatusCode != http.StatusOK {
		t.Fatalf("profile: want 200, got %d", profResp.StatusCode)
	}
	var prof map[string]any
	_ = json.NewDecoder(profResp.Body).Decode(&prof)
	if _, ok := prof["systemPrompt"]; !ok {
		t.Error("agent.profile missing systemPrompt field")
	}

	// 4. Update.
	updResp := postJSON(t, s.srv, "/tools/agent.update", map[string]any{
		"id": "smoke-agent", "role": "reviewer",
	})
	if updResp.StatusCode != http.StatusOK {
		t.Fatalf("update: want 200, got %d", updResp.StatusCode)
	}

	// 5. Deactivate.
	deactResp := postJSON(t, s.srv, "/tools/agent.deactivate", map[string]any{"id": "smoke-agent"})
	if deactResp.StatusCode != http.StatusOK {
		t.Fatalf("deactivate: want 200, got %d", deactResp.StatusCode)
	}

	// 6. List status=active — agent must be absent.
	activeResp := getURL(t, s.srv, "/tools/agent.list?status=active")
	if activeResp.StatusCode != http.StatusOK {
		t.Fatalf("list active: want 200, got %d", activeResp.StatusCode)
	}
	var activeAgents []map[string]any
	_ = json.NewDecoder(activeResp.Body).Decode(&activeAgents)
	for _, a := range activeAgents {
		if a["id"] == "smoke-agent" {
			t.Error("deactivated smoke-agent still appears in active list")
		}
	}
}

// TestAgentRegistry034a_UpdatePartial_PreservesRoleAndStatus reproduces the
// exact production payload that used to 500 (CD-AGENTREGISTRY-UPDATE-BUG):
// agent_update sent with only id+systemPrompt, role/status omitted.
func TestAgentRegistry034a_UpdatePartial_PreservesRoleAndStatus(t *testing.T) {
	s := newSmokeSetup(t)
	defer s.srv.Close()

	regResp := postJSON(t, s.srv, "/tools/agent.register", map[string]any{
		"id": "partial-smoke-agent", "role": "architect",
	})
	if regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register: want 201, got %d", regResp.StatusCode)
	}

	updResp := postJSON(t, s.srv, "/tools/agent.update", map[string]any{
		"id": "partial-smoke-agent", "systemPrompt": "updated via partial payload",
	})
	if updResp.StatusCode != http.StatusOK {
		t.Fatalf("update: want 200, got %d", updResp.StatusCode)
	}

	profResp := getURL(t, s.srv, "/tools/agent.profile?id=partial-smoke-agent")
	if profResp.StatusCode != http.StatusOK {
		t.Fatalf("profile: want 200, got %d", profResp.StatusCode)
	}
	var prof map[string]any
	_ = json.NewDecoder(profResp.Body).Decode(&prof)
	if prof["role"] != "architect" {
		t.Errorf("expected role preserved as architect, got %v", prof["role"])
	}
	if prof["status"] != "draft" {
		t.Errorf("expected status preserved as draft, got %v", prof["status"])
	}
	if prof["systemPrompt"] != "updated via partial payload" {
		t.Errorf("expected systemPrompt updated, got %v", prof["systemPrompt"])
	}
}


// ── audit log test ────────────────────────────────────────────────────────────

func TestAgentRegistry034a_AuditLog(t *testing.T) {
	s := newSmokeSetup(t)
	defer s.srv.Close()

	postJSON(t, s.srv, "/tools/agent.register", map[string]any{"id": "audit-agent", "role": "specialist"})

	// Make the agent active so update/deactivate succeed.
	s.profiles.store["audit-agent"] = func() domain.AgentProfile {
		p := s.profiles.store["audit-agent"]
		p.Status = domain.StatusActive
		return p
	}()

	postJSON(t, s.srv, "/tools/agent.update", map[string]any{"id": "audit-agent", "role": "reviewer"})
	postJSON(t, s.srv, "/tools/agent.deactivate", map[string]any{"id": "audit-agent"})

	if len(s.audit.entries) != 3 {
		t.Errorf("audit: want 3 entries, got %d", len(s.audit.entries))
	}
}

// ── bootstrap test ────────────────────────────────────────────────────────────

func TestAgentRegistry034a_BuiltInBootstrap(t *testing.T) {
	s := newSmokeSetup(t)
	defer s.srv.Close()

	if err := s.svc.BootstrapBuiltInProfiles(context.Background(), builtInProfiles()); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if len(s.profiles.store) != 8 {
		t.Errorf("want 8 built-in profiles, got %d", len(s.profiles.store))
	}
	// Second bootstrap must be idempotent.
	if err := s.svc.BootstrapBuiltInProfiles(context.Background(), builtInProfiles()); err != nil {
		t.Fatalf("second bootstrap: %v", err)
	}
	if len(s.profiles.store) != 8 {
		t.Errorf("want 8 after idempotent bootstrap, got %d", len(s.profiles.store))
	}
}

// ── security tests SEC-001 to SEC-013 ────────────────────────────────────────

func TestAgentRegistry034a_SEC(t *testing.T) {
	s := newSmokeSetup(t)
	defer s.srv.Close()

	// Pre-seed a built-in and an active agent for constraint tests.
	s.profiles.store["built-in"] = domain.AgentProfile{
		ID: "built-in", Role: domain.RoleOrchestrator, Status: domain.StatusActive, BuiltIn: true,
	}
	s.profiles.store["active-agent"] = domain.AgentProfile{
		ID: "active-agent", Role: domain.RoleSpecialist, Status: domain.StatusActive,
		SystemPrompt: "top secret",
	}

	cases := []struct {
		sec    string
		method string
		path   string
		body   any
		want   int
		check  func(*testing.T, *http.Response)
	}{
		{"SEC-001", "POST", "/tools/agent.register", map[string]any{"id": "", "role": "specialist"}, 400, nil},
		{"SEC-002", "POST", "/tools/agent.register", map[string]any{"id": "ok-id", "role": "hacker"}, 400, nil},
		{"SEC-003", "POST", "/tools/agent.register", map[string]any{"id": "ok2", "role": "specialist", "systemPrompt": strings.Repeat("x", 10_001)}, 400, nil},
		{"SEC-004", "POST", "/tools/agent.register", map[string]any{"id": "ok3", "role": "specialist", "capabilities": make([]string, 21)}, 400, nil},
		{"SEC-005", "POST", "/tools/agent.register", map[string]any{"id": "Bad_ID!", "role": "specialist"}, 400, nil},
		{"SEC-006", "GET", "/tools/agent.list", nil, 200, func(t *testing.T, r *http.Response) {
			var list []map[string]any
			_ = json.NewDecoder(r.Body).Decode(&list)
			for _, a := range list {
				if _, ok := a["systemPrompt"]; ok {
					t.Error("SEC-006: systemPrompt in list response")
				}
			}
		}},
		{"SEC-007", "GET", "/tools/agent.list?status=active", nil, 200, func(t *testing.T, r *http.Response) {
			var list []map[string]any
			_ = json.NewDecoder(r.Body).Decode(&list)
			for _, a := range list {
				if a["status"] != "active" {
					t.Errorf("SEC-007: non-active agent in active list: %v", a["status"])
				}
			}
		}},
		{"SEC-008", "POST", "/tools/agent.deactivate", map[string]any{"id": "built-in"}, 403, nil},
		{"SEC-009", "POST", "/tools/agent.update", map[string]any{"id": "built-in", "role": "specialist"}, 403, nil},
		{"SEC-010", "POST", "/tools/agent.register", map[string]any{"id": "active-agent", "role": "specialist"}, 409, nil},
		{"SEC-011", "GET", "/tools/agent.profile?id=no-such-agent", nil, 404, nil},
		{"SEC-012", "GET", "/tools/agent.config.validate", nil, 200, func(t *testing.T, r *http.Response) {
			var res map[string]any
			_ = json.NewDecoder(r.Body).Decode(&res)
			if res["valid"] != true {
				t.Errorf("SEC-012: expected valid:true, got %v", res["valid"])
			}
		}},
		{"SEC-013", "GET", "/tools/agent.config.validate", nil, 422, nil},
	}

	// SEC-013 needs its own server with a missing config path.
	sec13Srv := func() *httptest.Server {
		mux := http.NewServeMux()
		agentshttp.NewAgentConfigHandlers("testdata/agentconfig/nonexistent.yaml").Register(mux)
		return httptest.NewServer(mux)
	}()
	defer sec13Srv.Close()

	for _, tc := range cases {
		t.Run(tc.sec, func(t *testing.T) {
			var resp *http.Response
			targetSrv := s.srv
			if tc.sec == "SEC-013" {
				targetSrv = sec13Srv
			}
			if tc.method == "GET" {
				resp = getURL(t, targetSrv, tc.path)
			} else {
				resp = postJSON(t, targetSrv, tc.path, tc.body)
			}
			if resp.StatusCode != tc.want {
				t.Errorf("%s: want %d, got %d", tc.sec, tc.want, resp.StatusCode)
			}
			if tc.check != nil {
				tc.check(t, resp)
			}
		})
	}
}
