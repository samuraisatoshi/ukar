package main

// relation_consumer_adapter_test.go — CD-CONTRACT-C2: proves relationConsumerAdapter
// queries the REVERSE direction (who consumes fqn), not dmapp.ImpactService's
// forward direction (what fqn depends on). This is the exact bug the C1 review
// flagged: a fake mocking the correct semantics would never catch a real adapter
// wired backwards, so this test exercises the real Query call and asserts on the
// query string plus the From/To field mapping.

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type fakeRelationQuerier struct {
	relations map[string][]domainmap.Relation // keyed by the query string it was called with
	calledWS  string
	calledQ   string
	err       error
}

func (f *fakeRelationQuerier) Query(_ context.Context, workspaceID, query string) ([]domainmap.Relation, error) {
	f.calledWS = workspaceID
	f.calledQ = query
	if f.err != nil {
		return nil, f.err
	}
	return f.relations[query], nil
}

func TestRelationConsumerAdapter_QueriesReverseDirection_ToFQN(t *testing.T) {
	q := &fakeRelationQuerier{}
	a := &relationConsumerAdapter{relations: q}

	if _, err := a.Consumers(context.Background(), "acme-api", "pkg.ContractSymbol"); err != nil {
		t.Fatalf("Consumers: %v", err)
	}
	if q.calledWS != "acme-api" {
		t.Fatalf("Query called with workspaceID=%q, want acme-api", q.calledWS)
	}
	if q.calledQ != "to:pkg.ContractSymbol" {
		t.Fatalf("Query called with query=%q, want %q (reverse — edges pointing AT fqn)", q.calledQ, "to:pkg.ContractSymbol")
	}
}

func TestRelationConsumerAdapter_ReturnsFrom_NotTo_NotFQNItself(t *testing.T) {
	// Fixture: a consumer calls the contract symbol — from=consumer, to=fqn.
	// The critical assertion: the adapter must surface "pkg.Consumer" (the
	// caller), never "pkg.ContractSymbol" (the fqn itself) and never anything
	// from a forward/Impact-style traversal (what the fqn depends on).
	q := &fakeRelationQuerier{relations: map[string][]domainmap.Relation{
		"to:pkg.ContractSymbol": {
			{From: "pkg.Consumer", To: "pkg.ContractSymbol", Kind: domainmap.RelationKindCalls},
		},
	}}
	a := &relationConsumerAdapter{relations: q}

	consumers, err := a.Consumers(context.Background(), "acme-api", "pkg.ContractSymbol")
	if err != nil {
		t.Fatalf("Consumers: %v", err)
	}
	if len(consumers) != 1 || consumers[0] != "pkg.Consumer" {
		t.Fatalf("Consumers = %v, want [pkg.Consumer] (the From/caller side of the reverse edge)", consumers)
	}
	for _, c := range consumers {
		if c == "pkg.ContractSymbol" {
			t.Fatal("Consumers must not contain the fqn itself")
		}
	}
}

func TestRelationConsumerAdapter_MultipleConsumers_AllReturned(t *testing.T) {
	q := &fakeRelationQuerier{relations: map[string][]domainmap.Relation{
		"to:pkg.ContractSymbol": {
			{From: "pkg.ConsumerA", To: "pkg.ContractSymbol"},
			{From: "pkg.ConsumerB", To: "pkg.ContractSymbol"},
		},
	}}
	a := &relationConsumerAdapter{relations: q}

	consumers, err := a.Consumers(context.Background(), "acme-api", "pkg.ContractSymbol")
	if err != nil {
		t.Fatalf("Consumers: %v", err)
	}
	if len(consumers) != 2 {
		t.Fatalf("Consumers = %v, want 2 entries", consumers)
	}
}

func TestRelationConsumerAdapter_NoConsumers_EmptyNotError(t *testing.T) {
	q := &fakeRelationQuerier{relations: map[string][]domainmap.Relation{}}
	a := &relationConsumerAdapter{relations: q}

	consumers, err := a.Consumers(context.Background(), "acme-api", "pkg.Orphan")
	if err != nil {
		t.Fatalf("Consumers: %v", err)
	}
	if len(consumers) != 0 {
		t.Fatalf("Consumers = %v, want empty", consumers)
	}
}

func TestRelationConsumerAdapter_QueryErrorPropagates(t *testing.T) {
	q := &fakeRelationQuerier{err: errors.New("boom: domain map unavailable")}
	a := &relationConsumerAdapter{relations: q}

	_, err := a.Consumers(context.Background(), "acme-api", "pkg.Foo")
	if err == nil || err.Error() != "boom: domain map unavailable" {
		t.Fatalf("error = %v, want the raw Query error propagated", err)
	}
}
