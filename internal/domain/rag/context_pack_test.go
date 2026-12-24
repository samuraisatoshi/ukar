package rag

import "testing"

func TestAssembleBudgetedPack_RespectsBudgetAndDedup(t *testing.T) {
	items := []PackItem{
		{ID: "KB-1", Category: "kb_lesson", Content: "lesson", Priority: 50, TokenCount: 30, EvidenceRef: "kb:1"},
		{ID: "BR-1", Category: "business_rule", Content: "rule low", Priority: 40, TokenCount: 20, EvidenceRef: "rule:old"},
		{ID: "BR-1", Category: "business_rule", Content: "rule high", Priority: 90, TokenCount: 25, EvidenceRef: "rule:1"},
		{ID: "OBJ-1", Category: "objective", Content: "obj", Priority: 100, TokenCount: 40, EvidenceRef: "obj:1"},
		{ID: "DEC-1", Category: "decision", Content: "decision", Priority: 80, TokenCount: 50, EvidenceRef: "dec:1"},
	}

	kept, trimmed, total, refs := AssembleBudgetedPack(items, 80)
	if total > 80 {
		t.Fatalf("total tokens %d exceeded budget 80", total)
	}
	if len(kept) != 2 {
		t.Fatalf("expected 2 kept items (OBJ-1 + BR-1), got %+v", kept)
	}
	if kept[0].ID != "OBJ-1" || kept[1].ID != "BR-1" {
		t.Fatalf("unexpected order: %s, %s", kept[0].ID, kept[1].ID)
	}
	if kept[1].Priority != 90 || kept[1].Content != "rule high" {
		t.Fatalf("expected higher-priority dedup winner, got %+v", kept[1])
	}
	if trimmed != 2 {
		t.Fatalf("expected 2 trimmed items, got %d", trimmed)
	}
	if len(refs) != 2 || refs[0] != "obj:1" || refs[1] != "rule:1" {
		t.Fatalf("unexpected refs: %+v", refs)
	}
}

func TestAssembleBudgetedPack_EmptyAndZeroBudget(t *testing.T) {
	kept, trimmed, total, refs := AssembleBudgetedPack(nil, 0)
	if kept != nil || trimmed != 0 || total != 0 || refs != nil {
		t.Fatalf("expected empty result, got %v %d %d %v", kept, trimmed, total, refs)
	}
	if got := NormalizeContextPackBudget(0); got != DefaultContextPackTokens {
		t.Fatalf("expected default budget %d, got %d", DefaultContextPackTokens, got)
	}
	if got := NormalizeContextPackBudget(99999); got != MaxContextPackTokens {
		t.Fatalf("expected max budget %d, got %d", MaxContextPackTokens, got)
	}
}
