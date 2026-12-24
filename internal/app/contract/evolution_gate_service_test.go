package contract

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

type fakeConsumerAnalyzer struct {
	consumers map[string][]string // keyed by fqn
	err       error
	calledWS  string
	calledFQN string
}

func (f *fakeConsumerAnalyzer) Consumers(_ context.Context, workspaceID, fqn string) ([]string, error) {
	f.calledWS = workspaceID
	f.calledFQN = fqn
	if f.err != nil {
		return nil, f.err
	}
	return f.consumers[fqn], nil
}

type fakeGateDependentsRepo struct {
	domain.ContractDependentRepository
	byContract map[string][]domain.ContractDependent
	err        error
}

func (f *fakeGateDependentsRepo) ListByContract(_ context.Context, contractID string) ([]domain.ContractDependent, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.byContract[contractID], nil
}

func testContractForGate(linkedFQN string) domain.Contract {
	return domain.Contract{
		ID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api",
		Version: domain.SemVer{Major: 1, Minor: 2, Patch: 0}, Status: domain.StatusStable,
		ContentHash: "h1", VaultPath: "contracts/c1.md", LinkedSymbolFQN: linkedFQN,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
}

func TestEvolutionGateService_NoOpChange_AlwaysAdvisory(t *testing.T) {
	deps := &fakeGateDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {{ContractID: "c1", DependentWorkspaceID: "BACK-END"}},
	}}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewEvolutionGateService(deps, analyzer)

	result, err := svc.Evaluate(context.Background(), testContractForGate("pkg.Foo"), ChangeResult{Changed: false})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if result.Decision != GateAdvisory {
		t.Fatalf("Decision = %v, want GateAdvisory (no-op has nothing to evaluate)", result.Decision)
	}
	if analyzer.calledFQN != "" {
		t.Fatalf("Consumers was called with fqn=%q, want no call at all (short-circuit on no-op)", analyzer.calledFQN)
	}
}

func TestEvolutionGateService_NoEvidenceAnywhere_Advisory(t *testing.T) {
	deps := &fakeGateDependentsRepo{byContract: map[string][]domain.ContractDependent{}}
	analyzer := &fakeConsumerAnalyzer{consumers: map[string][]string{}}
	svc := NewEvolutionGateService(deps, analyzer)

	result, err := svc.Evaluate(context.Background(), testContractForGate("pkg.Foo"), ChangeResult{Changed: true, Breaking: false})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if result.Decision != GateAdvisory {
		t.Fatalf("Decision = %v, want GateAdvisory (no registered dependents, no domain-map consumers)", result.Decision)
	}
	if len(result.Evidence) != 0 {
		t.Fatalf("Evidence = %v, want empty", result.Evidence)
	}
}

func TestEvolutionGateService_UnderDeclaredSeverityWithEvidence_Blocked(t *testing.T) {
	deps := &fakeGateDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {{ContractID: "c1", DependentWorkspaceID: "BACK-END"}},
	}}
	analyzer := &fakeConsumerAnalyzer{consumers: map[string][]string{
		"pkg.Foo": {"pkg.Bar.Caller"},
	}}
	svc := NewEvolutionGateService(deps, analyzer)

	// Author declared this as non-breaking (e.g. a "patch") but evidence
	// says otherwise — this is exactly the case the gate exists to catch.
	result, err := svc.Evaluate(context.Background(), testContractForGate("pkg.Foo"), ChangeResult{Changed: true, Breaking: false})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if result.Decision != GateBlocked {
		t.Fatalf("Decision = %v, want GateBlocked (under-declared severity with real evidence)", result.Decision)
	}
	if result.ConsumerCount != 2 { // 1 registered dependent + 1 domain-map consumer
		t.Fatalf("ConsumerCount = %d, want 2", result.ConsumerCount)
	}
	if result.SuggestedVersion != "2.0.0" {
		t.Fatalf("SuggestedVersion = %q, want 2.0.0", result.SuggestedVersion)
	}
	if result.Plan == "" {
		t.Fatal("Plan is empty, want a concrete remediation plan when Blocked")
	}
	if analyzer.calledWS != "acme-api" {
		t.Fatalf("Consumers called with workspaceID=%q, want acme-api (the contract's owner)", analyzer.calledWS)
	}
}

func TestEvolutionGateService_CorrectlyDeclaredBreaking_AdvisoryNotBlocked(t *testing.T) {
	deps := &fakeGateDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {{ContractID: "c1", DependentWorkspaceID: "BACK-END"}},
	}}
	analyzer := &fakeConsumerAnalyzer{consumers: map[string][]string{}}
	svc := NewEvolutionGateService(deps, analyzer)

	// Author correctly declared breaking=true — the gate must not punish
	// someone who already got the severity right.
	result, err := svc.Evaluate(context.Background(), testContractForGate("pkg.Foo"), ChangeResult{Changed: true, Breaking: true})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if result.Decision != GateAdvisory {
		t.Fatalf("Decision = %v, want GateAdvisory (correctly-declared breaking change must not block)", result.Decision)
	}
	if len(result.Evidence) != 1 {
		t.Fatalf("Evidence = %v, want 1 entry (still surfaced for visibility)", result.Evidence)
	}
}

func TestEvolutionGateService_NoLinkedSymbol_StillUsesRegisteredDependents(t *testing.T) {
	deps := &fakeGateDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {{ContractID: "c1", DependentWorkspaceID: "BACK-END"}},
	}}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewEvolutionGateService(deps, analyzer)

	result, err := svc.Evaluate(context.Background(), testContractForGate(""), ChangeResult{Changed: true, Breaking: false})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	// Even with no LinkedSymbolFQN (no domain-map correlation possible), a
	// registered dependent is authoritative evidence on its own.
	if result.Decision != GateBlocked {
		t.Fatalf("Decision = %v, want GateBlocked (registered dependent alone is sufficient evidence)", result.Decision)
	}
	if analyzer.calledFQN != "" {
		t.Fatalf("Consumers was called with fqn=%q, want no call (LinkedSymbolFQN empty)", analyzer.calledFQN)
	}
}

func TestEvolutionGateService_ListByContractErrorPropagates(t *testing.T) {
	deps := &fakeGateDependentsRepo{err: errors.New("boom: db down")}
	analyzer := &fakeConsumerAnalyzer{}
	svc := NewEvolutionGateService(deps, analyzer)

	_, err := svc.Evaluate(context.Background(), testContractForGate("pkg.Foo"), ChangeResult{Changed: true})
	if err == nil || err.Error() != "boom: db down" {
		t.Fatalf("error = %v, want the raw ListByContract error propagated", err)
	}
}

func TestEvolutionGateService_ConsumersErrorPropagates(t *testing.T) {
	deps := &fakeGateDependentsRepo{byContract: map[string][]domain.ContractDependent{}}
	analyzer := &fakeConsumerAnalyzer{err: errors.New("boom: domain map unavailable")}
	svc := NewEvolutionGateService(deps, analyzer)

	_, err := svc.Evaluate(context.Background(), testContractForGate("pkg.Foo"), ChangeResult{Changed: true})
	if err == nil || err.Error() != "boom: domain map unavailable" {
		t.Fatalf("error = %v, want the raw Consumers error propagated", err)
	}
}
