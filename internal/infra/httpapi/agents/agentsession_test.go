package agentshttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

// ── session test helpers ──────────────────────────────────────────────────────

type sessionClock struct{}

func (sessionClock) Now() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }

func newSessionSrv(t *testing.T) (*httptest.Server, *fakeProfileRepo255, *fakeInstanceRepo, *fakeHandoffRepo, *appregistry.CircuitBreakerService, *appregistry.InMemoryRoutingCache) {
	t.Helper()
	profiles := newFakePR()
	instances := newFakeInstanceRepo()
	handoffs := newFakeHandoffRepo()
	clk := sessionClock{}
	cb := appregistry.NewCircuitBreakerService(clk)
	cache := appregistry.NewInMemoryRoutingCache()
	svc := appregistry.NewAgentSchedulerService(instances, handoffs, appregistry.NopAgentSessionPort{}, appregistry.NopAgentProcessSupervisor{}, appregistry.NopAgentDeliveryPort{}, clk)
	regSvc := appregistry.NewAgentRegistryService(profiles, &fakeAuditRepo255{}, fakeClock255{})
	h := agentshttp.NewAgentSessionHandlers(svc, regSvc, cb, cache, clk, nil, appregistry.NopAgentDeliveryPort{}, "")
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux), profiles, instances, handoffs, cb, cache
}

// ── spawn tests ───────────────────────────────────────────────────────────────

func TestAgentSpawn_ProfileNotFound_404(t *testing.T) {
	srv, _, _, _, _, _ := newSessionSrv(t)
	defer srv.Close()

	resp := postJSON(t, srv, "/tools/agent.spawn", map[string]any{"agent_id": "no-such-agent"})
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("want 404, got %d", resp.StatusCode)
	}
}

func TestAgentSpawn_Idempotent(t *testing.T) {
	srv, profiles, instances, _, _, _ := newSessionSrv(t)
	defer srv.Close()

	profiles.store["spawn-agent"] = domain.AgentProfile{
		ID: "spawn-agent", Role: domain.RoleSpecialist, Status: domain.StatusActive,
	}

	r1 := postJSON(t, srv, "/tools/agent.spawn", map[string]any{"agent_id": "spawn-agent", "mode": "external"})
	if r1.StatusCode != http.StatusOK {
		t.Fatalf("first spawn: want 200, got %d", r1.StatusCode)
	}
	var b1 map[string]any
	json.NewDecoder(r1.Body).Decode(&b1)
	id1 := b1["instance_id"].(string)

	// Pre-load as healthy so second call returns same instance.
	for id, inst := range instances.store {
		inst.Status = domain.InstanceStatusHealthy
		instances.store[id] = inst
		instances.leastLoaded = &inst
	}

	r2 := postJSON(t, srv, "/tools/agent.spawn", map[string]any{"agent_id": "spawn-agent", "mode": "external"})
	var b2 map[string]any
	json.NewDecoder(r2.Body).Decode(&b2)
	id2 := b2["instance_id"].(string)

	if id1 != id2 {
		t.Errorf("idempotent: want same instance_id, got %s vs %s", id1, id2)
	}
}

// ── send tests ────────────────────────────────────────────────────────────────

func TestAgentSend_CircuitBreakerOpen_503(t *testing.T) {
	srv, profiles, instances, _, cb, _ := newSessionSrv(t)
	defer srv.Close()

	profiles.store["send-agent"] = domain.AgentProfile{
		ID: "send-agent", Role: domain.RoleSpecialist, Status: domain.StatusActive,
	}
	instances.store["test-inst"] = domain.AgentInstance{
		ID: "test-inst", Status: domain.InstanceStatusStopped,
	}
	instances.leastLoaded = func() *domain.AgentInstance {
		i := instances.store["test-inst"]
		return &i
	}()

	// Open the circuit breaker manually.
	for i := 0; i < 3; i++ {
		cb.RecordFailure("send-agent")
	}

	resp := postJSON(t, srv, "/tools/agent.send", map[string]any{
		"agent_id": "send-agent", "message": "hello",
	})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("want 503, got %d", resp.StatusCode)
	}
}

func TestAgentSend_ExpiredRoutingToken_422(t *testing.T) {
	srv, _, _, _, _, cache := newSessionSrv(t)
	defer srv.Close()

	clk := sessionClock{}
	expiredToken := appregistry.RoutingToken{
		ID:        "550e8400-e29b-41d4-a716-446655440400",
		ExpiresAt: clk.Now().Add(-1 * time.Second),
	}
	cache.Store(expiredToken)

	resp := postJSON(t, srv, "/tools/agent.send", map[string]any{
		"routing_token": string(expiredToken.ID),
		"message":       "hello",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", resp.StatusCode)
	}
}

func TestAgentSend_RosterMiss_DiscoverableFalseWarning(t *testing.T) {
	// newSessionSrv wires roster=nil, so any agent_id resolves via "direct" (roster miss).
	srv, _, _, _, _, _ := newSessionSrv(t)
	defer srv.Close()

	resp := postJSON(t, srv, "/tools/agent.send", map[string]any{
		"agent_id": "some-session-id-not-in-roster",
		"message":  "ping",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["status"] != "sent" {
		t.Errorf("want status=sent, got %v", body["status"])
	}
	if disc, ok := body["discoverable"]; !ok || disc != false {
		t.Errorf("want discoverable=false, got %v (present=%v)", disc, ok)
	}
	warning, _ := body["warning"].(string)
	if warning == "" {
		t.Errorf("want non-empty warning, got empty")
	}
}

// newSessionSrvWithRoster returns a server wired with a live SessionRoster.
func newSessionSrvWithRoster(t *testing.T) (*httptest.Server, *appregistry.SessionRoster) {
	t.Helper()
	profiles := newFakePR()
	instances := newFakeInstanceRepo()
	handoffs := newFakeHandoffRepo()
	clk := sessionClock{}
	cb := appregistry.NewCircuitBreakerService(clk)
	cache := appregistry.NewInMemoryRoutingCache()
	svc := appregistry.NewAgentSchedulerService(instances, handoffs, appregistry.NopAgentSessionPort{}, appregistry.NopAgentProcessSupervisor{}, appregistry.NopAgentDeliveryPort{}, clk)
	regSvc := appregistry.NewAgentRegistryService(profiles, &fakeAuditRepo255{}, fakeClock255{})
	roster := appregistry.NewSessionRoster(0)
	h := agentshttp.NewAgentSessionHandlers(svc, regSvc, cb, cache, clk, roster, appregistry.NopAgentDeliveryPort{}, "")
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux), roster
}

func TestAgentSend_RosterHit_NoDiscoverableField(t *testing.T) {
	srv, roster := newSessionSrvWithRoster(t)
	defer srv.Close()

	// Announce a session so it is live in the roster.
	roster.Announce(appregistry.RosterEntry{SessionID: "target-session-123"})

	resp := postJSON(t, srv, "/tools/agent.send", map[string]any{
		"agent_id": "target-session-123", // matches roster via session_id
		"message":  "ping",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["via"] != "roster" {
		t.Errorf("want via=roster, got %v", body["via"])
	}
	// discoverable must be absent (omitempty nil) when delivery goes via roster.
	if _, present := body["discoverable"]; present {
		t.Errorf("discoverable must be absent for roster-hit, got %v", body["discoverable"])
	}
}

func TestAgentSend_SessionIDHeader_SenderValidated(t *testing.T) {
	srv, roster := newSessionSrvWithRoster(t)
	defer srv.Close()

	// Announce sender AND target sessions.
	senderSessionID := "sender-session-abc"
	roster.Announce(appregistry.RosterEntry{SessionID: senderSessionID})
	roster.Announce(appregistry.RosterEntry{SessionID: "target-session-xyz"})

	bodyBytes, _ := json.Marshal(map[string]any{
		"agent_id": "target-session-xyz",
		"message":  "hello",
	})
	req, _ := http.NewRequest("POST", srv.URL+"/tools/agent.send", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Session-ID", senderSessionID)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	// Sender is in roster → should not be rejected (not 403).
	if resp.StatusCode == http.StatusForbidden {
		t.Errorf("sender in roster but got 403")
	}
}

// CD-A2A-SESSIONID-REPRO: in non-HMAC (local) mode an UNRESOLVABLE sender must NOT
// 403. The injected X-Ukar-Session-ID can drift from the announced id (by-CC/ppid/
// legacy fallback), so a strict sender gate produced false blocks even while the
// sender was online under another id. The recipient is resolved independently.
func TestAgentSend_NonHMAC_UnknownSender_NotBlocked(t *testing.T) {
	srv, roster := newSessionSrvWithRoster(t)
	defer srv.Close()

	// Only the TARGET is announced; the sender id is deliberately NOT in the roster.
	roster.Announce(appregistry.RosterEntry{SessionID: "target-session-xyz"})

	bodyBytes, _ := json.Marshal(map[string]any{
		"agent_id": "target-session-xyz",
		"message":  "hello",
	})
	req, _ := http.NewRequest("POST", srv.URL+"/tools/agent.send", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Session-ID", "ghost-sender-not-in-roster")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		t.Errorf("non-HMAC unresolved sender must not 403, got %d", resp.StatusCode)
	}
}

// ── handoff tests ─────────────────────────────────────────────────────────────

func TestAgentHandoff_Idempotent(t *testing.T) {
	srv, profiles, instances, handoffs, _, _ := newSessionSrv(t)
	defer srv.Close()

	profiles.store["handoff-agent"] = domain.AgentProfile{
		ID: "handoff-agent", Role: domain.RoleSpecialist, Status: domain.StatusActive,
	}
	_ = instances
	_ = handoffs

	body := map[string]any{"work_item_id": "CD-001", "target_agent": "handoff-agent", "instructions": "do it"}
	r1 := postJSON(t, srv, "/tools/agent.handoff", body)
	if r1.StatusCode != http.StatusOK {
		t.Fatalf("first handoff: want 200, got %d", r1.StatusCode)
	}
	var b1 map[string]any
	json.NewDecoder(r1.Body).Decode(&b1)
	id1 := b1["handoff_id"].(string)

	// Pre-load healthy instance for idempotent check.
	for id, inst := range instances.store {
		inst.Status = domain.InstanceStatusHealthy
		instances.store[id] = inst
		instances.leastLoaded = &inst
	}

	r2 := postJSON(t, srv, "/tools/agent.handoff", body)
	var b2 map[string]any
	json.NewDecoder(r2.Body).Decode(&b2)
	id2 := b2["handoff_id"].(string)

	if id1 != id2 {
		t.Errorf("idempotent: want same handoff_id, got %s vs %s", id1, id2)
	}
}

// ── status tests ──────────────────────────────────────────────────────────────

func TestAgentStatus_NoInstanceID(t *testing.T) {
	srv, _, _, _, _, _ := newSessionSrv(t)
	defer srv.Close()

	resp := getURL(t, srv, "/tools/agent.status")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var raw map[string]any
	json.NewDecoder(resp.Body).Decode(&raw)
	// instance_id must never appear.
	if _, ok := raw["instance_id"]; ok {
		t.Error("agent.status must not expose instance_id")
	}
}

// ── helpers reused from agentregistry tests ──────────────────────────────────

func newFakeInstanceRepo() *fakeInstanceRepo {
	return &fakeInstanceRepo{store: make(map[domain.InstanceID]domain.AgentInstance)}
}

func newFakeHandoffRepo() *fakeHandoffRepo {
	return &fakeHandoffRepo{store: make(map[domain.HandoffID]domain.HandoffRequest)}
}

type fakeInstanceRepo struct {
	store       map[domain.InstanceID]domain.AgentInstance
	leastLoaded *domain.AgentInstance
}

func (r *fakeInstanceRepo) Save(_ context.Context, i domain.AgentInstance) error {
	r.store[i.ID] = i
	return nil
}
func (r *fakeInstanceRepo) FindByID(_ context.Context, id domain.InstanceID) (domain.AgentInstance, error) {
	i, ok := r.store[id]
	if !ok {
		return domain.AgentInstance{}, domain.ErrInstanceNotFound
	}
	return i, nil
}
func (r *fakeInstanceRepo) FindByProfileID(_ context.Context, _ domain.AgentProfileID) ([]domain.AgentInstance, error) {
	return nil, nil
}
func (r *fakeInstanceRepo) FindLeastLoaded(_ context.Context, _ string) (domain.AgentInstance, error) {
	if r.leastLoaded != nil {
		return *r.leastLoaded, nil
	}
	return domain.AgentInstance{}, domain.ErrInstanceNotFound
}
func (r *fakeInstanceRepo) FindHealthy(_ context.Context) ([]domain.AgentInstance, error) {
	var out []domain.AgentInstance
	for _, i := range r.store {
		if i.Status != domain.InstanceStatusStopped {
			out = append(out, i)
		}
	}
	return out, nil
}
func (r *fakeInstanceRepo) Delete(_ context.Context, id domain.InstanceID) error {
	delete(r.store, id)
	return nil
}

type fakeHandoffRepo struct {
	store map[domain.HandoffID]domain.HandoffRequest
}

func (r *fakeHandoffRepo) Save(_ context.Context, h domain.HandoffRequest) error {
	r.store[h.ID] = h
	return nil
}
func (r *fakeHandoffRepo) FindByID(_ context.Context, id domain.HandoffID) (domain.HandoffRequest, error) {
	h, ok := r.store[id]
	if !ok {
		return domain.HandoffRequest{}, domain.ErrHandoffNotFound
	}
	return h, nil
}
func (r *fakeHandoffRepo) FindPendingTimedOut(_ context.Context, _ time.Time) ([]domain.HandoffRequest, error) {
	return nil, nil
}
func (r *fakeHandoffRepo) MarkTimedOut(_ context.Context, id domain.HandoffID) (bool, error) {
	h, ok := r.store[id]
	if !ok {
		return false, nil
	}
	h.Status = domain.HandoffStatusTimeout
	r.store[id] = h
	return true, nil
}
func (r *fakeHandoffRepo) FindByWorkItem(_ context.Context, workItemID string) ([]domain.HandoffRequest, error) {
	var out []domain.HandoffRequest
	for _, h := range r.store {
		if h.WorkItemID == workItemID {
			out = append(out, h)
		}
	}
	return out, nil
}
func (r *fakeHandoffRepo) FindByTargetInstance(_ context.Context, id domain.InstanceID) ([]domain.HandoffRequest, error) {
	return nil, nil
}

// ── circuit breaker: routing-token path (CD-715 bug fix) ────────────────────

// TestAgentSend_RoutingToken_CircuitBreakerKeyedOnProfileID verifies that when
// agent.send is called with a routing_token (req.AgentID == ""), the circuit
// breaker is checked against token.ProfileID — not the empty string.
//
// Before the fix, h.cb.IsOpen(AgentProfileID("")) was called; the real agent's
// breaker was never consulted, so a tripped breaker was silently bypassed.
func TestAgentSend_RoutingToken_CircuitBreakerKeyedOnProfileID(t *testing.T) {
	srv, profiles, instances, _, cb, cache := newSessionSrv(t)
	defer srv.Close()

	const agentID = "token-cb-agent"
	profiles.store[agentID] = domain.AgentProfile{
		ID: agentID, Role: domain.RoleSpecialist, Status: domain.StatusActive,
	}
	instances.store["inst-cb"] = domain.AgentInstance{
		ID:        "inst-cb",
		ProfileID: agentID,
		Status:    domain.InstanceStatusHealthy,
	}

	// Pre-open the real agent's circuit breaker.
	for i := 0; i < 3; i++ {
		cb.RecordFailure(domain.AgentProfileID(agentID))
	}
	if !cb.IsOpen(domain.AgentProfileID(agentID)) {
		t.Fatal("pre-condition: circuit breaker must be open for agent")
	}

	// Store a valid (non-expired) routing token pointing at inst-cb + agentID.
	clk := sessionClock{}
	token := appregistry.RoutingToken{
		ID:        "550e8400-e29b-41d4-a716-446655440401",
		InstanceID: "inst-cb",
		ProfileID:  domain.AgentProfileID(agentID),
		ExpiresAt:  clk.Now().Add(60 * time.Second),
	}
	cache.Store(token)

	// Call agent.send with routing_token only (no agent_id).
	resp := postJSON(t, srv, "/tools/agent.send", map[string]any{
		"routing_token": string(token.ID),
		"message":       "hello",
	})

	// The circuit breaker for agentID is open → must get 503.
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("want 503 (breaker open for %s), got %d", agentID, resp.StatusCode)
	}
}
