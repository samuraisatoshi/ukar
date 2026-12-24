//go:build smoke

package agentshttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

// ── smoke setup ───────────────────────────────────────────────────────────────

type smoke034bClock struct{ t time.Time }

func (c *smoke034bClock) Now() time.Time  { return c.t }
func (c *smoke034bClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

type smoke034bSetup struct {
	srv       *httptest.Server
	extSrv    *httptest.Server
	profiles  *fakeProfileRepo255
	instances *fakeInstanceRepo
	handoffs  *fakeHandoffRepo
	svc       *appregistry.AgentSchedulerService
	regSvc    *appregistry.AgentRegistryService
	cb        *appregistry.CircuitBreakerService
	cache     *appregistry.InMemoryRoutingCache
	hb        *appregistry.HeartbeatService
	clock     *smoke034bClock
}

func newSmoke034bSetup(t *testing.T) *smoke034bSetup {
	t.Helper()
	profiles := newFakePR()
	instances := newFakeInstanceRepo()
	handoffs := newFakeHandoffRepo()
	clk := &smoke034bClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	cb := appregistry.NewCircuitBreakerService(clk)
	cache := appregistry.NewInMemoryRoutingCache()

	svc := appregistry.NewAgentSchedulerService(
		instances, handoffs, appregistry.NopAgentSessionPort{}, appregistry.NopAgentProcessSupervisor{}, clk,
	)
	regSvc := appregistry.NewAgentRegistryService(profiles, &fakeAuditRepo255{}, fakeClock255{})
	hb := appregistry.NewHeartbeatService(instances, appregistry.NopAgentProcessSupervisor{}, clk)

	// Registry + session mux
	mux := http.NewServeMux()
	agentshttp.NewAgentRegistryHandlers(regSvc).Register(mux)
	httpapi.NewAgentSessionHandlers(svc, regSvc, cb, cache, clk, nil, appregistry.NopAgentDeliveryPort{}, "").Register(mux)

	// Extended ops mux (health/route/launch)
	extMux := http.NewServeMux()
	agentshttp.NewAgentOpsExtHandlers(svc, cb, cache, clk,
		filepath.Join("testdata", "agentconfig", "valid.yaml"),
	).Register(extMux)

	return &smoke034bSetup{
		srv:       httptest.NewServer(mux),
		extSrv:    httptest.NewServer(extMux),
		profiles:  profiles,
		instances: instances,
		handoffs:  handoffs,
		svc:       svc,
		regSvc:    regSvc,
		cb:        cb,
		cache:     cache,
		hb:        hb,
		clock:     clk,
	}
}

// ── Fluxo 1: spawn idempotente ────────────────────────────────────────────────

func TestAgentRegistry034b_Flow1_SpawnIdempotent(t *testing.T) {
	s := newSmoke034bSetup(t)
	defer s.srv.Close()
	defer s.extSrv.Close()

	s.profiles.store["spawn-profile"] = domain.AgentProfile{
		ID: "spawn-profile", Role: domain.RoleSpecialist, Status: domain.StatusActive,
	}

	spawn := func() string {
		resp := postJSON(t, s.srv, "/tools/agent.spawn", map[string]any{"agent_id": "spawn-profile"})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("spawn: want 200, got %d", resp.StatusCode)
		}
		var b map[string]any
		json.NewDecoder(resp.Body).Decode(&b)
		return b["instance_id"].(string)
	}

	id1 := spawn()

	// Make instance healthy so second call returns it.
	for k, v := range s.instances.store {
		v.Status = domain.InstanceStatusHealthy
		s.instances.store[k] = v
		s.instances.leastLoaded = &v
	}

	id2 := spawn()
	if id1 != id2 {
		t.Errorf("Flow1: want same instance_id, got %s vs %s", id1, id2)
	}

	// send
	sendResp := postJSON(t, s.srv, "/tools/agent.send", map[string]any{
		"agent_id": "spawn-profile", "message": "hello",
	})
	if sendResp.StatusCode == http.StatusInternalServerError {
		t.Errorf("send: unexpected 500")
	}

	// status
	statusResp := getURL(t, s.srv, "/tools/agent.status")
	if statusResp.StatusCode != http.StatusOK {
		t.Errorf("status: want 200, got %d", statusResp.StatusCode)
	}
}

// ── Fluxo 2: handoff idempotente ─────────────────────────────────────────────

func TestAgentRegistry034b_Flow2_HandoffIdempotent(t *testing.T) {
	s := newSmoke034bSetup(t)
	defer s.srv.Close()
	defer s.extSrv.Close()

	s.profiles.store["handoff-agent"] = domain.AgentProfile{
		ID: "handoff-agent", Role: domain.RoleSpecialist, Status: domain.StatusActive,
	}

	handoffBody := map[string]any{
		"work_item_id": "CD-SMOKE-01",
		"target_agent": "handoff-agent",
		"instructions": "do the thing",
	}

	r1 := postJSON(t, s.srv, "/tools/agent.handoff", handoffBody)
	if r1.StatusCode != http.StatusOK {
		t.Fatalf("first handoff: want 200, got %d", r1.StatusCode)
	}
	var b1 map[string]any
	json.NewDecoder(r1.Body).Decode(&b1)
	hid1 := b1["handoff_id"].(string)

	// Make instance healthy for second call
	for k, v := range s.instances.store {
		v.Status = domain.InstanceStatusHealthy
		s.instances.store[k] = v
		s.instances.leastLoaded = &v
	}

	r2 := postJSON(t, s.srv, "/tools/agent.handoff", handoffBody)
	var b2 map[string]any
	json.NewDecoder(r2.Body).Decode(&b2)
	hid2 := b2["handoff_id"].(string)

	if hid1 != hid2 {
		t.Errorf("Flow2: want same handoff_id, got %s vs %s", hid1, hid2)
	}
	if len(s.handoffs.store) != 1 {
		t.Errorf("Flow2: want 1 handoff in store, got %d", len(s.handoffs.store))
	}

	// Verify pending status
	for _, h := range s.handoffs.store {
		if h.Status != domain.HandoffStatusPending {
			t.Errorf("Flow2: handoff status want pending, got %s", h.Status)
		}
	}
}

// ── Fluxo 3: routing token opaco (SEC-014) ───────────────────────────────────

func TestAgentRegistry034b_Flow3_RoutingTokenOpaque(t *testing.T) {
	s := newSmoke034bSetup(t)
	defer s.srv.Close()
	defer s.extSrv.Close()

	s.profiles.store["route-agent"] = domain.AgentProfile{
		ID: "route-agent", Role: domain.RoleSpecialist, Status: domain.StatusActive,
		Capabilities: []string{"code-review"},
	}
	inst := domain.AgentInstance{
		ID: "550e8400-e29b-41d4-a716-446655440500", Status: domain.InstanceStatusHealthy,
		ProfileID: "route-agent",
	}
	s.instances.store[inst.ID] = inst
	s.instances.leastLoaded = &inst

	resp := postJSON(t, s.extSrv, "/tools/agent.route", map[string]any{"capability": "code-review"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("route: want 200, got %d", resp.StatusCode)
	}
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)

	token, ok := body["routing_token"].(string)
	if !ok || token == "" {
		t.Fatal("SEC-014: routing_token missing")
	}
	// SEC-014: routing_token must not be instance_id
	if token == string(inst.ID) {
		t.Error("SEC-014: routing_token must be opaque, not instance_id")
	}
	if _, ok := body["instance_id"]; ok {
		t.Error("SEC-014: response must not contain instance_id")
	}

	// Consume the token (single-use).
	consumed, err := s.cache.Consume(domain.HandoffID(token), s.clock.Now())
	if err != nil {
		t.Fatalf("consume token: %v", err)
	}
	if consumed.InstanceID != inst.ID {
		t.Errorf("token resolves to wrong instance: %s", consumed.InstanceID)
	}

	// Second consume must fail.
	_, err = s.cache.Consume(domain.HandoffID(token), s.clock.Now())
	if err != appregistry.ErrInvalidRoutingToken {
		t.Errorf("second consume: want ErrInvalidRoutingToken, got %v", err)
	}
}

// ── Fluxo 4: heartbeat + sweep ────────────────────────────────────────────────

func TestAgentRegistry034b_Flow4_HeartbeatSweep(t *testing.T) {
	s := newSmoke034bSetup(t)
	defer s.srv.Close()
	defer s.extSrv.Close()

	instID := domain.InstanceID("550e8400-e29b-41d4-a716-446655440501")
	s.instances.store[instID] = domain.AgentInstance{
		ID:              instID,
		Status:          domain.InstanceStatusHealthy,
		LastHeartbeatAt: s.clock.Now(),
		RegisteredAt:    s.clock.Now(),
	}

	// Advance 2.5 minutes — beyond 2min StaleTTL → degraded
	s.clock.Advance(150 * time.Second)
	s.hb.SweepOnce(context.Background())

	inst := s.instances.store[instID]
	if inst.Status != domain.InstanceStatusStopped && inst.Status != domain.InstanceStatusDegraded {
		t.Errorf("Flow4: after 2.5min want degraded/stopped, got %s", inst.Status)
	}

	// Advance another 3 minutes → beyond 5min → stopped
	s.clock.Advance(180 * time.Second)
	s.hb.SweepOnce(context.Background())

	inst = s.instances.store[instID]
	if inst.Status != domain.InstanceStatusStopped {
		t.Errorf("Flow4: after 5.5min want stopped, got %s", inst.Status)
	}
}

// ── SEC tests ─────────────────────────────────────────────────────────────────

func TestAgentRegistry034b_SEC(t *testing.T) {
	s := newSmoke034bSetup(t)
	defer s.srv.Close()
	defer s.extSrv.Close()

	cases := []struct {
		sec    string
		method string
		srv    *httptest.Server
		path   string
		body   any
		header map[string]string
		want   int
	}{
		{"SEC-018", "POST", s.extSrv, "/tools/agent.health",
			map[string]any{"load": 50, "registration_token": "x"}, nil, 401},
		{"SEC-020", "POST", s.extSrv, "/tools/agent.health",
			map[string]any{"load": 101, "registration_token": ""},
			map[string]string{"X-Agent-Instance-ID": "any"}, 400},
		{"SEC-031", "POST", s.extSrv, "/tools/agent.launch-domain",
			map[string]any{"agent_name": "any", "model_override": "bad/model"}, nil, 400},
	}

	for _, tc := range cases {
		t.Run(tc.sec, func(t *testing.T) {
			b, _ := json.Marshal(tc.body)
			req, _ := http.NewRequest(tc.method, tc.srv.URL+tc.path,
				bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			for k, v := range tc.header {
				req.Header.Set(k, v)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("%s: %v", tc.sec, err)
			}
			if resp.StatusCode != tc.want {
				t.Errorf("%s: want %d, got %d", tc.sec, tc.want, resp.StatusCode)
			}
		})
	}
}
