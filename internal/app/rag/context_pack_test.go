package ragapp

import (
	"context"
	"errors"
	"testing"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

type fakePackCardReader struct{ items []domrag.PackItem }

func (f fakePackCardReader) LoadCardPackItems(context.Context, string, string) ([]domrag.PackItem, error) {
	return f.items, nil
}

type fakePackOntoReader struct{ items []domrag.PackItem }

func (f fakePackOntoReader) LoadOntologyPackItems(context.Context, string, string, bool) ([]domrag.PackItem, error) {
	return f.items, nil
}

type fakePackKBReader struct{ err error }

func (f fakePackKBReader) LoadKBPackItems(context.Context, string, string) ([]domrag.PackItem, error) {
	return nil, f.err
}

func TestContextPackService_BudgetAndWarningIsolation(t *testing.T) {
	svc := NewContextPackService(ContextPackPorts{
		Cards: fakePackCardReader{items: []domrag.PackItem{
			{ID: "CD-1", Category: "decision", Title: "Card", Content: "Implement pack", Priority: 80, TokenCount: 20, EvidenceRef: "card:CD-1"},
		}},
		Ontology: fakePackOntoReader{items: []domrag.PackItem{
			{ID: "OBJ-1", Category: "objective", Title: "Obj", Content: "Goal", Priority: 100, TokenCount: 25, EvidenceRef: "obj:1"},
			{ID: "BR-1", Category: "business_rule", Title: "Rule", Content: "Strict cap", Priority: 90, TokenCount: 90, EvidenceRef: "rule:1"},
		}},
		KB: fakePackKBReader{err: errors.New("kb down")},
	})

	pack, err := svc.Assemble(context.Background(), domrag.ContextPackRequest{
		WorkspaceID: "ws-1",
		CardID:      "CD-1",
		MaxTokens:   60,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pack.TotalTokens > 60 {
		t.Fatalf("budget exceeded: %d > 60", pack.TotalTokens)
	}
	if len(pack.Objectives) != 1 || len(pack.Decisions) != 1 || pack.TrimmedCount != 1 {
		t.Fatalf("unexpected pack layout: %+v", pack)
	}
	if len(pack.Warnings) != 1 {
		t.Fatalf("expected isolated kb warning, got %+v", pack.Warnings)
	}
}

func TestContextPackService_RequiresWorkspace(t *testing.T) {
	svc := NewContextPackService(ContextPackPorts{})
	_, err := svc.Assemble(context.Background(), domrag.ContextPackRequest{CardID: "CD-1"})
	if !errors.Is(err, ErrWorkspaceRequired) {
		t.Fatalf("expected ErrWorkspaceRequired, got %v", err)
	}
}
