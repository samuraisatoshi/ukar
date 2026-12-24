package dmapp

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type deltaFakeClock struct{ now time.Time }

func (c deltaFakeClock) Now() time.Time { return c.now }

type deltaEmptyRelReader struct{}

func (deltaEmptyRelReader) Get(context.Context, string, string, domainmap.RelationKind) (domainmap.Relation, error) {
	return domainmap.Relation{}, domainmap.ErrNotFound
}
func (deltaEmptyRelReader) List(context.Context, string) ([]domainmap.Relation, error) {
	return nil, nil
}

func TestDeltaRAGWorker_BypassesCooldownAndIndexesOnlyAffected(t *testing.T) {
	now := time.Date(2026, 12, 19, 2, 0, 0, 0, time.UTC)
	clk := deltaFakeClock{now: now}
	reader := &stubEntityReader{entities: []domainmap.CodeEntity{
		{WorkspaceID: "ws-1", FQN: "pkg.One", Kind: domainmap.EntityKindFunc, Name: "One", File: "one.go", Line: 1},
		{WorkspaceID: "ws-1", FQN: "pkg.Two", Kind: domainmap.EntityKindFunc, Name: "Two", File: "two.go", Line: 1},
	}}
	port := &captureOntoRAGPort{}
	idxSvc := NewRAGIndexService(reader, deltaEmptyRelReader{}, port, clk)
	ontoIdx := NewOntologyRAGIndexer(fakeOntoDocSource{nodes: []OntologyRAGNode{
		{ID: "BR-1", Kind: "business_rule", Title: "One rule", Status: "planned"},
		{ID: "BR-2", Kind: "business_rule", Title: "Other rule", Status: "planned"},
	}}, port)
	idxSvc.SetOntologyIndexer(ontoIdx)

	// Record a recent full run so cooldown would block IndexAll(force=false).
	if _, err := idxSvc.IndexAll(context.Background(), "ws-1", false); err != nil {
		t.Fatalf("initial IndexAll: %v", err)
	}
	if err := idxSvc.Cooldown("ws-1", false); err != domainmap.ErrReindexRateLimited {
		t.Fatalf("expected cooldown active, got %v", err)
	}
	port.docs = nil

	q := NewDeltaIndexQueue()
	q.Enqueue(DeltaEvent{WorkspaceID: "ws-1", Kind: DeltaChangeFile, Key: "one.go", At: now})
	q.Enqueue(DeltaEvent{WorkspaceID: "ws-1", Kind: DeltaChangeOntology, Key: "BR-1", At: now})

	worker := NewDeltaRAGWorker(q, idxSvc, WithDeltaTimings(0, time.Second, 50*time.Millisecond))
	ok, err := worker.StepOnce(context.Background())
	if err != nil || !ok {
		t.Fatalf("StepOnce: ok=%v err=%v", ok, err)
	}
	if len(port.docs) != 2 {
		t.Fatalf("want exactly 2 delta docs (pkg.One + onto:BR-1), got %+v", port.docs)
	}
	ids := map[string]bool{}
	for _, d := range port.docs {
		ids[d.ID] = true
	}
	if !ids["pkg.One"] || !ids["onto:BR-1"] {
		t.Fatalf("unexpected delta doc IDs: %+v", ids)
	}
}
