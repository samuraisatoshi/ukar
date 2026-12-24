package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/agentops"
	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ── stubs ─────────────────────────────────────────────────────────────────────

type stubAgentopsSvc22 struct{}

func (s *stubAgentopsSvc22) Toggle(_ bool) agentops.SmalltalkState       { return agentops.SmalltalkState{} }
func (s *stubAgentopsSvc22) SetLevel(_ agentops.SmalltalkLevel) agentops.SmalltalkState {
	return agentops.SmalltalkState{}
}
func (s *stubAgentopsSvc22) Stats() agentops.SmalltalkState { return agentops.SmalltalkState{} }

type stubTokenMetricsSvc22 struct{}

func (s *stubTokenMetricsSvc22) Record(_ context.Context, _ tokenmetrics.RecordCmd) (tokenmetrics.TokenRecord, error) {
	return tokenmetrics.TokenRecord{}, nil
}
func (s *stubTokenMetricsSvc22) History(_ context.Context, _ tokenmetrics.HistoryCmd) ([]tokenmetrics.TokenRecord, error) {
	return nil, nil
}
func (s *stubTokenMetricsSvc22) AgentReport(_ context.Context, _ tokenmetrics.AgentReportCmd) ([]tokenmetrics.AgentReport, error) {
	return nil, nil
}
func (s *stubTokenMetricsSvc22) CardReport(_ context.Context, _ tokenmetrics.CardReportCmd) ([]tokenmetrics.CardReport, error) {
	return nil, nil
}
func (s *stubTokenMetricsSvc22) EpicReport(_ context.Context, _ tokenmetrics.EpicReportCmd) (tokenmetrics.EpicReport, error) {
	return tokenmetrics.EpicReport{}, nil
}
func (s *stubTokenMetricsSvc22) SprintReport(_ context.Context, _ tokenmetrics.SprintReportCmd) ([]tokenmetrics.SprintReport, error) {
	return nil, nil
}
func (s *stubTokenMetricsSvc22) Summary(_ context.Context) (tokenmetrics.Summary, error) {
	return tokenmetrics.Summary{}, nil
}

type stubVaultCompressSvc22 struct{}

func (s *stubVaultCompressSvc22) ListDocuments(_ vault.ListDocumentsCmd) ([]vault.VaultDocument, error) {
	return []vault.VaultDocument{}, nil
}
func (s *stubVaultCompressSvc22) ListSections(_ vault.ListSectionsCmd) ([]vault.VaultSection, error) {
	return []vault.VaultSection{}, nil
}
func (s *stubVaultCompressSvc22) ReadSection(_ vault.ReadSectionCmd) (*vault.VaultSection, error) {
	return &vault.VaultSection{Heading: "stub", Level: 1}, nil
}
func (s *stubVaultCompressSvc22) WriteSection(_ vault.WriteSectionCmd) (*vault.VaultSection, error) {
	return &vault.VaultSection{Heading: "stub", Level: 1}, nil
}

// ── server builder ────────────────────────────────────────────────────────────

func buildEP022SmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	httpapi.NewAgentopsHandlers(&stubAgentopsSvc22{}).Register(mux)
	httpapi.NewTokenMetricsHandlers(httpapi.TokenMetricsDeps{Svc: &stubTokenMetricsSvc22{}}).Register(mux)
	httpapi.NewVaultNavigationHandlers(&stubVaultNavSvc21{}).Register(mux)
	httpapi.NewVaultCompressHandlers(&stubVaultCompressSvc22{}).Register(mux)
	return httptest.NewServer(mux)
}

// ── smoke test ────────────────────────────────────────────────────────────────

// TestEP022SmokeAllEndpoints verifies all 8 EP-022 endpoints return non-500.
func TestEP022SmokeAllEndpoints(t *testing.T) {
	srv := buildEP022SmokeServer(t)
	defer srv.Close()

	endpoints := []string{
		// agentops (3)
		"/tools/agent.think",
		"/tools/agent.smalltalk-toggle",
		"/tools/agent.smalltalk-stats",
// tokenmetrics (2) — canonical /tools/token.* routes (CD-670)
		"/tools/token.record",
		"/tools/token.sprint-report",
		// vault-navigation (2)
		"/tools/vault.inspect",
		"/tools/vault.manage",
		// vault-compress (1)
		"/tools/vault.compress-folder",
	}

	if len(endpoints) != 8 {
		t.Fatalf("endpoint count: want 8, got %d", len(endpoints))
	}

	for _, ep := range endpoints {
		smokePost(t, srv.URL, ep)
	}
}

// TestEP022TokenRoutesRegistered guards CD-670 AC1: the 6 MCP token.* tools
// forward to POST /tools/token.* and those routes MUST exist on the core mux.
// A missing route yields 404 — the latent bug masked by the non-500 smoke check
// (the handlers previously registered under /token-metrics/*). We assert each
// route is reachable (status != 404); empty body legitimately yields 400/201.
func TestEP022TokenRoutesRegistered(t *testing.T) {
	srv := buildEP022SmokeServer(t)
	defer srv.Close()

	routes := []string{
		"/tools/token.record",
		"/tools/token.history",
		"/tools/token.agent-report",
		"/tools/token.card-report",
		"/tools/token.sprint-report",
		"/tools/token.summary",
	}
	if len(routes) != 6 {
		t.Fatalf("token route count: want 6, got %d", len(routes))
	}
	for _, ep := range routes {
		resp, err := http.Post(srv.URL+ep, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Errorf("POST %s: request failed: %v", ep, err)
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			t.Errorf("POST %s: route not registered (404) — token.* unreachable", ep)
		}
	}
}