package dmapp

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/contract"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// wtFakeWsRepo — in-memory workspace.WorkspaceRepository. Only the methods
// WorkspaceTopologyService actually calls are exercised; group membership is
// precomputed by the test (mirrors the real FindGroupMembers contract:
// orchestrator first, dangling refs skipped).
type wtFakeWsRepo struct {
	byID  map[string]*workspace.Workspace
	group []*workspace.Workspace
}

var _ workspace.WorkspaceRepository = (*wtFakeWsRepo)(nil)

func (f *wtFakeWsRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	if w, ok := f.byID[id]; ok {
		return w, nil
	}
	return nil, nil
}
func (f *wtFakeWsRepo) FindByDirectory(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, nil
}
func (f *wtFakeWsRepo) List(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (f *wtFakeWsRepo) Save(_ context.Context, _ *workspace.Workspace) error { return nil }
func (f *wtFakeWsRepo) Delete(_ context.Context, _ string) error             { return nil }
func (f *wtFakeWsRepo) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (f *wtFakeWsRepo) FindByDirectoryPrefix(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, nil
}
func (f *wtFakeWsRepo) Search(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (f *wtFakeWsRepo) FindGroupMembers(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return f.group, nil
}

func wtWorkspace(id, name string, wtype workspace.WorkspaceType, parentID string) *workspace.Workspace {
	return &workspace.Workspace{
		ID: workspace.MustWorkspaceID(id), Name: name, WorkspaceType: wtype, ParentWorkspaceID: parentID,
	}
}

// wtFakeContracts — in-memory contract.ContractRepository. Only ListByOwner
// is exercised.
type wtFakeContracts struct{ items []contract.Contract }

var _ contract.ContractRepository = (*wtFakeContracts)(nil)

func (f *wtFakeContracts) Save(_ context.Context, _ contract.Contract) error { return nil }
func (f *wtFakeContracts) SaveWithVersion(_ context.Context, _ contract.Contract, _ contract.ContractVersionEntry) error {
	return nil
}
func (f *wtFakeContracts) Get(_ context.Context, id string) (contract.Contract, error) {
	for _, c := range f.items {
		if c.ID == id {
			return c, nil
		}
	}
	return contract.Contract{}, contract.ErrNotFound
}
func (f *wtFakeContracts) ListByOwner(_ context.Context, ownerWorkspaceID string) ([]contract.Contract, error) {
	var out []contract.Contract
	for _, c := range f.items {
		if c.OwnerWorkspaceID == ownerWorkspaceID {
			out = append(out, c)
		}
	}
	return out, nil
}
func (f *wtFakeContracts) ListByType(_ context.Context, _ contract.ContractType) ([]contract.Contract, error) {
	return nil, nil
}
func (f *wtFakeContracts) RecordVersion(_ context.Context, _ contract.ContractVersionEntry) error {
	return nil
}
func (f *wtFakeContracts) ListVersions(_ context.Context, _ string) ([]contract.ContractVersionEntry, error) {
	return nil, nil
}

// wtFakeDependents — in-memory contract.ContractDependentRepository. Only
// ListByContract is exercised.
type wtFakeDependents struct{ items []contract.ContractDependent }

var _ contract.ContractDependentRepository = (*wtFakeDependents)(nil)

func (f *wtFakeDependents) Add(_ context.Context, _ contract.ContractDependent) error { return nil }
func (f *wtFakeDependents) Remove(_ context.Context, _, _, _ string) error            { return nil }
func (f *wtFakeDependents) ListByContract(_ context.Context, contractID string) ([]contract.ContractDependent, error) {
	var out []contract.ContractDependent
	for _, d := range f.items {
		if d.ContractID == contractID {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *wtFakeDependents) ListByDependent(_ context.Context, _ string) ([]contract.ContractDependent, error) {
	return nil, nil
}

// wtFakeManifests — in-memory deploy.ManifestRepo. Only ListManifests is
// exercised (empty env == every environment, per the real contract).
type wtFakeManifests struct{ items []deploy.Manifest }

var _ deploy.ManifestRepo = (*wtFakeManifests)(nil)

func (f *wtFakeManifests) GetManifest(_ context.Context, _ string, _ deploy.Env) (deploy.Manifest, error) {
	return deploy.Manifest{}, nil
}
func (f *wtFakeManifests) SaveManifest(_ context.Context, _ deploy.Manifest) error { return nil }
func (f *wtFakeManifests) ListManifests(_ context.Context, _ deploy.Env) ([]deploy.Manifest, error) {
	return f.items, nil
}
func (f *wtFakeManifests) DeleteManifest(_ context.Context, _ string, _ deploy.Env) error { return nil }

func TestWorkspaceTopologyService_BuildTopology_FullGroup(t *testing.T) {
	orch := wtWorkspace("ORCH", "Orchestrator", workspace.TypeOrchestrator, "")
	compA := wtWorkspace("COMP-A", "Component A", workspace.TypeComponent, "ORCH")
	compB := wtWorkspace("COMP-B", "Component B", workspace.TypeComponent, "ORCH")

	wsRepo := &wtFakeWsRepo{group: []*workspace.Workspace{orch, compA, compB}}

	now := time.Now()
	c, err := contract.NewContract("CT-1", contract.ContractTypeRESTAPI, "COMP-A", "billing", "vault/ct-1.md", "hash1", now)
	if err != nil {
		t.Fatalf("NewContract: %v", err)
	}
	contracts := &wtFakeContracts{items: []contract.Contract{c}}
	dep, err := contract.NewContractDependent("CT-1", "COMP-A", "billing", "COMP-B", "checkout", now)
	if err != nil {
		t.Fatalf("NewContractDependent: %v", err)
	}
	dependents := &wtFakeDependents{items: []contract.ContractDependent{dep}}

	manifests := &wtFakeManifests{items: []deploy.Manifest{
		{Service: "checkout-api", Env: deploy.Env("prod"), Ownership: shared.Ownership{
			OwnerWorkspaceID: "COMP-B", Consumers: []string{"COMP-A"},
		}},
	}}
	manifestsFor := func(scope string) deploy.ManifestRepo {
		if scope != "ORCH" {
			t.Fatalf("manifestsFor called with scope=%q, want ORCH (the resolved orchestrator)", scope)
		}
		return manifests
	}

	svc := NewWorkspaceTopologyService(wsRepo, contracts, dependents, manifestsFor)
	got, err := svc.BuildTopology(context.Background(), "COMP-A")
	if err != nil {
		t.Fatalf("BuildTopology: %v", err)
	}

	if len(got.Workspaces) != 3 {
		t.Fatalf("want 3 workspace nodes, got %d: %+v", len(got.Workspaces), got.Workspaces)
	}

	var structural, contractEdge, deployEdge bool
	for _, e := range got.Edges {
		switch {
		case e.Kind == WorkspaceEdgeStructural && e.Source == "ORCH" && e.Target == "COMP-A":
			structural = true
		case e.Kind == WorkspaceEdgeContract && e.Source == "COMP-A" && e.Target == "COMP-B" && e.Label == "CT-1":
			contractEdge = true
		case e.Kind == WorkspaceEdgeDeployConsumer && e.Source == "COMP-B" && e.Target == "COMP-A":
			deployEdge = true
		}
	}
	if !structural {
		t.Errorf("missing structural edge ORCH->COMP-A, got %+v", got.Edges)
	}
	if !contractEdge {
		t.Errorf("missing contract edge COMP-A->COMP-B, got %+v", got.Edges)
	}
	if !deployEdge {
		t.Errorf("missing deploy-consumer edge COMP-B->COMP-A, got %+v", got.Edges)
	}
}

func TestWorkspaceTopologyService_BuildTopology_StandaloneWorkspace(t *testing.T) {
	solo := wtWorkspace("SOLO", "Standalone", workspace.TypeStandalone, "")
	wsRepo := &wtFakeWsRepo{group: []*workspace.Workspace{solo}}

	svc := NewWorkspaceTopologyService(wsRepo, nil, nil, nil)
	got, err := svc.BuildTopology(context.Background(), "SOLO")
	if err != nil {
		t.Fatalf("BuildTopology: %v", err)
	}
	if len(got.Workspaces) != 1 || got.Workspaces[0].ID != "SOLO" {
		t.Errorf("want single SOLO node, got %+v", got.Workspaces)
	}
	if len(got.Edges) != 0 {
		t.Errorf("want 0 edges for a standalone workspace, got %+v", got.Edges)
	}
}

func TestWorkspaceTopologyService_BuildTopology_EmptyGroupFallsBackToSingleWorkspace(t *testing.T) {
	ws := wtWorkspace("ONLY", "Only", workspace.TypeStandalone, "")
	wsRepo := &wtFakeWsRepo{byID: map[string]*workspace.Workspace{"ONLY": ws}, group: nil}

	svc := NewWorkspaceTopologyService(wsRepo, nil, nil, nil)
	got, err := svc.BuildTopology(context.Background(), "ONLY")
	if err != nil {
		t.Fatalf("BuildTopology: %v", err)
	}
	if len(got.Workspaces) != 1 || got.Workspaces[0].ID != "ONLY" {
		t.Errorf("want fallback single-workspace node, got %+v", got.Workspaces)
	}
}

func TestWorkspaceTopologyService_BuildTopology_ExternalDependentExcluded(t *testing.T) {
	orch := wtWorkspace("ORCH", "Orchestrator", workspace.TypeOrchestrator, "")
	compA := wtWorkspace("COMP-A", "Component A", workspace.TypeComponent, "ORCH")
	wsRepo := &wtFakeWsRepo{group: []*workspace.Workspace{orch, compA}}

	now := time.Now()
	c, _ := contract.NewContract("CT-2", contract.ContractTypeRESTAPI, "COMP-A", "billing", "vault/ct-2.md", "hash2", now)
	contracts := &wtFakeContracts{items: []contract.Contract{c}}
	// OUTSIDE-GROUP is not a member of this group — must not produce an edge.
	dep, _ := contract.NewContractDependent("CT-2", "COMP-A", "billing", "OUTSIDE-GROUP", "other", now)
	dependents := &wtFakeDependents{items: []contract.ContractDependent{dep}}

	svc := NewWorkspaceTopologyService(wsRepo, contracts, dependents, nil)
	got, err := svc.BuildTopology(context.Background(), "COMP-A")
	if err != nil {
		t.Fatalf("BuildTopology: %v", err)
	}
	for _, e := range got.Edges {
		if e.Target == "OUTSIDE-GROUP" || e.Source == "OUTSIDE-GROUP" {
			t.Errorf("edge referencing a workspace outside the group must be excluded, got %+v", e)
		}
	}
}
