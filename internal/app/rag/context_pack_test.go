package ragapp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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

type fakeEpisodicReader struct {
	items []domrag.PackItem
	err   error
	delay time.Duration
}

func (f fakeEpisodicReader) LoadEpisodicPackItems(ctx context.Context, _ string, _ string, _ int) ([]domrag.PackItem, error) {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return f.items, f.err
}

func TestContextPackService_OptionalEpisodicMemoryAndFailOpen(t *testing.T) {
	baseCards := fakePackCardReader{items: []domrag.PackItem{
		{ID: "CD-1", Category: "decision", Title: "Card", Content: "Ship safely", Priority: 80, TokenCount: 15, EvidenceRef: "card:CD-1"},
	}}

	// Healthy episodic reader injects high-signal lesson inside budget.
	svcOK := NewContextPackService(ContextPackPorts{
		Cards: baseCards,
		Episodic: fakeEpisodicReader{items: []domrag.PackItem{
			{ID: "EP-AG-1", Category: "kb_lesson", Title: "Antigen AG-1", Content: "Use canonical lowercase ws id", Priority: 95, TokenCount: 20, EvidenceRef: "episodic:AG-1"},
		}},
	})
	packOK, err := svcOK.Assemble(context.Background(), domrag.ContextPackRequest{
		WorkspaceID: "ws-1", CardID: "CD-1", MaxTokens: 100,
	})
	if err != nil || len(packOK.KBLessons) != 1 || packOK.KBLessons[0].ID != "EP-AG-1" || len(packOK.Warnings) != 0 {
		t.Fatalf("expected episodic lesson without warnings, got pack=%+v err=%v", packOK, err)
	}

	// Slow (>150ms) episodic reader degrades fail-open and still returns standalone pack.
	start := time.Now()
	svcSlow := NewContextPackService(ContextPackPorts{
		Cards:    baseCards,
		Episodic: fakeEpisodicReader{delay: 400 * time.Millisecond},
	})
	packSlow, err := svcSlow.Assemble(context.Background(), domrag.ContextPackRequest{
		WorkspaceID: "ws-1", CardID: "CD-1", MaxTokens: 100,
	})
	if err != nil || len(packSlow.Decisions) != 1 || len(packSlow.Warnings) != 1 || !strings.Contains(packSlow.Warnings[0], "episodic:") {
		t.Fatalf("expected fail-open pack with episodic warning, got pack=%+v err=%v", packSlow, err)
	}
	if time.Since(start) > 350*time.Millisecond {
		t.Fatalf("fail-open timeout exceeded budget: %v", time.Since(start))
	}
}
