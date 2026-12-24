package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	ctapp "github.com/samuraisatoshi/ukar/internal/app/cardtask"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	apprd "github.com/samuraisatoshi/ukar/internal/app/roadmap"
	ctdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
)

type ontologyBridge struct {
	svc    *ontoapp.Service
	logger *slog.Logger
}

var (
	_ apprd.OntologyEmitter     = (*ontologyBridge)(nil)
	_ kbapp.OntologyEmitter     = (*ontologyBridge)(nil)
	_ kbapp.OntologyContextPort = (*ontologyBridge)(nil)
	_ ctapp.OntologyEmitter     = (*ontologyBridge)(nil)
)

func newOntologyBridge(svc *ontoapp.Service, logger *slog.Logger) *ontologyBridge {
	if svc == nil {
		return nil
	}
	return &ontologyBridge{svc: svc, logger: logger}
}

func (b *ontologyBridge) warn(msg string, args ...any) {
	if b != nil && b.logger != nil {
		b.logger.Warn(msg, args...)
	}
}

func (b *ontologyBridge) ensureNode(
	ctx context.Context,
	ws, id string,
	kind ontodomain.NodeKind,
	title, desc string,
	status ontodomain.LifecycleStatus,
	owner string,
	meta map[string]string,
) {
	if b == nil || b.svc == nil || ws == "" || id == "" {
		return
	}
	if _, err := b.svc.GetNode(ctx, ws, id); err == nil {
		return
	} else if !errors.Is(err, ontodomain.ErrNotFound) {
		b.warn("ontology bridge: get node failed", "ws", ws, "id", id, "err", err)
		return
	}
	b.upsertNode(ctx, ws, id, kind, title, desc, status, owner, meta)
}

func (b *ontologyBridge) upsertNode(
	ctx context.Context,
	ws, id string,
	kind ontodomain.NodeKind,
	title, desc string,
	status ontodomain.LifecycleStatus,
	owner string,
	meta map[string]string,
) {
	if b == nil || b.svc == nil || ws == "" || id == "" {
		return
	}
	if strings.TrimSpace(title) == "" {
		title = id
	}
	if !status.Valid() {
		status = ontodomain.StatusPlanned
	}
	if _, err := b.svc.UpsertNode(ctx, ontoapp.UpsertNodeInput{
		ID:          id,
		WorkspaceID: ws,
		Kind:        kind,
		Title:       title,
		Description: desc,
		Status:      status,
		Criticality: ontodomain.CriticalityMedium,
		Owner:       owner,
		Metadata:    meta,
	}); err != nil {
		b.warn("ontology bridge: upsert node failed", "ws", ws, "id", id, "err", err)
	}
}

func (b *ontologyBridge) linkEdge(
	ctx context.Context,
	ws string,
	fromKind ontodomain.EndpointKind, fromID string,
	toKind ontodomain.EndpointKind, toID string,
	rel ontodomain.RelationKind,
	status ontodomain.LifecycleStatus,
	evidence string,
) {
	if b == nil || b.svc == nil || ws == "" || fromID == "" || toID == "" {
		return
	}
	if !status.Valid() {
		status = ontodomain.StatusPlanned
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%s|%s", fromKind, fromID, rel, toKind, toID)))
	edgeID := "EDGE-" + hex.EncodeToString(sum[:8])
	if _, err := b.svc.LinkEdge(ctx, ontoapp.LinkEdgeInput{
		ID:          edgeID,
		WorkspaceID: ws,
		FromKind:    fromKind,
		FromID:      fromID,
		ToKind:      toKind,
		ToID:        toID,
		Kind:        rel,
		Status:      status,
		Provenance:  ontodomain.ProvenanceAuthored,
		Confidence:  1.0,
		EvidenceRef: evidence,
	}); err != nil {
		b.warn("ontology bridge: link edge failed", "ws", ws, "from", fromID, "rel", rel, "to", toID, "err", err)
	}
}

func mapBoardStatus(status string) ontodomain.LifecycleStatus {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "released", "delivered", "done", "approved":
		return ontodomain.StatusImplemented
	default:
		return ontodomain.StatusPlanned
	}
}

// EmitReleaseObjective upserts an Objective node for a roadmap release.
func (b *ontologyBridge) EmitReleaseObjective(ctx context.Context, workspaceID, releaseID, title, description, version, status string) {
	nodeID := "OBJ-REL-" + releaseID
	b.upsertNode(ctx, workspaceID, nodeID, ontodomain.NodeObjective, title, description, mapBoardStatus(status), "roadmap", map[string]string{
		"release_id": releaseID,
		"version":    version,
		"source":     "roadmap_release",
	})
}

// EmitItemCapability upserts a Capability node for a roadmap item and links it under its parent release Objective.
func (b *ontologyBridge) EmitItemCapability(ctx context.Context, workspaceID, itemID, releaseID, title, description, status string) {
	capID := "CAP-ITEM-" + itemID
	st := mapBoardStatus(status)
	b.upsertNode(ctx, workspaceID, capID, ontodomain.NodeCapability, title, description, st, "roadmap", map[string]string{
		"roadmap_item_id": itemID,
		"release_id":      releaseID,
		"source":          "roadmap_item",
	})
	if releaseID != "" {
		relObjID := "OBJ-REL-" + releaseID
		b.ensureNode(ctx, workspaceID, relObjID, ontodomain.NodeObjective, "Release "+releaseID, "", ontodomain.StatusPlanned, "roadmap", map[string]string{
			"release_id": releaseID,
			"source":     "roadmap_release_stub",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, relObjID, ontodomain.EndpointOntology, capID, ontodomain.RelDecomposesInto, st, "roadmap_item:"+itemID)
	}
}

// LinkEpicToItem links a kanban Epic to its parent roadmap item Capability.
func (b *ontologyBridge) LinkEpicToItem(ctx context.Context, workspaceID, itemID, epicID string) {
	capID := "CAP-ITEM-" + itemID
	b.ensureNode(ctx, workspaceID, capID, ontodomain.NodeCapability, "Roadmap Item "+itemID, "", ontodomain.StatusPlanned, "roadmap", map[string]string{
		"roadmap_item_id": itemID,
		"source":          "roadmap_item_stub",
	})
	b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanEpic, epicID, ontodomain.EndpointOntology, capID, ontodomain.RelAddresses, ontodomain.StatusPlanned, "roadmap_item:"+itemID)
}

// EmitEpicOntology creates or updates Capability, Problem, and Objective links for an Epic.
func (b *ontologyBridge) EmitEpicOntology(ctx context.Context, workspaceID, epicID, title, description, status string, hints kbapp.EpicOntologyHints) {
	st := mapBoardStatus(status)
	capID := strings.TrimSpace(hints.CapabilityID)
	if capID == "" {
		capID = "CAP-" + epicID
	}
	b.upsertNode(ctx, workspaceID, capID, ontodomain.NodeCapability, title, description, st, "kanban", map[string]string{
		"epic_id": epicID,
		"source":  "kanban_epic",
	})
	b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanEpic, epicID, ontodomain.EndpointOntology, capID, ontodomain.RelAddresses, st, "epic:"+epicID)

	if hints.ProblemID != "" || hints.ProblemTitle != "" {
		probID := strings.TrimSpace(hints.ProblemID)
		if probID == "" {
			probID = "PROB-" + epicID
		}
		probTitle := strings.TrimSpace(hints.ProblemTitle)
		if probTitle == "" {
			probTitle = probID
		}
		b.ensureNode(ctx, workspaceID, probID, ontodomain.NodeProblem, probTitle, "", ontodomain.StatusPlanned, "kanban", map[string]string{
			"epic_id": epicID,
			"source":  "kanban_epic_hint",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanEpic, epicID, ontodomain.EndpointOntology, probID, ontodomain.RelAddresses, st, "epic:"+epicID)
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, capID, ontodomain.EndpointOntology, probID, ontodomain.RelMitigates, st, "epic:"+epicID)
	}

	if objID := strings.TrimSpace(hints.ObjectiveID); objID != "" {
		b.ensureNode(ctx, workspaceID, objID, ontodomain.NodeObjective, objID, "", ontodomain.StatusPlanned, "kanban", map[string]string{
			"epic_id": epicID,
			"source":  "kanban_epic_hint",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanEpic, epicID, ontodomain.EndpointOntology, objID, ontodomain.RelAddresses, st, "epic:"+epicID)
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, objID, ontodomain.EndpointOntology, capID, ontodomain.RelDecomposesInto, st, "epic:"+epicID)
	}
}

func inferRuleOrInvariantKind(id string) ontodomain.NodeKind {
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(id)), "INV-") {
		return ontodomain.NodeInvariant
	}
	return ontodomain.NodeBusinessRule
}

// EmitCardOntology links a Card to its Epic Capability, Problem, Objective, Rules, and Invariants.
func (b *ontologyBridge) EmitCardOntology(ctx context.Context, workspaceID string, c kanban.Card) {
	if b == nil || b.svc == nil || workspaceID == "" || c.ID == "" {
		return
	}
	st := mapBoardStatus(string(c.Status))
	if c.EpicID != "" {
		capID := "CAP-" + c.EpicID
		b.ensureNode(ctx, workspaceID, capID, ontodomain.NodeCapability, "Capability for "+c.EpicID, "", ontodomain.StatusPlanned, "kanban", map[string]string{
			"epic_id": c.EpicID,
			"source":  "kanban_card_epic",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanCard, c.ID, ontodomain.EndpointOntology, capID, ontodomain.RelAddresses, st, "card:"+c.ID)
	}
	refs := c.OntologyRefs()
	if refs.ProblemRef != "" {
		b.ensureNode(ctx, workspaceID, refs.ProblemRef, ontodomain.NodeProblem, refs.ProblemRef, "", ontodomain.StatusPlanned, "kanban", map[string]string{
			"card_id": c.ID,
			"source":  "kanban_card_ref",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanCard, c.ID, ontodomain.EndpointOntology, refs.ProblemRef, ontodomain.RelAddresses, st, "card:"+c.ID)
	}
	if refs.ObjectiveRef != "" {
		b.ensureNode(ctx, workspaceID, refs.ObjectiveRef, ontodomain.NodeObjective, refs.ObjectiveRef, "", ontodomain.StatusPlanned, "kanban", map[string]string{
			"card_id": c.ID,
			"source":  "kanban_card_ref",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanCard, c.ID, ontodomain.EndpointOntology, refs.ObjectiveRef, ontodomain.RelAddresses, st, "card:"+c.ID)
	}
	for _, r := range refs.RuleRefs {
		b.ensureNode(ctx, workspaceID, r, inferRuleOrInvariantKind(r), r, "", ontodomain.StatusPlanned, "kanban", map[string]string{
			"card_id": c.ID,
			"source":  "kanban_card_ref",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanCard, c.ID, ontodomain.EndpointOntology, r, ontodomain.RelGovernedBy, st, "card:"+c.ID)
	}
	for _, inv := range refs.InvariantRefs {
		b.ensureNode(ctx, workspaceID, inv, ontodomain.NodeInvariant, inv, "", ontodomain.StatusPlanned, "kanban", map[string]string{
			"card_id": c.ID,
			"source":  "kanban_card_ref",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanCard, c.ID, ontodomain.EndpointOntology, inv, ontodomain.RelGovernedBy, st, "card:"+c.ID)
	}
	for _, cr := range c.Criteria {
		ruleID := strings.TrimSpace(cr.RuleID)
		if ruleID == "" {
			ruleID = kanban.ExtractRuleTagFromCriterion(cr.Description)
		}
		if ruleID != "" {
			b.EmitCriterionRule(ctx, workspaceID, c.ID, ruleID)
		}
	}
}

// EmitCriterionRule ensures a rule or invariant node exists and binds it to the Card.
func (b *ontologyBridge) EmitCriterionRule(ctx context.Context, workspaceID, cardID, ruleID string) {
	if b == nil || b.svc == nil || workspaceID == "" || cardID == "" || strings.TrimSpace(ruleID) == "" {
		return
	}
	b.ensureNode(ctx, workspaceID, ruleID, inferRuleOrInvariantKind(ruleID), ruleID, "", ontodomain.StatusPlanned, "kanban", map[string]string{
		"card_id": cardID,
		"source":  "card_criterion",
	})
	b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanCard, cardID, ontodomain.EndpointOntology, ruleID, ontodomain.RelGovernedBy, ontodomain.StatusPlanned, "card:"+cardID)
}

// QueryBrief returns a compact ontology context summary for backlog and grooming cards.
func (b *ontologyBridge) QueryBrief(ctx context.Context, workspaceID, title, description string, limit int) (string, error) {
	if b == nil || b.svc == nil || workspaceID == "" {
		return "", nil
	}
	if limit <= 0 {
		limit = 4
	}
	nodes, err := b.svc.QueryNodes(ctx, workspaceID, ontodomain.NodeFilter{Limit: 50})
	if err != nil || len(nodes) == 0 {
		return "", nil
	}
	qTokens := ontologyTokens(title + " " + description)
	type scoredNode struct {
		node  ontodomain.OntologyNode
		score int
	}
	scored := make([]scoredNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Status == ontodomain.StatusDeprecated {
			continue
		}
		s := kindPriorityWeight(n.Kind)
		nTokens := ontologyTokens(n.ID + " " + n.Title + " " + n.Description)
		for tok := range qTokens {
			if nTokens[tok] {
				s += 3
			}
		}
		scored = append(scored, scoredNode{node: n, score: s})
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].node.ID < scored[j].node.ID
	})
	if len(scored) > limit {
		scored = scored[:limit]
	}
	if len(scored) == 0 {
		return "", nil
	}
	parts := make([]string, 0, len(scored))
	for _, item := range scored {
		parts = append(parts, fmt.Sprintf("[%s] %s (%s)", item.node.Kind, item.node.ID, item.node.Title))
	}
	return "ontology-context: " + strings.Join(parts, " | "), nil
}

// OnQADecided persists a Decision ontology node when qa_decide resolves an entry.
func (b *ontologyBridge) OnQADecided(ctx context.Context, workspaceID string, item sessionqa.QAItem) {
	if b == nil || b.svc == nil || workspaceID == "" || item.EntryID == "" {
		return
	}
	decID := "DEC-QA-" + item.Channel + "-" + item.EntryID
	b.upsertNode(ctx, workspaceID, decID, ontodomain.NodeDecision, item.Question, item.Decision, ontodomain.StatusImplemented, item.DecidedBy, map[string]string{
		"channel":  item.Channel,
		"entry_id": item.EntryID,
		"source":   "sessionqa",
	})
	if strings.HasPrefix(strings.ToUpper(item.Channel), "CD-") {
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointKanbanCard, item.Channel, ontodomain.EndpointOntology, decID, ontodomain.RelGovernedBy, ontodomain.StatusImplemented, "sessionqa:"+item.EntryID)
	}
}

// EmitTaskOntology emits planned enforced_by, verified_by, realized_by, and addresses edges for a CardTask.
func (b *ontologyBridge) EmitTaskOntology(ctx context.Context, workspaceID string, task ctdomain.CardTask) {
	if b == nil || b.svc == nil || workspaceID == "" || task.ID == "" {
		return
	}
	evidence := task.Contract.Unit.Name
	if evidence == "" {
		evidence = "cardtask:" + task.ID
	}
	for _, ruleID := range task.Contract.ImplementsRules {
		ruleID = strings.TrimSpace(ruleID)
		if ruleID == "" {
			continue
		}
		b.ensureNode(ctx, workspaceID, ruleID, inferRuleOrInvariantKind(ruleID), ruleID, "", ontodomain.StatusPlanned, "cardtask", map[string]string{
			"card_id": task.CardID,
			"task_id": task.ID,
			"source":  "task_contract",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, ruleID, ontodomain.EndpointCardTask, task.ID, ontodomain.RelEnforcedBy, ontodomain.StatusPlanned, evidence)
	}
	for _, invID := range task.Contract.InvariantsRef {
		invID = strings.TrimSpace(invID)
		if invID == "" {
			continue
		}
		b.ensureNode(ctx, workspaceID, invID, ontodomain.NodeInvariant, invID, "", ontodomain.StatusPlanned, "cardtask", map[string]string{
			"card_id": task.CardID,
			"task_id": task.ID,
			"source":  "task_contract",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, invID, ontodomain.EndpointCardTask, task.ID, ontodomain.RelVerifiedBy, ontodomain.StatusPlanned, evidence)
	}
	if capID := strings.TrimSpace(task.Contract.TargetsCapability); capID != "" {
		b.ensureNode(ctx, workspaceID, capID, ontodomain.NodeCapability, capID, "", ontodomain.StatusPlanned, "cardtask", map[string]string{
			"card_id": task.CardID,
			"task_id": task.ID,
			"source":  "task_contract",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, capID, ontodomain.EndpointCardTask, task.ID, ontodomain.RelRealizedBy, ontodomain.StatusPlanned, evidence)
	}
	for _, probID := range task.Contract.AddressesProblems {
		probID = strings.TrimSpace(probID)
		if probID == "" {
			continue
		}
		b.ensureNode(ctx, workspaceID, probID, ontodomain.NodeProblem, probID, "", ontodomain.StatusPlanned, "cardtask", map[string]string{
			"card_id": task.CardID,
			"task_id": task.ID,
			"source":  "task_contract",
		})
		b.linkEdge(ctx, workspaceID, ontodomain.EndpointCardTask, task.ID, ontodomain.EndpointOntology, probID, ontodomain.RelAddresses, ontodomain.StatusPlanned, evidence)
	}
}

func kindPriorityWeight(k ontodomain.NodeKind) int {
	switch k {
	case ontodomain.NodeBusinessRule, ontodomain.NodeInvariant:
		return 2
	case ontodomain.NodeObjective, ontodomain.NodeProblem:
		return 1
	default:
		return 0
	}
}

func ontologyTokens(raw string) map[string]bool {
	fields := strings.FieldsFunc(strings.ToLower(raw), func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-')
	})
	out := make(map[string]bool, len(fields))
	for _, f := range fields {
		if len(f) >= 3 {
			out[f] = true
		}
	}
	return out
}
