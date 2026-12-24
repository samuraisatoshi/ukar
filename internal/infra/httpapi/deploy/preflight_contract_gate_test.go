package deployhttp

// preflight_contract_gate_test.go — CD-CONTRACT-C2: the contract-evolution-gate
// preflight check reports Blocked/Advisory findings without ever aborting the
// preflight itself (allOK stays true regardless of the check's outcome).

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeContractGateSvc struct {
	findings []ContractGateFinding
	err      error
	calledWS string
}

func (f *fakeContractGateSvc) CheckWorkspace(_ context.Context, ownerWorkspaceID string) ([]ContractGateFinding, error) {
	f.calledWS = ownerWorkspaceID
	if f.err != nil {
		return nil, f.err
	}
	return f.findings, nil
}

func TestPreflight_ContractGate_NilSvc_Skips_BackwardCompat(t *testing.T) {
	resp := runPreflight(t, DeployDeps{Manifest: fakeManifestSvc{}}) // ContractGate nil
	c, ok := findCheck(resp.Checks, "contract-evolution-gate")
	if !ok || c.Status != "skip" {
		t.Fatalf("contract-evolution-gate check = %+v, want skip when ContractGate is nil", c)
	}
	if !resp.OK {
		t.Errorf("preflight must stay OK when no contract gate is wired; checks=%+v", resp.Checks)
	}
}

func TestPreflight_ContractGate_NoContracts_OK(t *testing.T) {
	resp := runPreflight(t, DeployDeps{
		Manifest:     fakeManifestSvc{},
		ContractGate: &fakeContractGateSvc{findings: nil},
	})
	c, ok := findCheck(resp.Checks, "contract-evolution-gate")
	if !ok || c.Status != "ok" {
		t.Fatalf("contract-evolution-gate check = %+v, want ok when workspace has no contracts (AC: backward-compat)", c)
	}
	if !resp.OK {
		t.Errorf("preflight should stay OK with zero contracts; checks=%+v", resp.Checks)
	}
}

func TestPreflight_ContractGate_OneBlockedOneAdvisory_DistinctSeverities(t *testing.T) {
	resp := runPreflight(t, DeployDeps{
		Manifest: fakeManifestSvc{},
		ContractGate: &fakeContractGateSvc{findings: []ContractGateFinding{
			{ContractID: "c-blocked", Decision: "blocked", ConsumerCount: 2, SuggestedVersion: "2.0.0"},
			{ContractID: "c-advisory", Decision: "advisory", ConsumerCount: 0},
		}},
	})
	c, ok := findCheck(resp.Checks, "contract-evolution-gate")
	if !ok {
		t.Fatal("contract-evolution-gate check missing")
	}
	if c.Status != "warn" {
		t.Fatalf("Status = %q, want warn when at least one contract is Blocked", c.Status)
	}
	if !strings.Contains(c.Detail, "c-blocked") {
		t.Errorf("Detail must name the blocked contract: %q", c.Detail)
	}
	if !strings.Contains(c.Detail, "c-advisory") {
		t.Errorf("Advisory contract must still be visible in the report (not silently dropped): %q", c.Detail)
	}
	blockedIdx := strings.Index(c.Detail, "blocked:")
	advisoryIdx := strings.Index(c.Detail, "advisory:")
	if blockedIdx == -1 || advisoryIdx == -1 || advisoryIdx < blockedIdx {
		t.Errorf("Detail must present blocked and advisory as distinct labelled sections, not collapsed into one severity: %q", c.Detail)
	}
	if !resp.OK {
		t.Errorf("a contract-gate Blocked finding must NOT abort the whole preflight (card AC); checks=%+v", resp.Checks)
	}
}

func TestPreflight_ContractGate_OnlyAdvisory_OK(t *testing.T) {
	resp := runPreflight(t, DeployDeps{
		Manifest: fakeManifestSvc{},
		ContractGate: &fakeContractGateSvc{findings: []ContractGateFinding{
			{ContractID: "c1", Decision: "advisory"},
		}},
	})
	c, ok := findCheck(resp.Checks, "contract-evolution-gate")
	if !ok || c.Status != "ok" {
		t.Fatalf("contract-evolution-gate check = %+v, want ok when nothing is Blocked", c)
	}
}

func TestPreflight_ContractGate_ErrorDoesNotAbortPreflight(t *testing.T) {
	resp := runPreflight(t, DeployDeps{
		Manifest:     fakeManifestSvc{},
		ContractGate: &fakeContractGateSvc{err: errors.New("boom: db down")},
	})
	c, ok := findCheck(resp.Checks, "contract-evolution-gate")
	if !ok || c.Status != "warn" {
		t.Fatalf("contract-evolution-gate check = %+v, want warn on error", c)
	}
	if !resp.OK {
		t.Errorf("contract-gate errors must not abort preflight (best-effort check); checks=%+v", resp.Checks)
	}
}

func TestPreflight_ContractGate_CalledWithRequestWorkspaceID(t *testing.T) {
	svc := &fakeContractGateSvc{}
	h := NewDeployHandlers(DeployDeps{Manifest: fakeManifestSvc{}, ContractGate: svc})
	r := httptest.NewRequest("POST", "/tools/deploy.preflight", strings.NewReader(`{"workspace_id":"acme-api"}`))
	w := httptest.NewRecorder()
	h.handlePreflight(w, r)
	if svc.calledWS != "acme-api" {
		t.Fatalf("CheckWorkspace called with %q, want acme-api (request's workspace_id)", svc.calledWS)
	}
}
