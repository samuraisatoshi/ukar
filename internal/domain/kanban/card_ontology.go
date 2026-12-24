package kanban

import (
	"regexp"
	"strings"
)

// Metadata keys storing ontology references on a Card without changing table columns.
const (
	MetaProblemRef    = "ontology.problem_ref"
	MetaObjectiveRef  = "ontology.objective_ref"
	MetaRuleRefs      = "ontology.rule_refs"
	MetaInvariantRefs = "ontology.invariant_refs"
)

// CardOntologyRefs holds structured ontology references linked to a Card.
type CardOntologyRefs struct {
	ProblemRef    string   `json:"problem_ref,omitempty"`
	ObjectiveRef  string   `json:"objective_ref,omitempty"`
	RuleRefs      []string `json:"rule_refs,omitempty"`
	InvariantRefs []string `json:"invariant_refs,omitempty"`
}

var criterionRuleTagRE = regexp.MustCompile(`^\s*\[((?:BR|INV)-[A-Za-z0-9._-]+)\]`)

// ExtractRuleTagFromCriterion returns a leading [BR-...] or [INV-...] identifier if present.
func ExtractRuleTagFromCriterion(description string) string {
	m := criterionRuleTagRE.FindStringSubmatch(description)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// OntologyRefs parses structured ontology references stored in Card.Metadata.
func (c Card) OntologyRefs() CardOntologyRefs {
	if len(c.Metadata) == 0 {
		return CardOntologyRefs{}
	}
	return CardOntologyRefs{
		ProblemRef:    strings.TrimSpace(c.Metadata[MetaProblemRef]),
		ObjectiveRef:  strings.TrimSpace(c.Metadata[MetaObjectiveRef]),
		RuleRefs:      splitCleanCSV(c.Metadata[MetaRuleRefs]),
		InvariantRefs: splitCleanCSV(c.Metadata[MetaInvariantRefs]),
	}
}

// SetOntologyRefs writes non-empty ontology references into Card.Metadata.
func (c *Card) SetOntologyRefs(refs CardOntologyRefs) {
	if c.Metadata == nil {
		c.Metadata = map[string]string{}
	}
	setOrDeleteMeta(c.Metadata, MetaProblemRef, strings.TrimSpace(refs.ProblemRef))
	setOrDeleteMeta(c.Metadata, MetaObjectiveRef, strings.TrimSpace(refs.ObjectiveRef))
	setOrDeleteMeta(c.Metadata, MetaRuleRefs, joinCleanCSV(refs.RuleRefs))
	setOrDeleteMeta(c.Metadata, MetaInvariantRefs, joinCleanCSV(refs.InvariantRefs))
}

// MergeRuleRef appends ruleID to Card.Metadata under MetaRuleRefs without duplicates.
func (c *Card) MergeRuleRef(ruleID string) {
	refs := c.OntologyRefs()
	ruleID = strings.TrimSpace(ruleID)
	if ruleID == "" {
		return
	}
	for _, existing := range refs.RuleRefs {
		if existing == ruleID {
			return
		}
	}
	refs.RuleRefs = append(refs.RuleRefs, ruleID)
	c.SetOntologyRefs(refs)
}

func setOrDeleteMeta(m map[string]string, key, val string) {
	if val == "" {
		delete(m, key)
		return
	}
	m[key] = val
}

func splitCleanCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		v := strings.TrimSpace(p)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func joinCleanCSV(vals []string) string {
	seen := make(map[string]bool, len(vals))
	clean := make([]string, 0, len(vals))
	for _, v := range vals {
		t := strings.TrimSpace(v)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		clean = append(clean, t)
	}
	return strings.Join(clean, ",")
}
