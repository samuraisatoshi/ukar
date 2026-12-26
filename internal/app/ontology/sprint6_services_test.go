package ontology_test

import (
	"context"
	"testing"

	apponto "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	tboxloader "github.com/samuraisatoshi/ukar/internal/ontology"
)

type fakeBootstrapSource struct {
	epics []apponto.BootstrapItem
	cards []apponto.BootstrapItem
	kb    []apponto.BootstrapItem
	adrs  []apponto.BootstrapItem
	specs []apponto.BootstrapItem
}

func (f fakeBootstrapSource) ListEpics(context.Context, string) ([]apponto.BootstrapItem, error) {
	return f.epics, nil
}
func (f fakeBootstrapSource) ListCards(context.Context, string) ([]apponto.BootstrapItem, error) {
	return f.cards, nil
}
func (f fakeBootstrapSource) ListKBEntries(context.Context, string) ([]apponto.BootstrapItem, error) {
	return f.kb, nil
}
func (f fakeBootstrapSource) ListVaultADRs(context.Context, string) ([]apponto.BootstrapItem, error) {
	return f.adrs, nil
}
func (f fakeBootstrapSource) ListFormalSpecs(context.Context, string) ([]apponto.BootstrapItem, error) {
	return f.specs, nil
}

type fakeProposalInf struct {
	items []apponto.ProposedBinding
}

func (f fakeProposalInf) ProposeForModule(context.Context, string, string, []string) ([]apponto.ProposedBinding, error) {
	return f.items, nil
}

func TestSprint6_BootstrapQuarantineAndDrift(t *testing.T) {
	tb, err := tboxloader.LoadDomainTBox()
	if err != nil {
		t.Fatalf("LoadDomainTBox: %v", err)
	}
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)
	ctx := context.Background()

	// 1. Deterministic bootstrapper mines all 5 sources idempotently.
	bs := apponto.NewDeterministicBootstrapper(svc, fakeBootstrapSource{
		epics: []apponto.BootstrapItem{{ID: "EP-1", Title: "Billing"}},
		cards: []apponto.BootstrapItem{{ID: "CD-1", Title: "Idempotent charge"}},
		kb:    []apponto.BootstrapItem{{ID: "KB-1", Title: "Retry bug"}},
		adrs:  []apponto.BootstrapItem{{ID: "001", Title: "Use Postgres"}},
		specs: []apponto.BootstrapItem{{ID: "S1", Title: "No lost updates"}},
	})
	rep, err := bs.Run(ctx, "ws-1")
	if err != nil || rep.Total != 5 {
		t.Fatalf("bootstrap unexpected: rep=%+v err=%v", rep, err)
	}

	// 2. LLMProposalWorker rejects missing file:line evidence and quarantines valid ones.
	worker := apponto.NewLLMProposalWorker(svc, fakeProposalInf{items: []apponto.ProposedBinding{
		{NodeID: "BR-NO-EV", Kind: domain.NodeBusinessRule, Title: "Bad", EvidenceRef: "no-line"},
		{NodeID: "BR-PROP-1", Kind: domain.NodeBusinessRule, Title: "Proposed rule", SymbolFQN: "pkg.Pay", EvidenceRef: "pay.go:42"},
	}})
	acc, rej, err := worker.ProposeModule(ctx, "ws-1", "billing", []string{"pkg.Pay"})
	if err != nil || acc != 1 || rej != 1 {
		t.Fatalf("propose unexpected: acc=%d rej=%d err=%v", acc, rej, err)
	}
	node, err := svc.GetNode(ctx, "ws-1", "BR-PROP-1")
	if err != nil || node.Status != domain.StatusPlanned || node.Metadata["quarantine"] != "proposed" {
		t.Fatalf("proposal must stay quarantined planned: %+v err=%v", node, err)
	}

	// 3. QuarantinePromotionService lists, promotes, and rejects with audit metadata.
	qp := apponto.NewQuarantinePromotionService(svc)
	props, err := qp.ListProposed(ctx, "ws-1")
	if err != nil || len(props) != 1 {
		t.Fatalf("expected 1 proposed node, got %+v err=%v", props, err)
	}
	promoted, err := qp.Promote(ctx, "ws-1", "BR-PROP-1", "reviewer", "")
	if err != nil || promoted.Status != domain.StatusImplemented || promoted.Metadata["promoted_by"] != "reviewer" {
		t.Fatalf("promote unexpected: %+v err=%v", promoted, err)
	}

	// 4. ReconcileCodeHashes marks stale implemented edge as drifted.
	_, _ = svc.LinkEdge(ctx, apponto.LinkEdgeInput{
		ID: "e-drift", WorkspaceID: "ws-1",
		FromKind: domain.EndpointOntology, FromID: "BR-PROP-1",
		ToKind: domain.EndpointCodeEntity, ToID: "pkg.Pay",
		Kind: domain.RelEnforcedBy, Status: domain.StatusImplemented,
		Provenance: domain.ProvenanceExtractedAST, TargetHash: "h1",
	})
	findings, err := svc.ReconcileCodeHashes(ctx, "ws-1", map[string]string{"pkg.Pay": "h2"})
	if err != nil || len(findings) != 1 || findings[0].EdgeID != "e-drift" {
		t.Fatalf("expected drift finding e-drift, got %+v err=%v", findings, err)
	}
	drifted, err := svc.ListDrifted(ctx, "ws-1")
	if err != nil || len(drifted) != 1 {
		t.Fatalf("expected 1 drifted edge, got %+v err=%v", drifted, err)
	}

	// 5. Reject cascades outgoing proposed edges to deprecated; Promote with edgeVerifier verifies immediately.
	_, _ = svc.UpsertNode(ctx, apponto.UpsertNodeInput{ID: "CAP-REJ", WorkspaceID: "ws-1", Kind: domain.NodeCapability, Title: "Rej", Status: domain.StatusProposed})
	_, _ = svc.LinkEdge(ctx, apponto.LinkEdgeInput{
		ID: "e-rej", WorkspaceID: "ws-1", FromKind: domain.EndpointOntology, FromID: "CAP-REJ",
		ToKind: domain.EndpointCodeEntity, ToID: "pkg.Gone", Kind: domain.RelRealizedBy,
		Status: domain.StatusProposed, Provenance: domain.ProvenanceExtractedAST,
	})
	if _, err := qp.Reject(ctx, "ws-1", "CAP-REJ", "curator", "unused"); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if e, _ := svc.GetEdge(ctx, "ws-1", "e-rej"); e.Status != domain.StatusDeprecated {
		t.Fatalf("expected e-rej deprecated on reject, got %+v", e)
	}

	_, _ = svc.UpsertNode(ctx, apponto.UpsertNodeInput{ID: "CAP-PROM", WorkspaceID: "ws-1", Kind: domain.NodeCapability, Title: "Prom", Status: domain.StatusProposed})
	_, _ = svc.LinkEdge(ctx, apponto.LinkEdgeInput{
		ID: "e-prom", WorkspaceID: "ws-1", FromKind: domain.EndpointOntology, FromID: "CAP-PROM",
		ToKind: domain.EndpointCodeEntity, ToID: "pkg.Live", Kind: domain.RelRealizedBy,
		Status: domain.StatusProposed, Provenance: domain.ProvenanceExtractedAST,
	})
	qpWithVerifier := apponto.NewQuarantinePromotionService(svc).WithEdgeVerifier(
		apponto.NewEdgeVerificationService(svc, stubEdgeEvidence{
			code: map[string]apponto.CodeEntityEvidence{"pkg.Live": {FQN: "pkg.Live", ContentHash: "hlive"}},
		}),
	)
	if _, err := qpWithVerifier.Promote(ctx, "ws-1", "CAP-PROM", "curator", ""); err != nil {
		t.Fatalf("Promote with verifier: %v", err)
	}
	if e, _ := svc.GetEdge(ctx, "ws-1", "e-prom"); e.Status != domain.StatusVerified || e.TargetHash != "hlive" {
		t.Fatalf("expected e-prom verified on promote, got %+v", e)
	}
}
