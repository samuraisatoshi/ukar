package ontology_test

import (
	"context"
	"testing"

	apponto "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domonto "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	tboxloader "github.com/samuraisatoshi/ukar/internal/ontology"
)

type fakeUnmappedReader struct {
	mods []apponto.UnmappedModule
}

func (f fakeUnmappedReader) ListUnmappedModules(context.Context, string, string, int) ([]apponto.UnmappedModule, error) {
	return f.mods, nil
}

func TestMiningService_DegradesWhenNoInference(t *testing.T) {
	tb, _ := tboxloader.LoadDomainTBox()
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)
	ms := apponto.NewMiningService(apponto.NewLLMProposalWorker(svc, nil), fakeUnmappedReader{})
	rep, err := ms.Run(context.Background(), apponto.MineInput{WorkspaceID: "ws1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.InferenceAvailable || rep.ModulesScanned != 0 {
		t.Fatalf("expected graceful unavailable report, got %+v", rep)
	}
}

func TestMiningService_QuarantinesValidProposalsAndRejectsMissingEvidence(t *testing.T) {
	tb, _ := tboxloader.LoadDomainTBox()
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)
	worker := apponto.NewLLMProposalWorker(svc, fakeProposalInf{items: []apponto.ProposedBinding{
		{NodeID: "BR-VALID", Kind: domonto.NodeBusinessRule, Title: "Require positive amount", SymbolFQN: "billing.Charge", EvidenceRef: "internal/domain/billing.go:42"},
		{NodeID: "BR-NOEV", Kind: domonto.NodeBusinessRule, Title: "Missing evidence line", SymbolFQN: "billing.Charge", EvidenceRef: "internal/domain/billing.go"},
	}})
	reader := fakeUnmappedReader{mods: []apponto.UnmappedModule{
		{ModuleName: "internal/domain/billing", Symbols: []apponto.UnmappedSymbol{{FQN: "billing.Charge", File: "internal/domain/billing.go", Line: 42}}},
	}}
	rep, err := apponto.NewMiningService(worker, reader).Run(context.Background(), apponto.MineInput{WorkspaceID: "ws1", MaxModules: 2})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !rep.InferenceAvailable || rep.ModulesScanned != 1 || rep.Accepted != 1 || rep.Rejected != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	node, err := svc.GetNode(context.Background(), "ws1", "BR-VALID")
	if err != nil {
		t.Fatalf("expected quarantined node: %v", err)
	}
	if node.Status != domonto.StatusPlanned || node.Metadata["quarantine"] != "proposed" {
		t.Fatalf("node must stay quarantined as planned/proposed: %+v", node)
	}

	// Capability proposals must link via realized_by (not enforced_by) per TBox rules.
	capWorker := apponto.NewLLMProposalWorker(svc, fakeProposalInf{items: []apponto.ProposedBinding{
		{NodeID: "CAP-BILLING", Kind: domonto.NodeCapability, Title: "Charge billing API", SymbolFQN: "billing.ChargeCap", EvidenceRef: "internal/domain/billing_cap.go:42"},
	}})
	capReader := fakeUnmappedReader{mods: []apponto.UnmappedModule{
		{ModuleName: "internal/domain/billing_cap", Symbols: []apponto.UnmappedSymbol{{FQN: "billing.ChargeCap", File: "internal/domain/billing_cap.go", Line: 42}}},
	}}
	capRep, err := apponto.NewMiningService(capWorker, capReader).Run(context.Background(), apponto.MineInput{WorkspaceID: "ws1", MaxModules: 1})
	if err != nil || capRep.Accepted != 1 {
		t.Fatalf("expected capability proposal accepted, got rep=%+v err=%v", capRep, err)
	}
	edges, err := svc.ListEdges(context.Background(), "ws1", domonto.EdgeFilter{FromID: "CAP-BILLING"})
	if err != nil || len(edges) != 1 || edges[0].Kind != domonto.RelRealizedBy {
		t.Fatalf("expected realized_by edge for capability proposal, got %+v err=%v", edges, err)
	}
}

type countingProposalInf struct {
	calls int
	items []apponto.ProposedBinding
}

func (c *countingProposalInf) ProposeForModule(context.Context, string, string, []string) ([]apponto.ProposedBinding, error) {
	c.calls++
	return c.items, nil
}

type mapHashStore map[string]string

func (m mapHashStore) GetModuleHash(_ context.Context, ws, mod string) string {
	return m[ws+":"+mod]
}
func (m mapHashStore) SetModuleHash(_ context.Context, ws, mod, hash string) {
	m[ws+":"+mod] = hash
}

func TestMiningService_ShortCircuitsUnchangedModuleHash(t *testing.T) {
	tb, _ := tboxloader.LoadDomainTBox()
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)
	store := mapHashStore{}
	inf := &countingProposalInf{items: []apponto.ProposedBinding{
		{NodeID: "BR-HASH-1", Kind: domonto.NodeBusinessRule, Title: "Rule", SymbolFQN: "pkg.Fn", EvidenceRef: "pkg/fn.go:10"},
	}}
	ms := apponto.NewMiningService(apponto.NewLLMProposalWorker(svc, inf), fakeUnmappedReader{
		mods: []apponto.UnmappedModule{
			{ModuleName: "pkg/hashmod", Symbols: []apponto.UnmappedSymbol{{FQN: "pkg.Fn", File: "pkg/fn.go", Line: 10, ContentHash: "h1"}}},
		},
	}).WithHashStore(store)
	rep1, err := ms.Run(context.Background(), apponto.MineInput{WorkspaceID: "ws1"})
	if err != nil || rep1.ModulesScanned != 1 || inf.calls != 1 {
		t.Fatalf("run1 unexpected: rep=%+v calls=%d err=%v", rep1, inf.calls, err)
	}
	if _, err := svc.GetNode(context.Background(), "ws1", "mod:pkg/hashmod"); err == nil {
		t.Fatal("expected no synthetic mod:pkg/hashmod capability node in ontology")
	}
	// Shifting Line with identical ContentHash must still short-circuit.
	msLineShift := apponto.NewMiningService(apponto.NewLLMProposalWorker(svc, inf), fakeUnmappedReader{
		mods: []apponto.UnmappedModule{
			{ModuleName: "pkg/hashmod", Symbols: []apponto.UnmappedSymbol{{FQN: "pkg.Fn", File: "pkg/fn.go", Line: 99, ContentHash: "h1"}}},
		},
	}).WithHashStore(store)
	rep2, err := msLineShift.Run(context.Background(), apponto.MineInput{WorkspaceID: "ws1"})
	if err != nil || rep2.ModulesSkippedUnchanged != 1 || inf.calls != 1 {
		t.Fatalf("run2 should skip unchanged ContentHash despite line shift: rep=%+v calls=%d err=%v", rep2, inf.calls, err)
	}
	msChanged := apponto.NewMiningService(apponto.NewLLMProposalWorker(svc, inf), fakeUnmappedReader{
		mods: []apponto.UnmappedModule{
			{ModuleName: "pkg/hashmod", Symbols: []apponto.UnmappedSymbol{{FQN: "pkg.Fn", File: "pkg/fn.go", Line: 10, ContentHash: "h2"}}},
		},
	}).WithHashStore(store)
	rep3, err := msChanged.Run(context.Background(), apponto.MineInput{WorkspaceID: "ws1"})
	if err != nil || rep3.ModulesScanned != 1 || inf.calls != 2 {
		t.Fatalf("run3 should re-mine changed hash: rep=%+v calls=%d err=%v", rep3, inf.calls, err)
	}
}
