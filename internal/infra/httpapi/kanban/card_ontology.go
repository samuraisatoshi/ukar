package kbhttp

import (
	"context"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type cardOntologyReq struct {
	ProblemRef    string   `json:"problem_ref,omitempty"`
	ObjectiveRef  string   `json:"objective_ref,omitempty"`
	RuleRefs      []string `json:"rule_refs,omitempty"`
	InvariantRefs []string `json:"invariant_refs,omitempty"`
}

func buildCriteriaWithRules(descriptions []string) []kanban.Criterion {
	crit := make([]kanban.Criterion, 0, len(descriptions))
	for _, d := range descriptions {
		crit = append(crit, kanban.Criterion{
			Description: d,
			RuleID:      kanban.ExtractRuleTagFromCriterion(d),
		})
	}
	return crit
}

type ontologyMetaWriter interface {
	SetOntologyMetadata(ctx context.Context, id, metaKey, value string) error
}

func writeMergedOntoRefs(ctx context.Context, svc CardSvc, cardID, metaKey string, additions []string) {
	cleanAdd := cleanRefList(additions)
	if len(cleanAdd) == 0 {
		return
	}
	var merged []string
	if raw, err := svc.FieldGet(ctx, cardID, "metadata."+metaKey); err == nil {
		if s, ok := raw.(string); ok && s != "" {
			merged = append(merged, strings.Split(s, ",")...)
		}
	}
	merged = append(merged, cleanAdd...)
	val := strings.Join(cleanRefList(merged), ",")
	if ow, ok := svc.(ontologyMetaWriter); ok {
		_ = ow.SetOntologyMetadata(ctx, cardID, metaKey, val)
		return
	}
	_ = svc.FieldSet(ctx, cardID, "metadata."+metaKey, val)
}

func (h *KanbanHandlers) applyCardOntologyRefs(ctx context.Context, svc CardSvc, cardID string, refs cardOntologyReq) {
	if refs.ProblemRef != "" {
		_ = svc.FieldSet(ctx, cardID, "metadata."+kanban.MetaProblemRef, strings.TrimSpace(refs.ProblemRef))
	}
	if refs.ObjectiveRef != "" {
		_ = svc.FieldSet(ctx, cardID, "metadata."+kanban.MetaObjectiveRef, strings.TrimSpace(refs.ObjectiveRef))
	}
	if len(refs.RuleRefs) > 0 {
		writeMergedOntoRefs(ctx, svc, cardID, kanban.MetaRuleRefs, refs.RuleRefs)
	}
	if len(refs.InvariantRefs) > 0 {
		writeMergedOntoRefs(ctx, svc, cardID, kanban.MetaInvariantRefs, refs.InvariantRefs)
	}
}

func (h *KanbanHandlers) applyCriterionRuleRef(ctx context.Context, svc CardSvc, cardID, ruleID string) {
	ruleID = strings.TrimSpace(ruleID)
	if ruleID == "" {
		return
	}
	writeMergedOntoRefs(ctx, svc, cardID, kanban.MetaRuleRefs, []string{ruleID})
}

func cleanRefList(vals []string) []string {
	seen := make(map[string]bool, len(vals))
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		t := strings.TrimSpace(v)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}
