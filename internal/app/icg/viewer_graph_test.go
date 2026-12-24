package icgapp

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

func TestBuildIcgGraphDataNodesCarryCategoryAndConsoleURL(t *testing.T) {
	g := icg.Graph{
		Env: "prod",
		Entities: []icg.Entity{
			{ID: "e1", TypeID: "service", Env: "prod", Name: "svc1", Metadata: meta(t, "project", "p1", "region", "us-central1"), ComplianceStatus: icg.StatusCompliant},
			{ID: "e2", TypeID: "bucket", Env: "prod", Name: "bkt1", ComplianceStatus: icg.StatusWarning},
			{ID: "e3", TypeID: "some_future_kind", Env: "prod", Name: "x1", ComplianceStatus: icg.StatusUnknown},
		},
	}
	data := BuildIcgGraphData(g)
	if len(data.Nodes) != 3 {
		t.Fatalf("len(Nodes) = %d, want 3", len(data.Nodes))
	}
	byID := map[string]IcgGraphNode{}
	for _, n := range data.Nodes {
		byID[n.ID] = n
	}
	if got := byID["e1"]; got.Category != "compute" || !got.HasConsoleURL || got.ConsoleURL == "" {
		t.Errorf("e1 = %+v, want category=compute and a console URL", got)
	}
	if got := byID["e2"]; got.Category != "storage" || got.ComplianceStatus != "warning" {
		t.Errorf("e2 = %+v, want category=storage, compliance_status=warning", got)
	}
	if got := byID["e3"]; got.Category != CategoryOther || got.HasConsoleURL {
		t.Errorf("e3 = %+v, want category=other and no console URL (unmapped type, no metadata)", got)
	}
}

func TestBuildIcgGraphDataAggregatesCategoryEdgesAcrossBoundaries(t *testing.T) {
	g := icg.Graph{
		Env: "prod",
		Entities: []icg.Entity{
			{ID: "svc1", TypeID: "service", Env: "prod", Name: "svc1"},       // compute
			{ID: "svc2", TypeID: "service", Env: "prod", Name: "svc2"},       // compute
			{ID: "bkt1", TypeID: "bucket", Env: "prod", Name: "bkt1"},        // storage
			{ID: "sa1", TypeID: "service_account", Env: "prod", Name: "sa1"}, // iam
		},
		Edges: []icg.Edge{
			{ID: "ed1", FromID: "svc1", ToID: "bkt1", RelationType: "uses"},
			{ID: "ed2", FromID: "svc2", ToID: "bkt1", RelationType: "uses"},
			{ID: "ed3", FromID: "svc1", ToID: "sa1", RelationType: "uses"},
			{ID: "ed4", FromID: "svc1", ToID: "svc2", RelationType: "calls"}, // same category, no boundary crossed
		},
	}
	data := BuildIcgGraphData(g)
	if len(data.Edges) != 4 {
		t.Fatalf("len(Edges) = %d, want 4 (node-level edges preserved 1:1)", len(data.Edges))
	}

	weight := map[[2]string]int{}
	for _, ce := range data.CategoryEdges {
		weight[[2]string{ce.Source, ce.Target}] = ce.Weight
	}
	if weight[[2]string{"compute", "storage"}] != 2 {
		t.Errorf("compute->storage weight = %d, want 2 (svc1->bkt1, svc2->bkt1)", weight[[2]string{"compute", "storage"}])
	}
	if weight[[2]string{"compute", "iam"}] != 1 {
		t.Errorf("compute->iam weight = %d, want 1", weight[[2]string{"compute", "iam"}])
	}
	if _, ok := weight[[2]string{"compute", "compute"}]; ok {
		t.Error("compute->compute self-loop must not appear in CategoryEdges")
	}

	countByCat := map[string]int{}
	for _, c := range data.Categories {
		countByCat[c.Category] = c.Count
	}
	if countByCat["compute"] != 2 || countByCat["storage"] != 1 || countByCat["iam"] != 1 {
		t.Errorf("Categories counts = %+v, want compute=2 storage=1 iam=1", countByCat)
	}
}

func TestBuildIcgGraphDataEmptyGraph(t *testing.T) {
	data := BuildIcgGraphData(icg.Graph{Env: "prod"})
	if len(data.Nodes) != 0 || len(data.Edges) != 0 || len(data.Categories) != 0 || len(data.CategoryEdges) != 0 {
		t.Errorf("BuildIcgGraphData(empty) = %+v, want all-empty slices", data)
	}
}
