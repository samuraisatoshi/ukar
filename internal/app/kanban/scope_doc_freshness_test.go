package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeFreshness struct {
	fresh  bool
	source string
	err    error
}

func (f *fakeFreshness) CheckFreshness(_ context.Context, _, _ string) (bool, string, error) {
	return f.fresh, f.source, f.err
}

func TestScopeDocFreshness_NilPort_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	if err := svc.checkScopeDocFreshness(context.Background(), testCard("CD-1")); err != nil {
		t.Errorf("nil port should not block: %v", err)
	}
}

func TestScopeDocFreshness_NoDocFound_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ScopeDocFreshness = &fakeFreshness{fresh: false, source: ""}
	if err := svc.checkScopeDocFreshness(context.Background(), testCard("CD-1")); err != nil {
		t.Errorf("missing doc should not block: %v", err)
	}
}

func TestScopeDocFreshness_SearchError_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ScopeDocFreshness = &fakeFreshness{err: errors.New("vault offline")}
	if err := svc.checkScopeDocFreshness(context.Background(), testCard("CD-1")); err != nil {
		t.Errorf("search error should not block: %v", err)
	}
}

func TestScopeDocFreshness_DocFound_Implemented_NoBlock(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ScopeDocFreshness = &fakeFreshness{fresh: true, source: "12-Scope-Docs/CD-1.md"}
	if err := svc.checkScopeDocFreshness(context.Background(), testCard("CD-1")); err != nil {
		t.Errorf("implemented doc should not block: %v", err)
	}
}

func TestScopeDocFreshness_DocFound_Stale_Blocks(t *testing.T) {
	svc := newTestCardSvc(t)
	svc.ports.ScopeDocFreshness = &fakeFreshness{fresh: false, source: "12-Scope-Docs/CD-1.md"}
	err := svc.checkScopeDocFreshness(context.Background(), testCard("CD-1"))
	if !errors.Is(err, kanban.ErrScopeDocStale) {
		t.Errorf("stale doc: got %v, want ErrScopeDocStale", err)
	}
}

// helpers

func newTestCardSvc(t *testing.T) *CardService {
	t.Helper()
	gr := newFakeGateRepo()
	cr := newFakeCardRepo()
	return NewCardService(CardPorts{
		Reader: cr, Writer: cr, Criteria: cr, Links: cr,
		Board: &fakeBoardRepo{}, Gates: gr,
	}, newClock(), "WS_TEST")
}

func testCard(id string) kanban.Card {
	c := kanban.Card{ID: id, Title: "test"}
	for i := range c.Criteria {
		c.Criteria[i].Met = true
	}
	return c
}
