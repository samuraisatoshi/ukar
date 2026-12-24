package dmapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type fakeOntologySink struct {
	units         []ActiveWorkUnit
	icg           []ICGResourceRef
	tagBindings   []domainmap.OntologyTag
	unitPromos    []string
	verifications []string
	icgLinks      []string
}

func (f *fakeOntologySink) ListActiveWorkUnits(_ context.Context, _ string) ([]ActiveWorkUnit, error) {
	return f.units, nil
}
func (f *fakeOntologySink) ListICGResources(_ context.Context, _ string) ([]ICGResourceRef, error) {
	return f.icg, nil
}
func (f *fakeOntologySink) RecordCodeTagBinding(_ context.Context, _ string, tag domainmap.OntologyTag, _ string) error {
	f.tagBindings = append(f.tagBindings, tag)
	return nil
}
func (f *fakeOntologySink) PromoteUnitBinding(_ context.Context, _ string, unit ActiveWorkUnit, e domainmap.CodeEntity) error {
	f.unitPromos = append(f.unitPromos, unit.TaskID+"->"+e.FQN)
	return nil
}
func (f *fakeOntologySink) PromoteTestVerification(_ context.Context, _ string, targetFQN, _ string, testEntity domainmap.CodeEntity) error {
	f.verifications = append(f.verifications, testEntity.FQN+" verifies "+targetFQN)
	return nil
}
func (f *fakeOntologySink) LinkCodeToICG(_ context.Context, _ string, e domainmap.CodeEntity, icgID, relKind, _ string) error {
	f.icgLinks = append(f.icgLinks, e.FQN+" --"+relKind+"--> "+icgID)
	return nil
}

type fakeTagScanner struct {
	tags []domainmap.OntologyTag
}

func (f fakeTagScanner) ScanScope(_ context.Context, _ string, _ []domainmap.CodeEntity) ([]domainmap.OntologyTag, error) {
	return f.tags, nil
}

func TestOntologyEnrichmentPass_ReconcilesTagsUnitsTestsAndICG(t *testing.T) {
	entities := []domainmap.CodeEntity{
		{
			FQN:         "github.com/samuraisatoshi/ukar/internal/app/ledger.Checker",
			Kind:        domainmap.EntityKindStruct,
			Name:        "Checker",
			Package:     "internal/app/ledger",
			File:        "internal/app/ledger/checker.go",
			ContentHash: "h-checker",
		},
		{
			FQN:         "github.com/samuraisatoshi/ukar/internal/infra/postgres.PgLedgerRepo",
			Kind:        domainmap.EntityKindStruct,
			Name:        "PgLedgerRepo",
			Package:     "internal/infra/postgres",
			File:        "internal/infra/postgres/pg_ledger_repo.go",
			ContentHash: "h-pg",
		},
		{
			FQN:         "github.com/samuraisatoshi/ukar/internal/app/ledger.TestChecker",
			Kind:        domainmap.EntityKindFunc,
			Name:        "TestChecker",
			Package:     "internal/app/ledger",
			File:        "internal/app/ledger/checker_test.go",
			ContentHash: "h-test",
		},
	}
	relations := []domainmap.Relation{
		{
			From: "github.com/samuraisatoshi/ukar/internal/app/ledger.TestChecker",
			To:   "github.com/samuraisatoshi/ukar/internal/app/ledger.Checker",
			Kind: domainmap.RelationKindCalls,
		},
	}
	roles := []domainmap.EntityRole{
		{
			FQN:    "github.com/samuraisatoshi/ukar/internal/infra/postgres.PgLedgerRepo",
			Role:   domainmap.SecRoleDBAccess,
			RuleID: "go-sql/db_access",
		},
	}
	sink := &fakeOntologySink{
		units: []ActiveWorkUnit{
			{
				CardID:            "CD-1",
				TaskID:            "CT-1A",
				UnitName:          "ledger.Checker",
				ImplementsRules:   []string{"BR-1"},
				TargetsCapability: "CAP-LEDGER",
			},
		},
		icg: []ICGResourceRef{
			{ID: "ICG-PG-LEDGER", TypeID: "cloudsql_postgres", Name: "ledger"},
		},
	}
	scanner := fakeTagScanner{
		tags: []domainmap.OntologyTag{
			{Kind: domainmap.TagRule, ID: "BR-AST-1", EntityFQN: "github.com/samuraisatoshi/ukar/internal/app/ledger.Checker", Evidence: "checker.go:10"},
		},
	}

	opts := domainmap.ExtractOptions{WorkspaceID: "ws-1", Root: "/tmp/repo"}
	if err := runOntologyEnrichmentPass(context.Background(), scanner, sink, opts, entities, relations, roles); err != nil {
		t.Fatalf("runOntologyEnrichmentPass: %v", err)
	}
	if len(sink.tagBindings) != 1 || sink.tagBindings[0].ID != "BR-AST-1" {
		t.Fatalf("expected AST tag binding, got %+v", sink.tagBindings)
	}
	if len(sink.unitPromos) != 1 || sink.unitPromos[0] != "CT-1A->github.com/samuraisatoshi/ukar/internal/app/ledger.Checker" {
		t.Fatalf("expected unit binding promotion, got %v", sink.unitPromos)
	}
	if len(sink.verifications) != 1 {
		t.Fatalf("expected test verification promotion, got %v", sink.verifications)
	}
	if len(sink.icgLinks) != 1 || sink.icgLinks[0] != "github.com/samuraisatoshi/ukar/internal/infra/postgres.PgLedgerRepo --reads_datastore--> ICG-PG-LEDGER" {
		t.Fatalf("expected ICG datastore link, got %v", sink.icgLinks)
	}
}
