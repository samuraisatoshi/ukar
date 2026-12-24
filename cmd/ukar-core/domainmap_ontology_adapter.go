package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	cardtaskinfra "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

type dmOntologyAdapter struct {
	svc      *ontoapp.Service
	pool     *pgxpool.Pool
	icgStore *postgres.PgICGStore
	entities domainmap.EntityReader
	logger   *slog.Logger
}

var _ dmapp.OntologyEnrichmentSink = (*dmOntologyAdapter)(nil)

func newDomainMapOntologyAdapter(svc *ontoapp.Service, pool *pgxpool.Pool, icgStore *postgres.PgICGStore, entities domainmap.EntityReader, logger *slog.Logger) *dmOntologyAdapter {
	if svc == nil {
		return nil
	}
	return &dmOntologyAdapter{svc: svc, pool: pool, icgStore: icgStore, entities: entities, logger: logger}
}

func (a *dmOntologyAdapter) warn(msg string, args ...any) {
	if a != nil && a.logger != nil {
		a.logger.Warn(msg, args...)
	}
}

func (a *dmOntologyAdapter) ListActiveWorkUnits(ctx context.Context, workspaceID string) ([]dmapp.ActiveWorkUnit, error) {
	if a == nil || a.pool == nil || workspaceID == "" {
		return nil, nil
	}
	cards, err := postgres.NewPgCardRepo(a.pool, workspaceID).ListCards(ctx, kanban.CardFilter{
		WorkspaceID: workspaceID,
		Status:      kanban.StatusDoing,
	})
	if err != nil {
		return nil, err
	}
	ctRepo := cardtaskinfra.NewPgCardTaskRepository(a.pool, workspaceID)
	var out []dmapp.ActiveWorkUnit
	for _, card := range cards {
		cardRefs := card.OntologyRefs()
		capID := ""
		if card.EpicID != "" {
			capID = "CAP-" + card.EpicID
		}
		tasks, terr := ctRepo.ListByCard(ctx, card.ID)
		if terr != nil {
			continue
		}
		for _, task := range tasks {
			rules := append([]string(nil), task.Contract.ImplementsRules...)
			if len(rules) == 0 {
				rules = append([]string(nil), cardRefs.RuleRefs...)
			}
			invs := append([]string(nil), task.Contract.InvariantsRef...)
			if len(invs) == 0 {
				invs = append([]string(nil), cardRefs.InvariantRefs...)
			}
			targetCap := task.Contract.TargetsCapability
			if targetCap == "" {
				targetCap = capID
			}
			probs := append([]string(nil), task.Contract.AddressesProblems...)
			if len(probs) == 0 && cardRefs.ProblemRef != "" {
				probs = []string{cardRefs.ProblemRef}
			}
			out = append(out, dmapp.ActiveWorkUnit{
				CardID:            card.ID,
				TaskID:            task.ID,
				UnitName:          task.Contract.Unit.Name,
				UnitType:          string(task.Contract.Unit.Type),
				ImplementsRules:   rules,
				InvariantsRef:     invs,
				TargetsCapability: targetCap,
				AddressesProblems: probs,
			})
		}
	}
	return out, nil
}

func (a *dmOntologyAdapter) ListICGResources(ctx context.Context, workspaceID string) ([]dmapp.ICGResourceRef, error) {
	if a == nil || a.icgStore == nil || workspaceID == "" {
		return nil, nil
	}
	entities, err := a.icgStore.ListEntities(ctx, workspaceID, "", "", icg.ComplianceStatus(""))
	if err != nil {
		return nil, err
	}
	out := make([]dmapp.ICGResourceRef, 0, len(entities))
	for _, e := range entities {
		out = append(out, dmapp.ICGResourceRef{
			ID:     e.ID,
			TypeID: e.TypeID,
			Name:   e.Name,
			Env:    e.Env,
		})
	}
	return out, nil
}

func (a *dmOntologyAdapter) RecordCodeTagBinding(ctx context.Context, workspaceID string, tag domainmap.OntologyTag, targetHash string) error {
	if a == nil || a.svc == nil || workspaceID == "" || tag.ID == "" || tag.EntityFQN == "" {
		return nil
	}
	title := tag.Note
	if strings.TrimSpace(title) == "" {
		title = tag.ID
	}
	meta := map[string]string{"file": tag.File, "evidence": tag.Evidence, "source": "ast_tag"}
	switch tag.Kind {
	case domainmap.TagRule:
		a.ensureNode(ctx, workspaceID, tag.ID, ontodomain.NodeBusinessRule, title, tag.Note, ontodomain.StatusImplemented, "domainmap", meta)
		a.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, tag.ID, ontodomain.EndpointCodeEntity, tag.EntityFQN, ontodomain.RelEnforcedBy, ontodomain.StatusImplemented, ontodomain.ProvenanceExtractedAST, tag.Evidence, targetHash)
	case domainmap.TagInvariant:
		a.ensureNode(ctx, workspaceID, tag.ID, ontodomain.NodeInvariant, title, tag.Note, ontodomain.StatusImplemented, "domainmap", meta)
		a.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, tag.ID, ontodomain.EndpointCodeEntity, tag.EntityFQN, ontodomain.RelEnforcedBy, ontodomain.StatusImplemented, ontodomain.ProvenanceExtractedAST, tag.Evidence, targetHash)
	case domainmap.TagDecision:
		a.ensureNode(ctx, workspaceID, tag.ID, ontodomain.NodeDecision, title, tag.Note, ontodomain.StatusImplemented, "domainmap", meta)
		a.linkEdge(ctx, workspaceID, ontodomain.EndpointCodeEntity, tag.EntityFQN, ontodomain.EndpointOntology, tag.ID, ontodomain.RelGovernedBy, ontodomain.StatusImplemented, ontodomain.ProvenanceExtractedAST, tag.Evidence, targetHash)
	case domainmap.TagCapability:
		a.ensureNode(ctx, workspaceID, tag.ID, ontodomain.NodeCapability, title, tag.Note, ontodomain.StatusImplemented, "domainmap", meta)
		a.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, tag.ID, ontodomain.EndpointCodeEntity, tag.EntityFQN, ontodomain.RelRealizedBy, ontodomain.StatusImplemented, ontodomain.ProvenanceExtractedAST, tag.Evidence, targetHash)
	}
	return nil
}

func (a *dmOntologyAdapter) PromoteUnitBinding(ctx context.Context, workspaceID string, unit dmapp.ActiveWorkUnit, entity domainmap.CodeEntity) error {
	if a == nil || a.svc == nil || workspaceID == "" || entity.FQN == "" {
		return nil
	}
	evidence := fmt.Sprintf("%s/%s:%s", unit.CardID, unit.TaskID, entity.File)
	for _, ruleID := range unit.ImplementsRules {
		if strings.TrimSpace(ruleID) == "" {
			continue
		}
		a.ensureNode(ctx, workspaceID, ruleID, inferRuleOrInvariantKind(ruleID), ruleID, "", ontodomain.StatusImplemented, "domainmap", map[string]string{"card_id": unit.CardID, "source": "work_unit"})
		a.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, ruleID, ontodomain.EndpointCodeEntity, entity.FQN, ontodomain.RelEnforcedBy, ontodomain.StatusImplemented, ontodomain.ProvenanceExtractedSDD, evidence, entity.ContentHash)
	}
	for _, invID := range unit.InvariantsRef {
		if strings.TrimSpace(invID) == "" {
			continue
		}
		a.ensureNode(ctx, workspaceID, invID, ontodomain.NodeInvariant, invID, "", ontodomain.StatusImplemented, "domainmap", map[string]string{"card_id": unit.CardID, "source": "work_unit"})
		a.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, invID, ontodomain.EndpointCodeEntity, entity.FQN, ontodomain.RelEnforcedBy, ontodomain.StatusImplemented, ontodomain.ProvenanceExtractedSDD, evidence, entity.ContentHash)
	}
	if capID := strings.TrimSpace(unit.TargetsCapability); capID != "" {
		a.ensureNode(ctx, workspaceID, capID, ontodomain.NodeCapability, capID, "", ontodomain.StatusImplemented, "domainmap", map[string]string{"card_id": unit.CardID, "source": "work_unit"})
		a.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, capID, ontodomain.EndpointCodeEntity, entity.FQN, ontodomain.RelRealizedBy, ontodomain.StatusImplemented, ontodomain.ProvenanceExtractedSDD, evidence, entity.ContentHash)
	}
	return nil
}

func (a *dmOntologyAdapter) PromoteTestVerification(ctx context.Context, workspaceID string, targetFQN string, targetHash string, testEntity domainmap.CodeEntity) error {
	if a == nil || a.svc == nil || workspaceID == "" || targetFQN == "" || testEntity.FQN == "" {
		return nil
	}
	edges, err := a.svc.ListEdges(ctx, workspaceID, ontodomain.EdgeFilter{
		ToKind: ontodomain.EndpointCodeEntity,
		ToID:   targetFQN,
		Limit:  50,
	})
	if err != nil {
		return err
	}
	for _, edge := range edges {
		if edge.FromKind != ontodomain.EndpointOntology {
			continue
		}
		// Hash-consistency guard (proven in Lean 4 + Spock): never verify an edge
		// whose stored hash disagrees with the current symbol hash, and never revive drifted/deprecated edges.
		if edge.Status == ontodomain.StatusDrifted || edge.Status == ontodomain.StatusDeprecated {
			continue
		}
		if edge.TargetHash != "" && targetHash != "" && edge.TargetHash != targetHash {
			if edge.Status == ontodomain.StatusImplemented || edge.Status == ontodomain.StatusVerified {
				_ = a.svc.UpdateEdgeStatus(ctx, workspaceID, edge.ID, ontodomain.StatusDrifted, edge.TargetHash)
			}
			continue
		}
		hash := targetHash
		if hash == "" {
			hash = edge.TargetHash
		}
		if edge.Status == ontodomain.StatusPlanned || edge.Status == ontodomain.StatusImplemented {
			_ = a.svc.UpdateEdgeStatus(ctx, workspaceID, edge.ID, ontodomain.StatusVerified, hash)
		}
		node, gerr := a.svc.GetNode(ctx, workspaceID, edge.FromID)
		if gerr != nil || !canBeVerifiedByCode(node.Kind) {
			continue
		}
		evidence := fmt.Sprintf("%s:%d", testEntity.File, testEntity.Line)
		a.linkEdge(ctx, workspaceID, ontodomain.EndpointOntology, node.ID, ontodomain.EndpointCodeEntity, testEntity.FQN, ontodomain.RelVerifiedBy, ontodomain.StatusVerified, ontodomain.ProvenanceVerifiedTest, evidence, testEntity.ContentHash)
	}
	return nil
}

func (a *dmOntologyAdapter) LinkCodeToICG(ctx context.Context, workspaceID string, entity domainmap.CodeEntity, icgID, relationKind, evidence string) error {
	if a == nil || a.svc == nil || workspaceID == "" || entity.FQN == "" || icgID == "" {
		return nil
	}
	rel := ontodomain.RelationKind(relationKind)
	if !rel.Valid() {
		return nil
	}
	a.linkEdge(ctx, workspaceID, ontodomain.EndpointCodeEntity, entity.FQN, ontodomain.EndpointICGEntity, icgID, rel, ontodomain.StatusImplemented, ontodomain.ProvenanceExtractedAST, evidence, entity.ContentHash)
	return nil
}

func canBeVerifiedByCode(k ontodomain.NodeKind) bool {
	switch k {
	case ontodomain.NodeBusinessRule, ontodomain.NodeInvariant, ontodomain.NodeObjective, ontodomain.NodeConstraint, ontodomain.NodeDecision:
		return true
	default:
		return false
	}
}

func (a *dmOntologyAdapter) ensureNode(ctx context.Context, ws, id string, kind ontodomain.NodeKind, title, desc string, status ontodomain.LifecycleStatus, owner string, meta map[string]string) {
	if _, err := a.svc.GetNode(ctx, ws, id); err == nil {
		return
	} else if !errors.Is(err, ontodomain.ErrNotFound) {
		a.warn("dm ontology adapter: get node failed", "ws", ws, "id", id, "err", err)
		return
	}
	if _, err := a.svc.UpsertNode(ctx, ontoapp.UpsertNodeInput{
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
		a.warn("dm ontology adapter: upsert node failed", "ws", ws, "id", id, "err", err)
	}
}

func (a *dmOntologyAdapter) linkEdge(
	ctx context.Context,
	ws string,
	fromKind ontodomain.EndpointKind, fromID string,
	toKind ontodomain.EndpointKind, toID string,
	rel ontodomain.RelationKind,
	status ontodomain.LifecycleStatus,
	prov ontodomain.Provenance,
	evidence, targetHash string,
) {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%s|%s", fromKind, fromID, rel, toKind, toID)))
	edgeID := "EDGE-" + hex.EncodeToString(sum[:8])
	if _, err := a.svc.LinkEdge(ctx, ontoapp.LinkEdgeInput{
		ID:          edgeID,
		WorkspaceID: ws,
		FromKind:    fromKind,
		FromID:      fromID,
		ToKind:      toKind,
		ToID:        toID,
		Kind:        rel,
		Status:      status,
		Provenance:  prov,
		Confidence:  1.0,
		EvidenceRef: evidence,
		TargetHash:  targetHash,
	}); err != nil {
		a.warn("dm ontology adapter: link edge failed", "ws", ws, "from", fromID, "rel", rel, "to", toID, "err", err)
	}
}
