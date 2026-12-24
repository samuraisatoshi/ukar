package main

import (
	"context"
	"testing"
	"time"

	ctapp "github.com/samuraisatoshi/ukar/internal/app/cardtask"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	ctdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

type fakeOntoRepo struct {
	nodes map[string]ontodomain.OntologyNode
	edges map[string]ontodomain.OntologyEdge
}

func newFakeOntoRepo() *fakeOntoRepo {
	return &fakeOntoRepo{
		nodes: map[string]ontodomain.OntologyNode{},
		edges: map[string]ontodomain.OntologyEdge{},
	}
}

func (r *fakeOntoRepo) UpsertNode(_ context.Context, n ontodomain.OntologyNode) error {
	r.nodes[n.WorkspaceID+":"+n.ID] = n
	return nil
}
func (r *fakeOntoRepo) GetNode(_ context.Context, ws, id string) (ontodomain.OntologyNode, error) {
	n, ok := r.nodes[ws+":"+id]
	if !ok {
		return ontodomain.OntologyNode{}, ontodomain.ErrNotFound
	}
	return n, nil
}
func (r *fakeOntoRepo) ListNodes(_ context.Context, ws string, _ ontodomain.NodeFilter) ([]ontodomain.OntologyNode, error) {
	var out []ontodomain.OntologyNode
	for _, n := range r.nodes {
		if n.WorkspaceID == ws {
			out = append(out, n)
		}
	}
	return out, nil
}
func (r *fakeOntoRepo) DeleteNode(_ context.Context, ws, id string) error {
	delete(r.nodes, ws+":"+id)
	return nil
}
func (r *fakeOntoRepo) UpsertEdge(_ context.Context, e ontodomain.OntologyEdge) error {
	r.edges[e.WorkspaceID+":"+e.ID] = e
	return nil
}
func (r *fakeOntoRepo) GetEdge(_ context.Context, ws, id string) (ontodomain.OntologyEdge, error) {
	e, ok := r.edges[ws+":"+id]
	if !ok {
		return ontodomain.OntologyEdge{}, ontodomain.ErrNotFound
	}
	return e, nil
}
func (r *fakeOntoRepo) ListEdges(_ context.Context, ws string, filter ontodomain.EdgeFilter) ([]ontodomain.OntologyEdge, error) {
	var out []ontodomain.OntologyEdge
	for _, e := range r.edges {
		if e.WorkspaceID != ws {
			continue
		}
		if filter.FromKind != "" && e.FromKind != filter.FromKind {
			continue
		}
		if filter.FromID != "" && e.FromID != filter.FromID {
			continue
		}
		if filter.ToKind != "" && e.ToKind != filter.ToKind {
			continue
		}
		if filter.ToID != "" && e.ToID != filter.ToID {
			continue
		}
		if filter.Kind != "" && e.Kind != filter.Kind {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}
func (r *fakeOntoRepo) UpdateEdgeStatus(_ context.Context, ws, id string, s ontodomain.LifecycleStatus, _ string) error {
	e, ok := r.edges[ws+":"+id]
	if !ok {
		return ontodomain.ErrNotFound
	}
	e.Status = s
	r.edges[ws+":"+id] = e
	return nil
}
func (r *fakeOntoRepo) DeleteEdge(_ context.Context, ws, id string) error {
	delete(r.edges, ws+":"+id)
	return nil
}
func (r *fakeOntoRepo) Lineage(_ context.Context, _ string, _ ontodomain.EndpointKind, _ string, _ ontodomain.LineageDirection, _ int) (ontodomain.LineageResult, error) {
	return ontodomain.LineageResult{}, nil
}
func (r *fakeOntoRepo) Summary(_ context.Context, _ string) (ontodomain.Summary, error) {
	return ontodomain.Summary{}, nil
}

func TestOntologyBridge_RoadmapAndEpicEmissionValidUnderTBox(t *testing.T) {
	tbox, err := ontology.LoadDomainTBox()
	if err != nil {
		t.Fatalf("load tbox: %v", err)
	}
	repo := newFakeOntoRepo()
	svc := ontoapp.NewService(repo, repo, tbox)
	bridge := newOntologyBridge(svc, nil)

	ctx := context.Background()
	ws := "ws-onto"
	bridge.EmitReleaseObjective(ctx, ws, "rel-1", "Semantic Core", "Goal", "v2.0.0", "active")
	bridge.EmitItemCapability(ctx, ws, "item-1", "rel-1", "Top-down ontology", "Desc", "planned")
	bridge.LinkEpicToItem(ctx, ws, "item-1", "EP-10")
	bridge.EmitEpicOntology(ctx, ws, "EP-10", "Board Hooks", "Desc", "in_progress", kbapp.EpicOntologyHints{
		ObjectiveID:  "OBJ-REL-rel-1",
		ProblemID:    "PROB-NO-ONTOLOGY",
		ProblemTitle: "Missing business ontology",
	})

	if _, err := repo.GetNode(ctx, ws, "OBJ-REL-rel-1"); err != nil {
		t.Fatalf("expected release objective node: %v", err)
	}
	if _, err := repo.GetNode(ctx, ws, "CAP-ITEM-item-1"); err != nil {
		t.Fatalf("expected item capability node: %v", err)
	}
	if _, err := repo.GetNode(ctx, ws, "CAP-EP-10"); err != nil {
		t.Fatalf("expected epic capability node: %v", err)
	}
	if _, err := repo.GetNode(ctx, ws, "PROB-NO-ONTOLOGY"); err != nil {
		t.Fatalf("expected problem node: %v", err)
	}
	if len(repo.edges) < 6 {
		t.Fatalf("expected >= 6 TBox-validated edges emitted, got %d", len(repo.edges))
	}
}

func TestOntologyBridge_CardQADecisionAndBriefValidUnderTBox(t *testing.T) {
	tbox, err := ontology.LoadDomainTBox()
	if err != nil {
		t.Fatalf("load tbox: %v", err)
	}
	repo := newFakeOntoRepo()
	svc := ontoapp.NewService(repo, repo, tbox)
	bridge := newOntologyBridge(svc, nil)
	ctx := context.Background()
	ws := "ws-onto"

	card := kanban.Card{
		ID:          "CD-42",
		WorkspaceID: ws,
		Title:       "Ontology Card",
		Description: "Enforce rule",
		EpicID:      "EP-10",
		Status:      kanban.StatusGrooming,
		Criteria: []kanban.Criterion{
			{Description: "[BR-TAX-1] Validate tax", RuleID: "BR-TAX-1"},
		},
	}
	card.SetOntologyRefs(kanban.CardOntologyRefs{
		ProblemRef:    "PROB-TAX",
		ObjectiveRef:  "OBJ-TAX",
		RuleRefs:      []string{"BR-RULE-2"},
		InvariantRefs: []string{"INV-1"},
	})
	bridge.EmitCardOntology(ctx, ws, card)
	bridge.OnQADecided(ctx, ws, sessionqa.QAItem{
		Channel:   "CD-42",
		EntryID:   "Q001-tbox",
		Question:  "Where should ontology adapters live?",
		Decision:  "Keep adapters in cmd/ukar-core to preserve archtest isolation.",
		DecidedBy: "architect",
	})

	brief, err := bridge.QueryBrief(ctx, ws, "Ontology Card tax", "rule", 4)
	if err != nil {
		t.Fatalf("query brief: %v", err)
	}
	if brief == "" {
		t.Fatalf("expected non-empty ontology brief")
	}
	if _, err := repo.GetNode(ctx, ws, "DEC-QA-CD-42-Q001-tbox"); err != nil {
		t.Fatalf("expected decision node: %v", err)
	}
	if _, err := repo.GetNode(ctx, ws, "BR-TAX-1"); err != nil {
		t.Fatalf("expected criterion rule node: %v", err)
	}
}

var _ = ctapp.OntologyEmitter((*ontologyBridge)(nil))

func TestOntologyBridge_TaskContractEmissionValidUnderTBox(t *testing.T) {
	tbox, err := ontology.LoadDomainTBox()
	if err != nil {
		t.Fatalf("load tbox: %v", err)
	}
	repo := newFakeOntoRepo()
	svc := ontoapp.NewService(repo, repo, tbox)
	bridge := newOntologyBridge(svc, nil)
	ctx := context.Background()
	ws := "ws-onto"

	contract, err := ctdomain.NewTaskContract(
		"CT-42A", "CD-42", "Enforce TBox rules",
		ctdomain.Unit{Type: ctdomain.UnitClass, Name: "app/onto.Checker"},
		nil, nil, []string{"INV-42"}, []string{"Enforce BR-42"}, nil, nil, []int{0},
	)
	if err != nil {
		t.Fatalf("new task contract: %v", err)
	}
	contract = contract.WithOntologyRefs([]string{"BR-42"}, "CAP-42", []string{"PROB-42"})
	task, err := ctdomain.NewCardTask("CT-42A", contract, time.Now().UTC())
	if err != nil {
		t.Fatalf("new card task: %v", err)
	}
	bridge.EmitTaskOntology(ctx, ws, task)

	for _, id := range []string{"BR-42", "INV-42", "CAP-42", "PROB-42"} {
		if _, err := repo.GetNode(ctx, ws, id); err != nil {
			t.Fatalf("expected node %s: %v", id, err)
		}
	}
	if len(repo.edges) != 4 {
		t.Fatalf("expected 4 planned task edges (enforced_by, verified_by, realized_by, addresses), got %d", len(repo.edges))
	}
	seenRel := map[ontodomain.RelationKind]bool{}
	for _, e := range repo.edges {
		if e.Status != ontodomain.StatusPlanned {
			t.Fatalf("expected planned edge status, got %s", e.Status)
		}
		seenRel[e.Kind] = true
	}
	for _, rel := range []ontodomain.RelationKind{ontodomain.RelEnforcedBy, ontodomain.RelVerifiedBy, ontodomain.RelRealizedBy, ontodomain.RelAddresses} {
		if !seenRel[rel] {
			t.Fatalf("missing expected relation %s in emitted edges", rel)
		}
	}
}
