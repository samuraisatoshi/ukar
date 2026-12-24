package agentshttp_test

// session_ghost_inbox_test.go — CD-998: alias resolution and ghost inbox prevention.

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

func newSrvWithRoster(t *testing.T, roster *appregistry.SessionRoster) *httptest.Server {
	t.Helper()
	profiles := newFakePR()
	instances := newFakeInstanceRepo()
	handoffs := newFakeHandoffRepo()
	clk := sessionClock{}
	cb := appregistry.NewCircuitBreakerService(clk)
	cache := appregistry.NewInMemoryRoutingCache()
	svc := appregistry.NewAgentSchedulerService(
		instances, handoffs,
		appregistry.NopAgentSessionPort{},
		appregistry.NopAgentProcessSupervisor{},
		appregistry.NopAgentDeliveryPort{},
		clk,
	)
	regSvc := appregistry.NewAgentRegistryService(profiles, &fakeAuditRepo255{}, fakeClock255{})
	h := agentshttp.NewAgentSessionHandlers(svc, regSvc, cb, cache, clk, roster, appregistry.NopAgentDeliveryPort{}, "")
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

// TestHandleSend_unknownAlias_returns404 verifies that agent.send with a
// never-registered alias returns HTTP 404 instead of silently delivering to a
// ghost inbox (CD-998).
func TestHandleSend_unknownAlias_returns404(t *testing.T) {
	roster := appregistry.NewSessionRoster(1 * time.Hour)
	srv := newSrvWithRoster(t, roster)
	defer srv.Close()

	// sender_session omitted: bypass roster sender-validation so we can test
	// purely the target-alias resolution path.
	resp := postJSON(t, srv, "/tools/agent.send", map[string]any{
		"agent_id": "never-registered-alias",
		"message":  "hello",
	})
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("want 404 for unknown alias, got %d", resp.StatusCode)
	}
}
