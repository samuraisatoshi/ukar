package icgapp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// SnapshotPublisher is the git backend for ICG snapshot export/restore
// (CD-ICG-SNAPSHOT-EXPORT-RESTORE). Satisfied by icginfra.GitPublisher; kept
// as a port here so Service doesn't depend on os/exec or git directly.
type SnapshotPublisher interface {
	Publish(ctx context.Context, snap icg.Snapshot) (icg.PublishResult, error)
	Fetch(ctx context.Context, workspaceID, env string) (icg.Snapshot, error)
}

// requireWorkspaceID is the single fail-closed guard for every ICG entry
// point scoped by workspaceID (CD-ICG-WORKSPACE-ID-MANDATORY). An empty
// string passes Postgres' NOT NULL check just fine (it isn't NULL) and,
// without this guard, every write-capable method below would silently
// persist a phantom workspace_id='' row the instant resolveWorkspace (HTTP
// layer) has nothing to resolve to — exactly the "never default pro
// workspace de boot" failure the card's acceptance criteria forbid, just
// one layer down from the boot-workspace fallback already removed from
// resolveWorkspace. Used even by read-only methods for a uniform, explicit
// 400 instead of a silently-empty result.
func requireWorkspaceID(workspaceID string) error {
	if workspaceID == "" {
		return fmt.Errorf("%w: workspace_id is required", icg.ErrInvalidWorkspaceID)
	}
	return nil
}

// Service exposes ICG use-cases: type registry, graph CRUD, gate lifecycle, policy management.
type Service struct {
	store       icg.Store
	policyStore icg.PolicyStore
	// resourceLister overrides the provider-derived lister; nil in production
	// (a GCP lister is built per Discover call) and injected in tests.
	resourceLister CloudResourceLister
	// events is the audit-trail sink; nil disables audit emission (EP-113).
	events icg.EventStore
	// liveStatusReader is optional; nil disables icg.entity-refresh-status (EP-ICG-LIVE-CMDB)
	liveStatusReader LiveStatusReader
	// snapshotSvc gathers a coherent point-in-time Snapshot for ExportSnapshot.
	snapshotSvc *SnapshotService
	// publisher writes a Snapshot to git; nil until SetSnapshotPublisher is
	// called (production wiring in cmd/ukar-core/register_icg.go).
	publisher SnapshotPublisher
	// planInvalidator marks ICGExecutionPlans stale on referenced
	// entity/edge/policy mutations; nil disables invalidation
	// (CD-ICG-PLAN-STALENESS-INVALIDATION).
	planInvalidator PlanInvalidator
	// corrections performs remove/unlink/retype (CD-ICG-MCP-CORRECTION-SURFACE); nil until
	// SetCorrectionStore is called, and those operations then fail with ErrCorrectionUnavailable.
	corrections icg.CorrectionStore
}

// PlanInvalidator marks ICGExecutionPlans stale when a referenced
// entity/edge/policy mutates (CD-ICG-PLAN-STALENESS-INVALIDATION). Satisfied
// structurally by *PlanStalenessService. A nil planInvalidator on Service
// disables invalidation entirely — mutations proceed exactly as before this
// feature existed.
type PlanInvalidator interface {
	InvalidateForEntity(ctx context.Context, workspaceID, entityID string) error
	InvalidateForEdge(ctx context.Context, workspaceID, edgeID string) error
	InvalidateForPolicy(ctx context.Context, workspaceID, policyID string) error
}

// SetEventStore wires the audit-trail sink for mutation events (EP-113 W2).
func (s *Service) SetEventStore(e icg.EventStore) { s.events = e }

// SetPlanInvalidator wires stale-plan invalidation on referenced
// entity/edge/policy mutations (CD-ICG-PLAN-STALENESS-INVALIDATION).
func (s *Service) SetPlanInvalidator(pi PlanInvalidator) { s.planInvalidator = pi }

// SetSnapshotPublisher wires the git backend for ExportSnapshot
// (CD-ICG-SNAPSHOT-EXPORT-RESTORE). Without it, ExportSnapshot fails with a
// clear "not configured" error rather than a nil-pointer panic.
func (s *Service) SetSnapshotPublisher(p SnapshotPublisher) { s.publisher = p }

func NewService(store icg.Store, policyStore icg.PolicyStore) *Service {
	return &Service{store: store, policyStore: policyStore, snapshotSvc: NewSnapshotService(store, policyStore)}
}

// ExportSnapshot gathers (workspaceID, env)'s full ICG state
// (SnapshotService.Export) and publishes it to its dedicated git branch
// (SetSnapshotPublisher). workspaceID is now passed explicitly by the
// caller (CD-ICG-WORKSPACE-ID-MANDATORY) instead of being resolved from env
// alone, since multiple workspaces may share the same env name.
func (s *Service) ExportSnapshot(ctx context.Context, workspaceID, env string) (icg.PublishResult, error) {
	if s.publisher == nil {
		return icg.PublishResult{}, fmt.Errorf("icg: snapshot publisher not configured")
	}
	snap, err := s.snapshotSvc.Export(ctx, workspaceID, env)
	if err != nil {
		return icg.PublishResult{}, err
	}
	return s.publisher.Publish(ctx, snap)
}

// RestoreSnapshotFromGit fetches (workspaceID, env)'s most recently exported
// snapshot from its dedicated git branch and re-materializes it via
// RestoreSnapshot — the tool-level entry point for icg.snapshot-restore.
func (s *Service) RestoreSnapshotFromGit(ctx context.Context, workspaceID, env string, dryRun bool) (RestoreResult, error) {
	if s.publisher == nil {
		return RestoreResult{}, fmt.Errorf("icg: snapshot publisher not configured")
	}
	linked, err := s.store.GetEnvWorkspace(ctx, workspaceID, env)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("icg: resolve workspace for env %q: %w", env, err)
	}
	if !linked {
		return RestoreResult{}, fmt.Errorf("icg: no workspace mapped for env %q — call icg.env-workspace-link first", env)
	}
	snap, err := s.publisher.Fetch(ctx, workspaceID, env)
	if err != nil {
		return RestoreResult{}, err
	}
	// The caller's workspaceID (just confirmed linked above) is authoritative,
	// not whatever the fetched snapshot file happens to carry — a legacy
	// snapshot predating CD-ICG-WORKSPACE-ID-MANDATORY has no WorkspaceID at
	// all, and trusting the file blindly would let a stale/foreign snapshot
	// restore into the wrong workspace.
	snap.WorkspaceID = workspaceID
	return s.RestoreSnapshot(ctx, snap, dryRun)
}

// EnvWorkspace confirms (workspaceID, env) is linked (icg.env-workspace-link)
// — exposed for callers (icg.graph-view-export) that need to confirm the
// mapping before resolving where on disk to write.
func (s *Service) EnvWorkspace(ctx context.Context, workspaceID, env string) (bool, error) {
	return s.store.GetEnvWorkspace(ctx, workspaceID, env)
}

// ─── Type registry ──────────────────────────────────────────────────────────
// Global catalog, intentionally not workspace-scoped (see icg.Store).

func (s *Service) RegisterEntityType(ctx context.Context, t icg.EntityType) error {
	for _, pid := range t.ParentTypes {
		if _, err := s.store.GetEntityType(ctx, pid); err != nil {
			if errors.Is(err, icg.ErrTypeNotFound) {
				return fmt.Errorf("%w: parent_type %q", icg.ErrInvalidTypeID, pid)
			}
			return err
		}
	}
	return s.store.UpsertEntityType(ctx, t)
}

func (s *Service) ListEntityTypes(ctx context.Context) ([]icg.EntityType, error) {
	return s.store.ListEntityTypes(ctx)
}

func (s *Service) RegisterRelationType(ctx context.Context, t icg.RelationType) error {
	return s.store.UpsertRelationType(ctx, t)
}

func (s *Service) ListRelationTypes(ctx context.Context) ([]icg.RelationType, error) {
	return s.store.ListRelationTypes(ctx)
}

// ─── Entity instances ───────────────────────────────────────────────────────
// CD-ICG-WORKSPACE-ID-MANDATORY: workspace_id is fail-closed — every entity
// mutation rejects an empty WorkspaceID instead of silently defaulting to
// a boot/global workspace.

func (s *Service) RegisterEntity(ctx context.Context, e icg.Entity) (icg.Entity, error) {
	if e.WorkspaceID == "" {
		return icg.Entity{}, fmt.Errorf("%w: workspace_id is required", icg.ErrInvalidWorkspaceID)
	}
	if err := icg.ValidateNoCredentialShapedValues(e.Metadata); err != nil {
		return icg.Entity{}, err
	}
	// Validate type_id exists.
	if _, err := s.store.GetEntityType(ctx, e.TypeID); err != nil {
		if errors.Is(err, icg.ErrTypeNotFound) {
			return icg.Entity{}, icg.ErrInvalidTypeID
		}
		return icg.Entity{}, err
	}
	// Validate parent_id if provided — must belong to the same workspace.
	if e.ParentID != "" {
		if _, err := s.store.GetEntity(ctx, e.WorkspaceID, e.ParentID); err != nil {
			if errors.Is(err, icg.ErrEntityNotFound) {
				return icg.Entity{}, icg.ErrInvalidParentID
			}
			return icg.Entity{}, err
		}
	}
	if e.ComplianceStatus == "" {
		e.ComplianceStatus = icg.StatusUnknown
	}
	if err := s.store.UpsertEntity(ctx, e); err != nil {
		return icg.Entity{}, err
	}
	saved, err := s.store.GetEntity(ctx, e.WorkspaceID, e.ID)
	if err != nil {
		return icg.Entity{}, err
	}
	s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: saved.WorkspaceID, EntityID: saved.ID, Op: icg.EventCreated, After: entityJSON(saved)})
	return saved, nil
}

func (s *Service) GetEntity(ctx context.Context, workspaceID, id string) (icg.Entity, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return icg.Entity{}, err
	}
	return s.store.GetEntity(ctx, workspaceID, id)
}

func (s *Service) UpdateEntity(ctx context.Context, workspaceID, id string, patch icg.Entity) (icg.Entity, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return icg.Entity{}, err
	}
	existing, err := s.store.GetEntity(ctx, workspaceID, id)
	if err != nil {
		return icg.Entity{}, err
	}
	before := entityJSON(existing)
	// Merge: name and metadata are patchable; type_id, env, workspace_id are immutable.
	if patch.Name != "" {
		existing.Name = patch.Name
	}
	if len(patch.Metadata) > 0 {
		if err := icg.ValidateNoCredentialShapedValues(patch.Metadata); err != nil {
			return icg.Entity{}, err
		}
		existing.Metadata = patch.Metadata
	}
	if patch.ParentID != "" {
		existing.ParentID = patch.ParentID
	}
	if err := s.store.UpsertEntity(ctx, existing); err != nil {
		return icg.Entity{}, err
	}
	saved, err := s.store.GetEntity(ctx, workspaceID, id)
	if err != nil {
		return icg.Entity{}, err
	}
	s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: saved.WorkspaceID, EntityID: saved.ID, Op: icg.EventUpdated, Before: before, After: entityJSON(saved)})
	return saved, nil
}

func (s *Service) ListEntities(ctx context.Context, workspaceID, env, typeID string, status icg.ComplianceStatus) ([]icg.Entity, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return nil, err
	}
	return s.store.ListEntities(ctx, workspaceID, env, typeID, status)
}

// Entity removal lives in correction_service.go (RemoveEntity): a deletion
// needs a reason, an audit trail and an explicit choice about the edges.

// ─── Edges ──────────────────────────────────────────────────────────────────

func (s *Service) LinkEdge(ctx context.Context, e icg.Edge) (icg.Edge, error) {
	if e.WorkspaceID == "" {
		return icg.Edge{}, fmt.Errorf("%w: workspace_id is required", icg.ErrInvalidWorkspaceID)
	}
	// Validate relation type.
	rt, err := s.store.GetRelationType(ctx, e.RelationType)
	if err != nil {
		if errors.Is(err, icg.ErrRelationTypeNotFound) {
			return icg.Edge{}, icg.ErrIncompatibleRelation
		}
		return icg.Edge{}, err
	}
	// Validate from/to entities exist IN THE SAME WORKSPACE — an edge into
	// another workspace's entity id fails exactly like a nonexistent one.
	fromEnt, err := s.store.GetEntity(ctx, e.WorkspaceID, e.FromID)
	if err != nil {
		return icg.Edge{}, fmt.Errorf("from_id: %w", err)
	}
	toEnt, err := s.store.GetEntity(ctx, e.WorkspaceID, e.ToID)
	if err != nil {
		return icg.Edge{}, fmt.Errorf("to_id: %w", err)
	}
	// Validate from/to types are compatible with the relation type (if constrained).
	if len(rt.FromTypes) > 0 && !contains(rt.FromTypes, fromEnt.TypeID) {
		return icg.Edge{}, icg.ErrIncompatibleRelation
	}
	if len(rt.ToTypes) > 0 && !contains(rt.ToTypes, toEnt.TypeID) {
		return icg.Edge{}, icg.ErrIncompatibleRelation
	}
	if err := s.store.UpsertEdge(ctx, e); err != nil {
		return icg.Edge{}, err
	}
	s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: e.WorkspaceID, EdgeID: e.ID, Op: icg.EventCreated, After: edgeJSON(e)})
	return e, nil
}

// ─── Graph view ─────────────────────────────────────────────────────────────

func (s *Service) GraphView(ctx context.Context, workspaceID, sessionID, env string) (icg.Graph, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return icg.Graph{}, err
	}
	entities, err := s.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return icg.Graph{}, err
	}
	edges, err := s.store.ListEdgesByEnv(ctx, workspaceID, env)
	if err != nil {
		return icg.Graph{}, err
	}
	// Record session marker so gate-check knows graph-view was called.
	if sessionID != "" {
		_ = s.recordCheck(ctx, workspaceID, sessionID, env, "graph-view")
	}
	return icg.Graph{Env: env, Entities: entities, Edges: edges}, nil
}

// ─── Gate ───────────────────────────────────────────────────────────────────

func (s *Service) GateCheck(ctx context.Context, workspaceID, sessionID, env string) (icg.GateCheckResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return icg.GateCheckResult{}, err
	}
	gate, err := s.store.GetGate(ctx, workspaceID, env)
	if err != nil {
		return icg.GateCheckResult{}, err
	}
	result := icg.GateCheckResult{GateStatus: gate.Status}

	if gate.Status == icg.GateClosed {
		result.Violations = []string{gate.BlockedReason}
	}

	// Check session-level checklist even if gate is open.
	marker, found, err := s.store.GetSessionMarker(ctx, workspaceID, sessionID, env)
	if err != nil {
		return icg.GateCheckResult{}, err
	}
	var missing []string
	if !found || marker.Override {
		if !found {
			missing = icg.RequiredChecks
		}
	} else {
		for _, req := range icg.RequiredChecks {
			if !contains(marker.Checks, req) {
				missing = append(missing, req)
			}
		}
	}
	result.MissingChecks = missing
	result.OK = gate.Status == icg.GateOpen && len(missing) == 0

	// Record gate-check call in session marker.
	_ = s.recordCheck(ctx, workspaceID, sessionID, env, "gate-check")
	return result, nil
}

func (s *Service) GateOverride(ctx context.Context, workspaceID, sessionID, env, reason string) error {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return err
	}
	marker := icg.SessionMarker{
		SessionID:      sessionID,
		WorkspaceID:    workspaceID,
		Env:            env,
		Checks:         icg.RequiredChecks,
		Override:       true,
		OverrideReason: reason,
		ExpiresAt:      time.Now().Add(4 * time.Hour),
	}
	return s.store.UpsertSessionMarker(ctx, marker)
}

func (s *Service) recordCheck(ctx context.Context, workspaceID, sessionID, env, check string) error {
	marker, found, err := s.store.GetSessionMarker(ctx, workspaceID, sessionID, env)
	if err != nil {
		return err
	}
	if !found {
		marker = icg.SessionMarker{
			SessionID:   sessionID,
			WorkspaceID: workspaceID,
			Env:         env,
			Checks:      []string{},
			ExpiresAt:   time.Now().Add(4 * time.Hour),
		}
	}
	if !contains(marker.Checks, check) {
		marker.Checks = append(marker.Checks, check)
	}
	marker.ExpiresAt = time.Now().Add(4 * time.Hour)
	return s.store.UpsertSessionMarker(ctx, marker)
}

func contains(slice []string, val string) bool {
	for _, s := range slice {
		if s == val {
			return true
		}
	}
	return false
}

// LinkEnvWorkspace registers that workspaceID owns env for backup/snapshot
// destination resolution (CD-ICG-ENV-WORKSPACE-MAP). Required before
// icg.snapshot-export/icg.snapshot-restore can resolve a destination.
// Claim-once semantics live in the store (ON CONFLICT DO NOTHING) — two
// different workspaces independently linking the same env name is exactly
// the supported case (CD-ICG-WORKSPACE-ID-MANDATORY), not a conflict.
func (s *Service) LinkEnvWorkspace(ctx context.Context, env, workspaceID string) error {
	if env == "" || workspaceID == "" {
		return fmt.Errorf("icg: env and workspace_id are required")
	}
	return s.store.SetEnvWorkspace(ctx, workspaceID, env)
}

func (s *Service) ListGates(ctx context.Context, workspaceID string) ([]icg.Gate, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return nil, err
	}
	return s.store.ListGates(ctx, workspaceID)
}
