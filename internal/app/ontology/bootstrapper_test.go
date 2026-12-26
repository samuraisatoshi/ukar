package ontology_test

import (
	"context"
	"testing"

	apponto "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domonto "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	tboxloader "github.com/samuraisatoshi/ukar/internal/ontology"
)

type fakeDMSource struct {
	modules []apponto.DomainMapModule
	roles   []apponto.DomainMapRoleBinding
	epCards []apponto.EpicCardLink
}

func (f fakeDMSource) ListDomainMapModules(context.Context, string) ([]apponto.DomainMapModule, error) {
	return f.modules, nil
}
func (f fakeDMSource) ListSecurityRoleBindings(context.Context, string) ([]apponto.DomainMapRoleBinding, error) {
	return f.roles, nil
}
func (f fakeDMSource) ListEpicCardLinks(context.Context, string) ([]apponto.EpicCardLink, error) {
	return f.epCards, nil
}

func TestBootstrapper_MinesADRsSpecsModulesRolesAndEdges(t *testing.T) {
	tb, err := tboxloader.LoadDomainTBox()
	if err != nil {
		t.Fatalf("LoadDomainTBox: %v", err)
	}
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)
	src := fakeBootstrapSource{
		epics: []apponto.BootstrapItem{{ID: "EP-1", Title: "Billing"}},
		cards: []apponto.BootstrapItem{{ID: "CD-1", Title: "Idempotent charge"}},
		adrs:  []apponto.BootstrapItem{{ID: "ADR-001", Title: "ADR-001: Use Postgres", Metadata: map[string]string{"file": "docs/Decisions.md"}}},
		specs: []apponto.BootstrapItem{{ID: "SPEC-BILLING", Title: "Spec: billing", Metadata: map[string]string{"file": "spec/billing.spock"}}},
	}
	dm := fakeDMSource{
		modules: []apponto.DomainMapModule{
			{ModuleKey: "internal/domain/billing", Label: "internal/domain/billing", EntityCount: 12, TopEntityFQNs: []string{"billing.Charge", "billing.Invoice"}},
		},
		roles: []apponto.DomainMapRoleBinding{
			{Role: "http_handler", RuleID: "go-http", EntityFQN: "billing.HandleCharge", File: "internal/infra/httpapi/billing.go", Line: 42},
			{Role: "db_access", RuleID: "go-pg", EntityFQN: "billing.SaveCharge", File: "internal/infra/postgres/billing.go", Line: 19},
		},
		epCards: []apponto.EpicCardLink{{EpicID: "EP-1", CardID: "CD-1"}},
	}

	bs := apponto.NewDeterministicBootstrapper(svc, src).WithDomainMapSource(dm)
	rep, err := bs.Run(context.Background(), "ws1")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Epics != 1 || rep.Cards != 1 || rep.VaultADRs != 1 || rep.FormalSpecs != 1 {
		t.Fatalf("unexpected artifact counts: %+v", rep)
	}
	if rep.DomainModules != 1 || rep.SecurityConstraints != 2 {
		t.Fatalf("unexpected domainmap counts: %+v", rep)
	}
	if rep.Quarantined != 3 {
		t.Fatalf("expected 3 quarantined nodes (1 module + 2 security constraints), got %d", rep.Quarantined)
	}
	// 1 ADR edge + 1 spec edge + 2 module edges + 2 role edges + 1 epic->card edge = 7.
	if rep.EdgesLinked != 7 {
		t.Fatalf("expected 7 linked edges, got %d (%+v)", rep.EdgesLinked, rep)
	}

	modNode, err := svc.GetNode(context.Background(), "ws1", "CAP-MOD-INTERNAL-DOMAIN-BILLING")
	if err != nil {
		t.Fatalf("expected module capability node: %v", err)
	}
	if modNode.Status != domonto.StatusProposed || modNode.Metadata["quarantine"] != "proposed" {
		t.Fatalf("module node must enter quarantine: %+v", modNode)
	}

	// Promote module node, verify its edge with hash, reject http_handler constraint, and re-run bootstrap.
	ctx := context.Background()
	qp := apponto.NewQuarantinePromotionService(svc)
	if _, err := qp.Promote(ctx, "ws1", "CAP-MOD-INTERNAL-DOMAIN-BILLING", "curator", ""); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	edgeID := "boot:CAP-MOD-INTERNAL-DOMAIN-BILLING->realized_by->billing.Charge"
	if err := svc.UpdateEdgeStatus(ctx, "ws1", edgeID, domonto.StatusVerified, "hash123"); err != nil {
		t.Fatalf("UpdateEdgeStatus: %v", err)
	}
	// Verify ADR edge (mined via mine()) and link a non-boot edge ID for the 2nd module entity.
	adrEdgeID := "boot:DEC-ADR-ADR-001->verified_by->docs/Decisions.md"
	if err := svc.UpdateEdgeStatus(ctx, "ws1", adrEdgeID, domonto.StatusVerified, "adrhash"); err != nil {
		t.Fatalf("UpdateEdgeStatus ADR: %v", err)
	}
	if _, err := svc.LinkEdge(ctx, apponto.LinkEdgeInput{
		ID: "custom:billing-invoice", WorkspaceID: "ws1",
		FromKind: domonto.EndpointOntology, FromID: "CAP-MOD-INTERNAL-DOMAIN-BILLING",
		ToKind: domonto.EndpointCodeEntity, ToID: "billing.Invoice",
		Kind: domonto.RelRealizedBy, Status: domonto.StatusVerified,
		Provenance: domonto.ProvenanceVerifiedTest, TargetHash: "invhash",
	}); err != nil {
		t.Fatalf("LinkEdge custom: %v", err)
	}
	if _, err := qp.Reject(ctx, "ws1", "CONST-SEC-HTTP_HANDLER", "curator", "test noise"); err != nil {
		t.Fatalf("Reject: %v", err)
	}

	rep2, err := bs.Run(ctx, "ws1")
	if err != nil {
		t.Fatalf("re-Run: %v", err)
	}
	// Only CONST-SEC-DB_ACCESS remains newly quarantined (1 instead of 3).
	if rep2.Quarantined != 1 {
		t.Fatalf("expected only 1 remaining quarantined node on re-run, got %d", rep2.Quarantined)
	}
	modAfter, _ := svc.GetNode(ctx, "ws1", "CAP-MOD-INTERNAL-DOMAIN-BILLING")
	if modAfter.Status != domonto.StatusImplemented || modAfter.Metadata["promoted_by"] != "curator" || modAfter.Owner != "curator" {
		t.Fatalf("re-run regressed promoted node: %+v", modAfter)
	}
	edgeAfter, _ := svc.GetEdge(ctx, "ws1", edgeID)
	if edgeAfter.Status != domonto.StatusVerified || edgeAfter.TargetHash != "hash123" {
		t.Fatalf("re-run regressed verified edge: %+v", edgeAfter)
	}
	adrEdgeAfter, _ := svc.GetEdge(ctx, "ws1", adrEdgeID)
	if adrEdgeAfter.Status != domonto.StatusVerified || adrEdgeAfter.TargetHash != "adrhash" {
		t.Fatalf("re-run regressed mine() ADR verified edge: %+v", adrEdgeAfter)
	}
	customAfter, _ := svc.GetEdge(ctx, "ws1", "custom:billing-invoice")
	if customAfter.Status != domonto.StatusVerified || customAfter.TargetHash != "invhash" {
		t.Fatalf("re-run regressed non-boot curated edge: %+v", customAfter)
	}
	rejNode, _ := svc.GetNode(ctx, "ws1", "CONST-SEC-HTTP_HANDLER")
	if rejNode.Status != domonto.StatusDeprecated || rejNode.Metadata["rejected_by"] != "curator" {
		t.Fatalf("re-run regressed rejected node: %+v", rejNode)
	}
	rejEdge, _ := svc.GetEdge(ctx, "ws1", "boot:CONST-SEC-HTTP_HANDLER->enforced_by->billing.HandleCharge")
	if rejEdge.Status != domonto.StatusDeprecated {
		t.Fatalf("re-run revived edge on rejected node: %+v", rejEdge)
	}
}
