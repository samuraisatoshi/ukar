package icgapp

import (
	"context"
	"fmt"
	"slices"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// PlanMover is the narrow port PlanStalenessService needs from
// ICGExecutionPlanService.Move — reused, never reimplemented.
type PlanMover interface {
	Move(ctx context.Context, workspaceID, sessionID, id string, to icg.PlanStatus) (icg.ExecutionPlan, error)
}

// PlanStalenessService marks ICGExecutionPlans stale when an entity, edge, or
// policy they reference is mutated (CD-ICG-PLAN-STALENESS-INVALIDATION),
// forcing re-validation before a stale plan can be approved again — Move
// already rejects any transition out of stale except stale->draft
// (icg.CanTransitionPlan).
type PlanStalenessService struct {
	store icg.Store
	mover PlanMover
}

// NewPlanStalenessService wires a staleness service.
func NewPlanStalenessService(store icg.Store, mover PlanMover) *PlanStalenessService {
	return &PlanStalenessService{store: store, mover: mover}
}

// InvalidateForEntity marks stale every active plan in workspaceID
// (validated/approved/compiled) whose EntityRefs includes entityID.
func (s *PlanStalenessService) InvalidateForEntity(ctx context.Context, workspaceID, entityID string) error {
	return s.invalidate(ctx, workspaceID, func(p icg.ExecutionPlan) bool {
		return slices.Contains(p.EntityRefs, entityID)
	})
}

// InvalidateForEdge marks stale every active plan in workspaceID whose
// RelationRefs includes edgeID.
func (s *PlanStalenessService) InvalidateForEdge(ctx context.Context, workspaceID, edgeID string) error {
	return s.invalidate(ctx, workspaceID, func(p icg.ExecutionPlan) bool {
		return slices.Contains(p.RelationRefs, edgeID)
	})
}

// InvalidateForPolicy marks stale every active plan in workspaceID whose
// PolicyRefs includes policyID. Policies are a global catalog, so the
// caller (Service.invalidatePlansForPolicy) invokes this once per workspace.
func (s *PlanStalenessService) InvalidateForPolicy(ctx context.Context, workspaceID, policyID string) error {
	return s.invalidate(ctx, workspaceID, func(p icg.ExecutionPlan) bool {
		return slices.Contains(p.PolicyRefs, policyID)
	})
}

func (s *PlanStalenessService) invalidate(ctx context.Context, workspaceID string, matches func(icg.ExecutionPlan) bool) error {
	plans, err := s.store.ListActiveExecutionPlans(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("icg plan staleness: list active plans: %w", err)
	}
	for _, p := range plans {
		if !matches(p) {
			continue
		}
		// No sessionID: a ->stale transition never triggers the
		// gate/compliance pre-condition (that only fires on
		// validated->approved), so there is no checklist to attribute to a
		// session here — this is a system-triggered transition, not a
		// human action.
		if _, err := s.mover.Move(ctx, workspaceID, "", p.ID, icg.PlanStale); err != nil {
			return fmt.Errorf("icg plan staleness: mark %s stale: %w", p.ID, err)
		}
	}
	return nil
}
