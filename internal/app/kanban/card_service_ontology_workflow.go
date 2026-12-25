package kbapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

const (
	metaDerivedRuleRefs = "derived_rule_refs"
	metaRiskTier        = "risk_tier"
	metaPlaybookStrict  = "playbook_strict"
)

func (s *CardService) autoAttachScopeOntology(ctx context.Context, c *kanban.Card) {
	if s.ports.OntologyWorkflow == nil {
		return
	}
	impact, err := s.ports.OntologyWorkflow.AnalyzeScopeImpact(ctx, s.workspace, *c)
	if err != nil {
		return
	}
	s.persistDerivedImpact(ctx, c, impact)
}

func (s *CardService) checkDiffOntologyGate(ctx context.Context, c *kanban.Card) error {
	if s.ports.OntologyWorkflow == nil {
		return nil
	}
	impact, err := s.ports.OntologyWorkflow.AnalyzeDiffGate(ctx, s.workspace, *c)
	if err != nil {
		return nil
	}
	s.persistDerivedImpact(ctx, c, impact)
	var blockers []string
	for _, id := range impact.DriftedIDs {
		blockers = append(blockers, id+" is drifted or unimplemented")
	}
	blockers = append(blockers, impact.ConformanceErrors...)
	if len(blockers) > 0 {
		return fmt.Errorf("%w: %s", ErrOntologyGateBlocked, strings.Join(blockers, "; "))
	}
	return nil
}

func (s *CardService) persistDerivedImpact(ctx context.Context, c *kanban.Card, impact DerivedOntologyImpact) {
	if c.Metadata == nil {
		c.Metadata = make(map[string]string)
	}
	mergeAndStoreMeta(ctx, s.ports.Metadata, c, kanban.MetaRuleRefs, impact.RuleIDs)
	mergeAndStoreMeta(ctx, s.ports.Metadata, c, kanban.MetaInvariantRefs, impact.InvariantIDs)
	mergeAndStoreMeta(ctx, s.ports.Metadata, c, metaDerivedRuleRefs, impact.CriticalRuleIDs)
	if impact.HighRisk {
		setMeta(ctx, s.ports.Metadata, c, metaRiskTier, "high")
		setMeta(ctx, s.ports.Metadata, c, metaPlaybookStrict, "true")
	}
}

// PersistDerivedOntologyImpact writes scope/diff-derived ontology metadata onto a card.
func PersistDerivedOntologyImpact(ctx context.Context, meta kanban.CardMetadataWriter, c *kanban.Card, impact DerivedOntologyImpact) {
	if c.Metadata == nil {
		c.Metadata = make(map[string]string)
	}
	mergeAndStoreMeta(ctx, meta, c, kanban.MetaRuleRefs, impact.RuleIDs)
	mergeAndStoreMeta(ctx, meta, c, kanban.MetaInvariantRefs, impact.InvariantIDs)
	mergeAndStoreMeta(ctx, meta, c, metaDerivedRuleRefs, impact.CriticalRuleIDs)
	if impact.HighRisk {
		setMeta(ctx, meta, c, metaRiskTier, "high")
		setMeta(ctx, meta, c, metaPlaybookStrict, "true")
	}
}

func mergeAndStoreMeta(ctx context.Context, meta kanban.CardMetadataWriter, c *kanban.Card, key string, additions []string) {
	if len(additions) == 0 {
		return
	}
	merged := mergeCSVRefs(c.Metadata[key], additions)
	if merged == c.Metadata[key] {
		return
	}
	setMeta(ctx, meta, c, key, merged)
}

func setMeta(ctx context.Context, meta kanban.CardMetadataWriter, c *kanban.Card, key, value string) {
	c.Metadata[key] = value
	if meta != nil {
		_ = meta.SetMetadata(ctx, c.ID, key, value)
	}
}

func mergeCSVRefs(existing string, additions []string) string {
	seen := make(map[string]bool)
	var out []string
	for _, raw := range append(strings.Split(existing, ","), additions...) {
		v := strings.TrimSpace(raw)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return strings.Join(out, ",")
}
