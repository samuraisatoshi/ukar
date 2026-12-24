package dmapp

// Package dmapp — see service.go for package doc and layering rules.
// This file contains ConformanceService, which wraps the ConformanceChecker
// port and exposes a Gate helper for pipeline-gate use cases.

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ConformanceService is the application-layer façade for conformance checking.
// It injects domainmap.ConformanceChecker via the Dependency Inversion Principle —
// no concrete infra adapter is imported here.
type ConformanceService struct {
	checker  domainmap.ConformanceChecker
	semantic SemanticConformanceReader
}

// NewConformanceService constructs a ConformanceService with the given checker.
// checker must be non-nil; passing nil causes a nil-pointer dereference on the
// first call (fail-fast, no silent corruption).
func NewConformanceService(checker domainmap.ConformanceChecker) *ConformanceService {
	return &ConformanceService{checker: checker}
}

// Check runs all conformance rules for the given workspace and returns one
// ConformanceResult per rule. Individual rule violations are returned inside
// the results, not as errors. A non-nil error indicates a systemic failure.
func (s *ConformanceService) Check(ctx context.Context, workspaceID string) ([]domainmap.ConformanceResult, error) {
	results, err := s.checker.Check(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("conformance service: check workspace=%q: %w", workspaceID, err)
	}
	if s.semantic != nil {
		if sem, serr := s.semantic.CheckSemanticConformance(ctx, workspaceID); serr == nil {
			results = append(results, sem...)
		}
	}
	return results, nil
}

// Gate runs a full conformance check and reports whether every rule passed.
//
// Returns:
//   - passed: true when all rules have Passed==true; false if any rule failed.
//   - results: the raw ConformanceResult slice (always returned, even on false).
//   - err: non-nil only on systemic failure (not on individual violations).
//
// All rules are evaluated — Gate does not short-circuit on the first failing
// rule, so the caller receives the full diagnostic picture.
func (s *ConformanceService) Gate(ctx context.Context, workspaceID string) (bool, []domainmap.ConformanceResult, error) {
	results, err := s.Check(ctx, workspaceID)
	if err != nil {
		return false, nil, err
	}

	passed := true
	for _, r := range results {
		if !r.Passed {
			passed = false
			break
		}
	}
	return passed, results, nil
}
