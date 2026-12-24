package main

import (
	"context"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

func TestDomainMapOntologyAdapter_AllEmissionsValidUnderTBox(t *testing.T) {
	tbox, err := ontology.LoadDomainTBox()
	if err != nil {
		t.Fatalf("load tbox: %v", err)
	}
	repo := newFakeOntoRepo()
	svc := ontoapp.NewService(repo, repo, tbox)
	adapter := newDomainMapOntologyAdapter(svc, nil, nil, nil, nil)

	ctx := context.Background()
	ws := "ws-dm-onto"
	prodEnt := domainmap.CodeEntity{
		FQN:         "app/ledger.Checker",
		Kind:        domainmap.EntityKindStruct,
		Name:        "Checker",
		File:        "internal/app/ledger/checker.go",
		ContentHash: "hash-checker",
	}
	testEnt := domainmap.CodeEntity{
		FQN:         "app/ledger.TestChecker",
		Kind:        domainmap.EntityKindFunc,
		Name:        "TestChecker",
		File:        "internal/app/ledger/checker_test.go",
		Line:        12,
		ContentHash: "hash-test",
	}

	_ = adapter.RecordCodeTagBinding(ctx, ws, domainmap.OntologyTag{
		Kind:      domainmap.TagRule,
		ID:        "BR-LEDGER-01",
		EntityFQN: prodEnt.FQN,
		File:      prodEnt.File,
		Line:      5,
		Evidence:  "checker.go:5",
		Note:      "Reject negative amounts",
	}, prodEnt.ContentHash)
	_ = adapter.RecordCodeTagBinding(ctx, ws, domainmap.OntologyTag{
		Kind:      domainmap.TagCapability,
		ID:        "CAP-LEDGER",
		EntityFQN: prodEnt.FQN,
		File:      prodEnt.File,
		Line:      3,
		Evidence:  "checker.go:3",
	}, prodEnt.ContentHash)
	_ = adapter.PromoteUnitBinding(ctx, ws, dmapp.ActiveWorkUnit{
		CardID:          "CD-1",
		TaskID:          "CT-1A",
		UnitName:        "ledger.Checker",
		ImplementsRules: []string{"BR-LEDGER-02"},
		InvariantsRef:   []string{"INV-LEDGER-01"},
	}, prodEnt)
	_ = adapter.PromoteTestVerification(ctx, ws, prodEnt.FQN, prodEnt.ContentHash, testEnt)
	_ = adapter.LinkCodeToICG(ctx, ws, prodEnt, "ICG-DB-1", "reads_datastore", "go-sql/db_access")

	edges, err := repo.ListEdges(ctx, ws, ontodomain.EdgeFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) < 7 {
		t.Fatalf("expected >= 7 TBox-valid edges (ast tags + unit + verified_by + icg), got %d", len(edges))
	}
	verifiedCount := 0
	icgCount := 0
	for _, e := range edges {
		if e.Status == ontodomain.StatusVerified {
			verifiedCount++
		}
		if e.ToKind == ontodomain.EndpointICGEntity && e.Kind == ontodomain.RelReadsDatastore {
			icgCount++
		}
	}
	if verifiedCount == 0 {
		t.Fatalf("expected promoted verified edges, got 0")
	}
	if icgCount != 1 {
		t.Fatalf("expected 1 ICG reads_datastore edge, got %d", icgCount)
	}
}

func TestDomainMapOntologyAdapter_StaleHashTransitionsToDrifted(t *testing.T) {
	tbox, err := ontology.LoadDomainTBox()
	if err != nil {
		t.Fatalf("load tbox: %v", err)
	}
	repo := newFakeOntoRepo()
	svc := ontoapp.NewService(repo, repo, tbox)
	adapter := newDomainMapOntologyAdapter(svc, nil, nil, nil, nil)
	ctx := context.Background()
	ws := "ws-drift"
	prodEnt := domainmap.CodeEntity{FQN: "pkg/pay.Charge", Name: "Charge", File: "pay.go", ContentHash: "h1"}
	testEnt := domainmap.CodeEntity{FQN: "pkg/pay.TestCharge", Name: "TestCharge", File: "pay_test.go", ContentHash: "t1"}

	_ = adapter.RecordCodeTagBinding(ctx, ws, domainmap.OntologyTag{
		Kind: domainmap.TagRule, ID: "BR-PAY-1", EntityFQN: prodEnt.FQN, File: prodEnt.File, Line: 2, Evidence: "pay.go:2",
	}, "h1")
	_ = adapter.PromoteTestVerification(ctx, ws, prodEnt.FQN, "h2-stale", testEnt)

	edges, _ := repo.ListEdges(ctx, ws, ontodomain.EdgeFilter{FromID: "BR-PAY-1", ToID: prodEnt.FQN, Kind: ontodomain.RelEnforcedBy})
	if len(edges) != 1 || edges[0].Status != ontodomain.StatusDrifted {
		t.Fatalf("expected stale hash to downgrade edge to drifted, got %+v", edges)
	}
}
