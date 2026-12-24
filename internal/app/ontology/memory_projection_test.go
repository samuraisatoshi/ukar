package ontology_test

import (
	"context"
	"testing"

	apponto "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	tboxloader "github.com/samuraisatoshi/ukar/internal/ontology"
)

func TestMemoryProjector_AllSurfacesTBoxValidAndIdempotent(t *testing.T) {
	tb, err := tboxloader.LoadDomainTBox()
	if err != nil {
		t.Fatalf("LoadDomainTBox: %v", err)
	}
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)
	proj := apponto.NewMemoryProjector(svc)
	ctx := context.Background()

	// Project twice to verify idempotency.
	for i := 0; i < 2; i++ {
		if err := proj.ProjectKBEntry(ctx, "ws-1", "k1", "Timeout on pool", "Set idle limit", ""); err != nil {
			t.Fatalf("ProjectKBEntry: %v", err)
		}
		if err := proj.ProjectTip(ctx, "ws-1", "t1", "Always pass workspace_id"); err != nil {
			t.Fatalf("ProjectTip: %v", err)
		}
		if err := proj.ProjectSessionQA(ctx, "ws-1", "q1", "Keep global pin?", "No, use roots fallback"); err != nil {
			t.Fatalf("ProjectSessionQA: %v", err)
		}
		if err := proj.ProjectReflexion(ctx, "ws-1", "r1", "Verify schema columns before querying"); err != nil {
			t.Fatalf("ProjectReflexion: %v", err)
		}
		if err := proj.ProjectMemoryRecord(ctx, "ws-1", "m1", "Lean 4 Gate", "Zero sorry or axiom allowed"); err != nil {
			t.Fatalf("ProjectMemoryRecord: %v", err)
		}
	}

	sum, err := svc.Summary(ctx, "ws-1")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	// 2 (KB) + 1 (Tip) + 2 (QA) + 1 (Reflexion) + 1 (Memory) = 7 nodes, 2 edges.
	if sum.TotalNodes != 7 || sum.TotalEdges != 2 {
		t.Fatalf("expected 7 nodes and 2 edges, got nodes=%d edges=%d", sum.TotalNodes, sum.TotalEdges)
	}

	mem, err := svc.GetNode(ctx, "ws-1", "MEM-m1")
	if err != nil || mem.Kind != domain.NodeConstraint || mem.Metadata["projection_source"] != "memory_index" {
		t.Fatalf("unexpected memory node: %+v err=%v", mem, err)
	}

	// Ensure workspace isolation.
	other, err := svc.Summary(ctx, "ws-2")
	if err != nil || other.TotalNodes != 0 || other.TotalEdges != 0 {
		t.Fatalf("cross-workspace leakage detected: %+v err=%v", other, err)
	}
}
