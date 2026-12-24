package contract

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

type fakeWSGateContractRepo struct {
	domain.ContractRepository
	byOwner      map[string][]domain.Contract
	versions     map[string][]domain.ContractVersionEntry
	listErr      error
	versionsErrs map[string]error
}

func (f *fakeWSGateContractRepo) ListByOwner(_ context.Context, ownerWorkspaceID string) ([]domain.Contract, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.byOwner[ownerWorkspaceID], nil
}

func (f *fakeWSGateContractRepo) ListVersions(_ context.Context, contractID string) ([]domain.ContractVersionEntry, error) {
	if err, ok := f.versionsErrs[contractID]; ok {
		return nil, err
	}
	return f.versions[contractID], nil
}

type fakeWSGateDependentsRepo struct {
	domain.ContractDependentRepository
	byContract map[string][]domain.ContractDependent
	err        error
}

func (f *fakeWSGateDependentsRepo) ListByContract(_ context.Context, contractID string) ([]domain.ContractDependent, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.byContract[contractID], nil
}

func testGateContract(id, linkedFQN string) domain.Contract {
	return domain.Contract{
		ID: id, ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api",
		Version: domain.SemVer{Major: 1, Minor: 0, Patch: 0}, Status: domain.StatusStable,
		ContentHash: "h1", VaultPath: "contracts/" + id + ".md", LinkedSymbolFQN: linkedFQN,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
}

var gateT0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func TestWorkspaceGateService_NoContracts_EmptyFindings(t *testing.T) {
	repo := &fakeWSGateContractRepo{byOwner: map[string][]domain.Contract{}}
	deps := &fakeWSGateDependentsRepo{}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	findings, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err != nil {
		t.Fatalf("CheckWorkspace: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %v, want empty", findings)
	}
}

func TestWorkspaceGateService_ContractWithNoVersions_Skipped(t *testing.T) {
	c := testGateContract("c1", "pkg.Foo")
	repo := &fakeWSGateContractRepo{
		byOwner:  map[string][]domain.Contract{"acme-api": {c}},
		versions: map[string][]domain.ContractVersionEntry{},
	}
	deps := &fakeWSGateDependentsRepo{}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	findings, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err != nil {
		t.Fatalf("CheckWorkspace: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %v, want empty (no version history to evaluate)", findings)
	}
}

func TestWorkspaceGateService_DependentOlderThanLastVersion_Advisory_NotPermanentlyBlocked(t *testing.T) {
	// Regression guard (C2 review finding): a dependent that already existed
	// BEFORE the last (non-breaking) version was published must NOT trigger
	// Blocked on every subsequent preflight run forever — it was already
	// there when the change was made, there is nothing new to re-flag.
	c := testGateContract("c1", "")
	lastVersionAt := gateT0.Add(48 * time.Hour)
	repo := &fakeWSGateContractRepo{
		byOwner: map[string][]domain.Contract{"acme-api": {c}},
		versions: map[string][]domain.ContractVersionEntry{
			"c1": {{ContractID: "c1", Version: domain.SemVer{Major: 1, Minor: 1}, Breaking: false, CreatedAt: lastVersionAt}},
		},
	}
	deps := &fakeWSGateDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {{ContractID: "c1", DependentWorkspaceID: "BACK-END", RegisteredAt: gateT0}}, // predates the last version
	}}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	findings, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err != nil {
		t.Fatalf("CheckWorkspace: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %v, want 1", findings)
	}
	if findings[0].Decision != GateAdvisory {
		t.Fatalf("Decision = %v, want GateAdvisory (dependent predates the last version — nothing new to flag)", findings[0].Decision)
	}
	if findings[0].ConsumerCount != 1 {
		t.Fatalf("ConsumerCount = %d, want 1 (still surfaced for visibility)", findings[0].ConsumerCount)
	}
}

func TestWorkspaceGateService_NewDependentSinceLastVersion_Blocked(t *testing.T) {
	c := testGateContract("c1", "")
	lastVersionAt := gateT0
	repo := &fakeWSGateContractRepo{
		byOwner: map[string][]domain.Contract{"acme-api": {c}},
		versions: map[string][]domain.ContractVersionEntry{
			"c1": {{ContractID: "c1", Version: domain.SemVer{Major: 1, Minor: 1}, Breaking: false, CreatedAt: lastVersionAt}},
		},
	}
	deps := &fakeWSGateDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {{ContractID: "c1", DependentWorkspaceID: "BACK-END", RegisteredAt: lastVersionAt.Add(1 * time.Hour)}}, // registered AFTER
	}}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	findings, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err != nil {
		t.Fatalf("CheckWorkspace: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %v, want 1", findings)
	}
	if findings[0].Decision != GateBlocked {
		t.Fatalf("Decision = %v, want GateBlocked (a new dependent appeared after the last non-breaking version)", findings[0].Decision)
	}
	if findings[0].SuggestedVersion != "2.0.0" {
		t.Fatalf("SuggestedVersion = %q, want 2.0.0", findings[0].SuggestedVersion)
	}
	if findings[0].Plan == "" {
		t.Fatal("Plan is empty, want a concrete remediation plan when Blocked")
	}
}

func TestWorkspaceGateService_LastVersionCorrectlyDeclaredBreaking_NeverBlocked(t *testing.T) {
	c := testGateContract("c1", "")
	lastVersionAt := gateT0
	repo := &fakeWSGateContractRepo{
		byOwner: map[string][]domain.Contract{"acme-api": {c}},
		versions: map[string][]domain.ContractVersionEntry{
			"c1": {{ContractID: "c1", Version: domain.SemVer{Major: 2}, Breaking: true, CreatedAt: lastVersionAt}},
		},
	}
	deps := &fakeWSGateDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {{ContractID: "c1", DependentWorkspaceID: "BACK-END", RegisteredAt: lastVersionAt.Add(1 * time.Hour)}},
	}}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	findings, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err != nil {
		t.Fatalf("CheckWorkspace: %v", err)
	}
	if findings[0].Decision != GateAdvisory {
		t.Fatalf("Decision = %v, want GateAdvisory (last version already correctly declared breaking)", findings[0].Decision)
	}
}

func TestWorkspaceGateService_MultipleContracts_MixedBlockedAndAdvisory(t *testing.T) {
	blocked := testGateContract("c-blocked", "")
	advisory := testGateContract("c-advisory", "")
	repo := &fakeWSGateContractRepo{
		byOwner: map[string][]domain.Contract{"acme-api": {blocked, advisory}},
		versions: map[string][]domain.ContractVersionEntry{
			"c-blocked":  {{ContractID: "c-blocked", Version: domain.SemVer{Major: 1}, Breaking: false, CreatedAt: gateT0}},
			"c-advisory": {{ContractID: "c-advisory", Version: domain.SemVer{Major: 1}, Breaking: false, CreatedAt: gateT0}},
		},
	}
	deps := &fakeWSGateDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c-blocked": {{ContractID: "c-blocked", DependentWorkspaceID: "BACK-END", RegisteredAt: gateT0.Add(time.Hour)}},
	}}
	analyzer := &fakeConsumerAnalyzer{consumers: map[string][]string{}}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	findings, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err != nil {
		t.Fatalf("CheckWorkspace: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("findings = %v, want 2", findings)
	}
	byID := map[string]WorkspaceGateFinding{}
	for _, f := range findings {
		byID[f.ContractID] = f
	}
	if byID["c-blocked"].Decision != GateBlocked {
		t.Fatalf("c-blocked Decision = %v, want GateBlocked", byID["c-blocked"].Decision)
	}
	if byID["c-advisory"].Decision != GateAdvisory {
		t.Fatalf("c-advisory Decision = %v, want GateAdvisory (no dependents at all)", byID["c-advisory"].Decision)
	}
}

func TestWorkspaceGateService_ListByOwnerErrorPropagates(t *testing.T) {
	repo := &fakeWSGateContractRepo{listErr: errors.New("boom: db down")}
	deps := &fakeWSGateDependentsRepo{}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	_, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err == nil || err.Error() != "boom: db down" {
		t.Fatalf("error = %v, want the raw ListByOwner error propagated", err)
	}
}

func TestWorkspaceGateService_ListVersionsErrorPropagates(t *testing.T) {
	c := testGateContract("c1", "")
	repo := &fakeWSGateContractRepo{
		byOwner:      map[string][]domain.Contract{"acme-api": {c}},
		versionsErrs: map[string]error{"c1": errors.New("boom: versions unavailable")},
	}
	deps := &fakeWSGateDependentsRepo{}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	_, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err == nil || err.Error() != "boom: versions unavailable" {
		t.Fatalf("error = %v, want the raw ListVersions error propagated", err)
	}
}

func TestWorkspaceGateService_ListByContractErrorPropagates(t *testing.T) {
	c := testGateContract("c1", "")
	repo := &fakeWSGateContractRepo{
		byOwner:  map[string][]domain.Contract{"acme-api": {c}},
		versions: map[string][]domain.ContractVersionEntry{"c1": {{ContractID: "c1", CreatedAt: gateT0}}},
	}
	deps := &fakeWSGateDependentsRepo{err: errors.New("boom: dependents unavailable")}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	_, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err == nil || err.Error() != "boom: dependents unavailable" {
		t.Fatalf("error = %v, want the raw ListByContract error propagated", err)
	}
}

func TestWorkspaceGateService_ConsumersErrorPropagates(t *testing.T) {
	c := testGateContract("c1", "pkg.Foo")
	repo := &fakeWSGateContractRepo{
		byOwner:  map[string][]domain.Contract{"acme-api": {c}},
		versions: map[string][]domain.ContractVersionEntry{"c1": {{ContractID: "c1", CreatedAt: gateT0}}},
	}
	deps := &fakeWSGateDependentsRepo{}
	analyzer := &fakeConsumerAnalyzer{err: errors.New("boom: domain map unavailable")}
	svc := NewWorkspaceGateService(repo, deps, analyzer)

	_, err := svc.CheckWorkspace(context.Background(), "acme-api")
	if err == nil || err.Error() != "boom: domain map unavailable" {
		t.Fatalf("error = %v, want the raw Consumers error propagated", err)
	}
}
