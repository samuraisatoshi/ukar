package icgapp

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// actorCtxKey is the private context key carrying the A2A session id of the
// caller responsible for a mutation (EP-113 audit trail).
type actorCtxKey struct{}

// ContextWithActor returns a context carrying the mutation actor (session id).
// An empty actor is stored as-is (AC4: empty when the header is absent).
func ContextWithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorCtxKey{}, actor)
}

// ActorFromContext returns the actor that ContextWithActor stored, or "". Callers and tests read it here.
func ActorFromContext(ctx context.Context) string { return actorFromContext(ctx) }

// actorFromContext returns the actor stored by ContextWithActor, or "".
func actorFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(actorCtxKey{}).(string); ok {
		return v
	}
	return ""
}

// emitEvent records an audit event for a mutation. It is best-effort: a nil
// EventStore (not wired) is a no-op, and an append failure is logged at error
// level (never silently swallowed) without failing the primary mutation — the
// endpoint contract must not depend on the audit trail's availability.
// Independent of the audit trail, it also invalidates any ICGExecutionPlan
// referencing the mutated entity/edge (CD-ICG-PLAN-STALENESS-INVALIDATION) —
// a brand-new entity/edge (EventCreated) cannot yet be referenced by any
// existing plan, so only Updated/Deleted trigger a check; Updated skips
// invalidation when Before/After are byte-identical (idempotent write).
func (s *Service) emitEvent(ctx context.Context, e icg.EntityEvent) {
	if s.events != nil {
		e.Actor = actorFromContext(ctx)
		if _, err := s.events.AppendEvent(ctx, e); err != nil {
			slog.Error("icg: audit event append failed",
				"op", string(e.Op), "entity_id", e.EntityID, "edge_id", e.EdgeID, "err", err)
		}
	}
	s.invalidatePlansForEvent(ctx, e)
}

// invalidatePlansForEvent applies the CD-ICG-PLAN-STALENESS-INVALIDATION
// rule described in emitEvent's doc comment.
func (s *Service) invalidatePlansForEvent(ctx context.Context, e icg.EntityEvent) {
	if s.planInvalidator == nil || e.Op == icg.EventCreated {
		return
	}
	if e.Op == icg.EventUpdated && bytes.Equal(e.Before, e.After) {
		return
	}
	var err error
	switch {
	case e.EntityID != "":
		err = s.planInvalidator.InvalidateForEntity(ctx, e.WorkspaceID, e.EntityID)
	case e.EdgeID != "":
		err = s.planInvalidator.InvalidateForEdge(ctx, e.WorkspaceID, e.EdgeID)
	}
	if err != nil {
		slog.Error("icg: plan staleness invalidation failed",
			"op", string(e.Op), "entity_id", e.EntityID, "edge_id", e.EdgeID, "err", err)
	}
}

// invalidatePlansForPolicy invalidates referencing plans after AddPolicy or
// DeactivatePolicy, across every workspace that owns at least one execution
// plan — policies are a global catalog, so a policy change can affect plans
// anywhere. Deliberately sourced from ListExecutionPlanWorkspaces, not
// ListEnvWorkspaces: a workspace can have plans without ever having called
// icg.env-workspace-link (that mapping is backup/snapshot-only), so driving
// this off it would silently skip those workspaces' plans. Unlike
// entity/edge events, policy writes have no before/after snapshot available
// here, so every AddPolicy/DeactivatePolicy call invalidates unconditionally
// — policy changes are far rarer than entity/edge writes, so this
// simplification's cost is negligible.
func (s *Service) invalidatePlansForPolicy(ctx context.Context, policyID string) {
	if s.planInvalidator == nil {
		return
	}
	workspaces, err := s.store.ListExecutionPlanWorkspaces(ctx)
	if err != nil {
		slog.Error("icg: plan staleness invalidation: list workspaces failed", "policy_id", policyID, "err", err)
		return
	}
	for _, workspaceID := range workspaces {
		if err := s.planInvalidator.InvalidateForPolicy(ctx, workspaceID, policyID); err != nil {
			slog.Error("icg: plan staleness invalidation failed", "workspace_id", workspaceID, "policy_id", policyID, "err", err)
		}
	}
}

// entityJSON marshals an entity snapshot for the audit trail (nil on error).
func entityJSON(e icg.Entity) json.RawMessage {
	b, err := json.Marshal(e)
	if err != nil {
		return nil
	}
	return b
}

// edgeJSON marshals an edge snapshot for the audit trail (nil on error).
func edgeJSON(e icg.Edge) json.RawMessage {
	b, err := json.Marshal(e)
	if err != nil {
		return nil
	}
	return b
}
