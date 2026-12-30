package kbapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// ErrOntologyGateBlocked aliases kanban.ErrOntologyGateBlocked for backward compatibility.
var ErrOntologyGateBlocked = kanban.ErrOntologyGateBlocked

func (s *CardService) checkOntologyCompletenessGate(ctx context.Context, c kanban.Card) error {
	if s.ports.OntologyGate == nil {
		return nil
	}
	missing, err := s.ports.OntologyGate.CheckCardCompleteness(ctx, s.workspace, c)
	if err != nil || len(missing) == 0 {
		return nil // fail-open on infrastructure error; block only on explicit rule violations
	}
	return fmt.Errorf("%w: %s", ErrOntologyGateBlocked, strings.Join(missing, "; "))
}

func (s *CardService) clearCardOntologyDrift(ctx context.Context, c kanban.Card) {
	if s.ports.OntologyGate == nil || s.ports.VerdictChecker == nil {
		return
	}
	if c.Metadata != nil {
		if j := strings.TrimSpace(c.Metadata["judge_verified_by"]); j != "" && strings.EqualFold(j, strings.TrimSpace(c.Agent)) {
			return
		}
	}
	ok, err := s.ports.VerdictChecker.HasIndependentVerdict(ctx, s.workspace, c.ID, c.Agent)
	if err != nil || !ok {
		return
	}
	_, _ = s.ports.OntologyGate.ClearCardDrift(ctx, s.workspace, c)
}

func (s *GovernanceService) checkOntologyReviewPreflight(ctx context.Context, c kanban.Card) *kanban.Action {
	var blockers []string
	if s.ontoGate != nil {
		if missing, err := s.ontoGate.CheckCardCompleteness(ctx, s.ontoWS, c); err == nil && len(missing) > 0 {
			blockers = append(blockers, missing...)
		}
	}
	if s.ontoWorkflow != nil {
		impact, err := s.ontoWorkflow.AnalyzeDiffGate(ctx, s.ontoWS, c)
		if err != nil {
			blockers = append(blockers, fmt.Sprintf("diff ontology analysis failed: %v", err))
		} else {
			for _, id := range impact.DriftedIDs {
				blockers = append(blockers, id+" is drifted or unimplemented")
			}
			blockers = append(blockers, impact.ConformanceErrors...)
		}
	}
	if len(blockers) == 0 {
		return nil
	}
	return &kanban.Action{
		Intent:      "resolve-ontology-gate",
		ToStatus:    kanban.StatusReview,
		Blocked:     true,
		Description: fmt.Sprintf("%s: %s", kanban.ErrOntologyGateBlocked.Error(), strings.Join(blockers, "; ")),
	}
}

func (s *GovernanceService) checkOntologyDonePreflight(ctx context.Context, c kanban.Card) *kanban.Action {
	if s.ontoGate == nil {
		return nil
	}
	missing, err := s.ontoGate.CheckCardCompleteness(ctx, s.ontoWS, c)
	if err != nil || len(missing) == 0 {
		return nil
	}
	return &kanban.Action{
		Intent:      "resolve-ontology-gate",
		ToStatus:    kanban.StatusDone,
		Blocked:     true,
		Description: fmt.Sprintf("%s: %s", kanban.ErrOntologyGateBlocked.Error(), strings.Join(missing, "; ")),
	}
}
