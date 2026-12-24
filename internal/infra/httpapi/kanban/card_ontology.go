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

func (h *KanbanHandlers) applyCardOntologyRefs(ctx context.Context, svc CardSvc, cardID string, refs cardOntologyReq) {
	if refs.ProblemRef != "" {
		_ = svc.FieldSet(ctx, cardID, "metadata."+kanban.MetaProblemRef, strings.TrimSpace(refs.ProblemRef))
	}
	if refs.ObjectiveRef != "" {
		_ = svc.FieldSet(ctx, cardID, "metadata."+kanban.MetaObjectiveRef, strings.TrimSpace(refs.ObjectiveRef))
	}
	if len(refs.RuleRefs) > 0 {
		_ = svc.FieldSet(ctx, cardID, "metadata."+kanban.MetaRuleRefs, strings.Join(cleanRefList(refs.RuleRefs), ","))
	}
	if len(refs.InvariantRefs) > 0 {
		_ = svc.FieldSet(ctx, cardID, "metadata."+kanban.MetaInvariantRefs, strings.Join(cleanRefList(refs.InvariantRefs), ","))
	}
}

func (h *KanbanHandlers) applyCriterionRuleRef(ctx context.Context, svc CardSvc, cardID, ruleID string) {
	ruleID = strings.TrimSpace(ruleID)
	if ruleID == "" {
		return
	}
	raw, err := svc.FieldGet(ctx, cardID, "metadata."+kanban.MetaRuleRefs)
	existing := ""
	if err == nil {
		if s, ok := raw.(string); ok {
			existing = s
		}
	}
	var merged []string
	if existing != "" {
		merged = append(merged, strings.Split(existing, ",")...)
	}
	merged = append(merged, ruleID)
	_ = svc.FieldSet(ctx, cardID, "metadata."+kanban.MetaRuleRefs, strings.Join(cleanRefList(merged), ","))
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
