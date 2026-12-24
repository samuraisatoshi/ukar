// Package oraclestale — tracker.go
package oraclestale

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// StatusTracker marks and resolves oracle guide staleness after a commit
// changes an MCP tool's handler.
type StatusTracker struct {
	store  GuideStatusStore
	guides RelatedToolsSource
}

// NewStatusTracker wires a StatusTracker.
func NewStatusTracker(store GuideStatusStore, guides RelatedToolsSource) *StatusTracker {
	return &StatusTracker{store: store, guides: guides}
}

// MarkNeedsReview marks toolNames — and every tool_name that shares a guide
// with one of them — as needs_review for commitSHA/changedFiles. toolNames
// is supplied by the caller (a separate commit-hook component decides which
// tools changed); this method only persists the resulting state.
//
// Expansion is exactly one level deep: a seed tool pulls in every guide that
// documents it, and every other tool_name those guides document, but does
// NOT recurse into guides reached only through a tool newly added by that
// step. related_tools cross-references can chain arbitrarily (tool A and B
// share guide-1, B and C share guide-2, ...); chasing the full transitive
// closure risks one commit marking large, unrelated swaths of the guide set
// stale. One level matches the actual failure mode this exists to catch — a
// guide documents several related_tools and goes stale for all of them at
// once — without that blast-radius risk.
func (t *StatusTracker) MarkNeedsReview(ctx context.Context, toolNames []string, commitSHA string, changedFiles []string) error {
	if len(toolNames) == 0 {
		return nil
	}
	guideRelated, err := t.guides.ListGuideRelatedTools(ctx)
	if err != nil {
		return fmt.Errorf("oraclestale: list guide related tools: %w", err)
	}

	now := time.Now().UTC()
	for _, tool := range expandRelatedTools(guideRelated, toolNames) {
		s := GuideStatus{
			ToolName:        tool,
			Status:          StatusNeedsReview,
			LastCommitSHA:   commitSHA,
			LastCommitFiles: changedFiles,
			MarkedAt:        now,
		}
		if err := t.store.Upsert(ctx, s); err != nil {
			return fmt.Errorf("oraclestale: mark needs_review %q: %w", tool, err)
		}
	}
	return nil
}

// Resolve marks toolName back as ok — called once a human or pipeline has
// re-verified the guide, so the needs_review queue actually drains instead
// of growing forever. Preserves the last known commit metadata when a prior
// record exists; starts a fresh record otherwise.
func (t *StatusTracker) Resolve(ctx context.Context, toolName string) error {
	s, err := t.store.Get(ctx, toolName)
	if err != nil {
		s = GuideStatus{ToolName: toolName}
	}
	s.Status = StatusOK
	s.MarkedAt = time.Now().UTC()
	if err := t.store.Upsert(ctx, s); err != nil {
		return fmt.Errorf("oraclestale: resolve %q: %w", toolName, err)
	}
	return nil
}

// Get returns the current GuideStatus for toolName.
func (t *StatusTracker) Get(ctx context.Context, toolName string) (GuideStatus, error) {
	return t.store.Get(ctx, toolName)
}

// ListNeedsReview returns every tool currently marked needs_review.
func (t *StatusTracker) ListNeedsReview(ctx context.Context) ([]GuideStatus, error) {
	return t.store.ListByStatus(ctx, string(StatusNeedsReview))
}

// expandRelatedTools computes the one-level expansion of seed tool names:
// every guide that documents at least one seed tool contributes ALL of its
// related_tools to the result, unioned with the seed set itself. Guides
// reached only via a tool newly added by this expansion are not visited —
// see MarkNeedsReview's doc comment for why.
func expandRelatedTools(guideRelated map[string][]string, seed []string) []string {
	seedSet := make(map[string]bool, len(seed))
	result := make(map[string]bool, len(seed))
	for _, name := range seed {
		seedSet[name] = true
		result[name] = true
	}
	for _, tools := range guideRelated {
		hit := false
		for _, name := range tools {
			if seedSet[name] {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		for _, name := range tools {
			result[name] = true
		}
	}
	out := make([]string, 0, len(result))
	for name := range result {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
