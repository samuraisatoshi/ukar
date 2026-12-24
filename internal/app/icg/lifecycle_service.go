package icgapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// DriftFacts carries optional drift results the caller obtained from
// icg.test-drift. Assessed=false means drift was not run yet.
type DriftFacts struct {
	Assessed          bool
	MissingInGCP      int
	UndeclaredInGraph int
}

// LifecycleNext assembles the observable ICG state for env (entities, edges,
// gate) plus the caller-supplied intent and optional drift facts, and returns
// the prescribed next step of the declare-first journey. It mirrors
// GovernanceService.NextStep for cards: cheap reads + a pure decision function.
func (s *Service) LifecycleNext(ctx context.Context, workspaceID, env, intent string, drift DriftFacts) (icg.InfraAction, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return icg.InfraAction{}, err
	}
	if env == "" {
		return icg.InfraAction{}, fmt.Errorf("icg.lifecycle-next: env is required")
	}

	entities, err := s.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return icg.InfraAction{}, fmt.Errorf("icg.lifecycle-next: list entities: %w", err)
	}
	edges, err := s.store.ListEdgesByEnv(ctx, workspaceID, env)
	if err != nil {
		return icg.InfraAction{}, fmt.Errorf("icg.lifecycle-next: list edges: %w", err)
	}
	gate, err := s.store.GetGate(ctx, workspaceID, env)
	if err != nil {
		return icg.InfraAction{}, fmt.Errorf("icg.lifecycle-next: get gate: %w", err)
	}

	state := icg.InfraState{
		Env:               env,
		Intent:            intent,
		EntityCount:       len(entities),
		EdgeCount:         len(edges),
		GateOpen:          gate.Status == icg.GateOpen,
		GateReason:        gate.BlockedReason,
		DriftAssessed:     drift.Assessed,
		MissingInGCP:      drift.MissingInGCP,
		UndeclaredInGraph: drift.UndeclaredInGraph,
	}
	return icg.NextInfraStep(state), nil
}
