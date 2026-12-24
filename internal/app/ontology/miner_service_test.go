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
		{NodeID: "CAP-BILLING", Kind: domonto.NodeCapability, Title: "Charge billing API", SymbolFQN: "billing.Charge", EvidenceRef: "internal/domain/billing.go:42"},
	}})
	capRep, err := apponto.NewMiningService(capWorker, reader).Run(context.Background(), apponto.MineInput{WorkspaceID: "ws1", MaxModules: 1})
	if err != nil || capRep.Accepted != 1 {
		t.Fatalf("expected capability proposal accepted, got rep=%+v err=%v", capRep, err)
	}
	edges, err := svc.ListEdges(context.Background(), "ws1", domonto.EdgeFilter{FromID: "CAP-BILLING"})
	if err != nil || len(edges) != 1 || edges[0].Kind != domonto.RelRealizedBy {
		t.Fatalf("expected realized_by edge for capability proposal, got %+v err=%v", edges, err)
	}
}
