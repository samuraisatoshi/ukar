package icgapp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// validatePolicyRuleRefs parses a policy rule and rejects any type or relation
// reference that is not present in the ICG catalog, returning a clear error that
// names the offending field, its value, and the closest canonical suggestion.
// This prevents policies from being persisted with a typo'd type/relation that
// silently never matches (false-negative). An empty catalog (fresh workspace) is
// treated as non-blocking, and a malformed rule is left for the evaluator.
func (s *Service) validatePolicyRuleRefs(ctx context.Context, rule json.RawMessage) error {
	var spec ruleSpec
	if err := json.Unmarshal(rule, &spec); err != nil {
		return nil
	}

	entityTypes, err := s.store.ListEntityTypes(ctx)
	if err != nil {
		return fmt.Errorf("icg: validate policy refs: list entity types: %w", err)
	}
	relationTypes, err := s.store.ListRelationTypes(ctx)
	if err != nil {
		return fmt.Errorf("icg: validate policy refs: list relation types: %w", err)
	}

	typeIDs := make([]string, len(entityTypes))
	for i, t := range entityTypes {
		typeIDs[i] = t.ID
	}
	relationIDs := make([]string, len(relationTypes))
	for i, r := range relationTypes {
		relationIDs[i] = r.ID
	}

	typeRefs := []struct{ field, value string }{
		{"for_type", spec.ForType},
		{"to_type", spec.ToType},
		{"via_type", spec.ViaType},
	}
	for _, et := range spec.EntityTypes {
		typeRefs = append(typeRefs, struct{ field, value string }{"entity_types", et})
	}
	for _, ref := range typeRefs {
		if err := checkCatalogRef("type", ref.field, ref.value, typeIDs); err != nil {
			return err
		}
	}
	return checkCatalogRef("relation", "must_have_relation", spec.MustHaveRelation, relationIDs)
}

// checkCatalogRef validates a single reference against a catalog. An empty value
// or empty catalog is a no-op. An unknown value yields ErrUnknownPolicyRef with a
// nearest-match suggestion.
func checkCatalogRef(kind, field, value string, catalog []string) error {
	if value == "" || len(catalog) == 0 {
		return nil
	}
	for _, c := range catalog {
		if c == value {
			return nil
		}
	}
	msg := fmt.Sprintf("%s %s=%q not in ICG catalog", kind, field, value)
	if sug := suggestClosest(value, catalog); sug != "" {
		msg += fmt.Sprintf(" — did you mean %q?", sug)
	}
	return fmt.Errorf("%w: %s", icg.ErrUnknownPolicyRef, msg)
}

// suggestClosest returns the catalog candidate most likely intended for target,
// using a tiered heuristic: (1) normalized equality (case + '_'/'-' folding),
// (2) substring containment, (3) minimum Levenshtein distance. Returns "" only
// for an empty candidate set.
func suggestClosest(target string, candidates []string) string {
	nt := normalizeRef(target)

	// Tier 1: normalized equality — catches protected_by → protected-by.
	for _, c := range candidates {
		if normalizeRef(c) == nt {
			return c
		}
	}

	// Tier 2: substring containment — catches cloud_run_service → service.
	best, bestLen := "", 0
	for _, c := range candidates {
		nc := normalizeRef(c)
		if strings.Contains(nt, nc) || strings.Contains(nc, nt) {
			if len(nc) > bestLen {
				best, bestLen = c, len(nc)
			}
		}
	}
	if best != "" {
		return best
	}

	// Tier 3: minimum edit distance.
	bestDist := -1
	for _, c := range candidates {
		if d := levenshtein(nt, normalizeRef(c)); bestDist == -1 || d < bestDist {
			best, bestDist = c, d
		}
	}
	return best
}

func normalizeRef(s string) string {
	return strings.ReplaceAll(strings.ToLower(s), "_", "-")
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, min(cur[j-1]+1, prev[j-1]+cost))
		}
		prev = cur
	}
	return prev[len(rb)]
}
