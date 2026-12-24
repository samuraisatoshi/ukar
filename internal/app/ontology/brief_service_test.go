package ontology_test

import (
	"context"
	"testing"

	apponto "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domonto "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	tboxloader "github.com/samuraisatoshi/ukar/internal/ontology"
)

func TestBriefService_BuildsBoundedKnowledgeBriefAndLines(t *testing.T) {
	tb, _ := tboxloader.LoadDomainTBox()
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)
	ctx := context.Background()

	_, _ = svc.UpsertNode(ctx, apponto.UpsertNodeInput{
		ID: "INV-TENANT", WorkspaceID: "ws1", Kind: domonto.NodeInvariant,
		Title: "Isolate every query by workspace_id", Status: domonto.StatusImplemented, Criticality: domonto.CriticalityCritical,
	})
	_, _ = svc.UpsertNode(ctx, apponto.UpsertNodeInput{
		ID: "CONST-AUTH", WorkspaceID: "ws1", Kind: domonto.NodeConstraint,
		Title: "Require bearer token on remote hosts", Status: domonto.StatusProposed, Criticality: domonto.CriticalityHigh,
		Metadata: map[string]string{"quarantine": "proposed"},
	})
	_, _ = svc.LinkEdge(ctx, apponto.LinkEdgeInput{
		ID: "e1", WorkspaceID: "ws1", FromKind: domonto.EndpointOntology, FromID: "INV-TENANT",
		ToKind: domonto.EndpointCodeEntity, ToID: "repo.Query", Kind: domonto.RelEnforcedBy,
		Status: domonto.StatusDrifted, Provenance: domonto.ProvenanceExtractedAST,
	})
	_, _ = svc.LinkEdge(ctx, apponto.LinkEdgeInput{
		ID: "e2", WorkspaceID: "ws1", FromKind: domonto.EndpointOntology, FromID: "INV-TENANT",
		ToKind: domonto.EndpointCodeEntity, ToID: "repo.TestQuery", Kind: domonto.RelVerifiedBy,
		Status: domonto.StatusVerified, Provenance: domonto.ProvenanceVerifiedTest,
	})

	bs := apponto.NewBriefService(svc)
	brief, err := bs.BuildBrief(ctx, apponto.BriefInput{WorkspaceID: "ws1", Target: "repo.Query", MaxTokens: 120})
	if err != nil {
		t.Fatalf("BuildBrief: %v", err)
	}
	if len(brief.Invariants) != 1 || brief.Invariants[0].ID != "INV-TENANT" {
		t.Fatalf("expected INV-TENANT in brief: %+v", brief)
	}
	if len(brief.DriftedEdges) != 1 || brief.DriftedEdges[0] != "e1" {
		t.Fatalf("expected drifted edge e1: %+v", brief)
	}
	if len(brief.VerifiedByTests) != 1 || brief.VerifiedByTests[0] != "repo.TestQuery" {
		t.Fatalf("expected test link repo.TestQuery: %+v", brief)
	}
	if brief.TokenEstimate > 120 {
		t.Fatalf("token budget exceeded: %d > 120", brief.TokenEstimate)
	}

	lines := bs.BriefLines(ctx, "ws1", "repo.Query", 2)
	if len(lines) == 0 {
		t.Fatalf("expected compact brief lines")
	}
}
