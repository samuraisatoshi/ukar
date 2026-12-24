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
}
