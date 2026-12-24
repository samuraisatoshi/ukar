package icgapp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// SnapshotService produces the self-contained backup/DR export of an ICG env
// (CD-ICG-SNAPSHOT-EXPORT-RESTORE). It is deliberately store-only — no file
// I/O, no git — those are infra concerns wired around it (see
// internal/infra/icg for the git publisher that writes/commits Export's result).
type SnapshotService struct {
	store       icg.Store
	policyStore icg.PolicyStore
}

func NewSnapshotService(store icg.Store, policyStore icg.PolicyStore) *SnapshotService {
	return &SnapshotService{store: store, policyStore: policyStore}
}

// Export reads the full ICG state for (workspaceID, env) — its declared
// entities/edges plus every global catalog (types/policies/templates) —
// inside a single REPEATABLE READ, read-only transaction, so the result is a
// coherent point-in-time snapshot even if other mutations land concurrently.
// workspaceID is now passed explicitly by the caller (CD-ICG-WORKSPACE-ID-
// MANDATORY) instead of being resolved from env alone, since multiple
// workspaces may share the same env name. Fails fast if (workspaceID, env)
// isn't linked (icg.env-workspace-link) — a Snapshot without a confirmed
// destination is not useful for backup, so this is checked here rather than
// deferred to the caller that writes it to disk.
func (s *SnapshotService) Export(ctx context.Context, workspaceID, env string) (icg.Snapshot, error) {
	if env == "" {
		return icg.Snapshot{}, fmt.Errorf("icg: env is required")
	}
	if workspaceID == "" {
		return icg.Snapshot{}, fmt.Errorf("%w: workspace_id is required", icg.ErrInvalidWorkspaceID)
	}
	linked, err := s.store.GetEnvWorkspace(ctx, workspaceID, env)
	if err != nil {
		return icg.Snapshot{}, fmt.Errorf("icg: confirm workspace link for env %q: %w", env, err)
	}
	if !linked {
		return icg.Snapshot{}, fmt.Errorf("icg: no workspace mapped for env %q — call icg.env-workspace-link first", env)
	}

	snap := icg.Snapshot{
		Env:         env,
		WorkspaceID: workspaceID,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}
	err = s.store.RunInSnapshotTx(ctx, func(ctx context.Context, tx icg.Store) error {
		var err error
		if snap.EntityTypes, err = tx.ListEntityTypes(ctx); err != nil {
			return fmt.Errorf("list entity types: %w", err)
		}
		if snap.RelationTypes, err = tx.ListRelationTypes(ctx); err != nil {
			return fmt.Errorf("list relation types: %w", err)
		}
		if snap.Templates, err = tx.ListTemplates(ctx); err != nil {
			return fmt.Errorf("list templates: %w", err)
		}
		if snap.Entities, err = tx.ListEntities(ctx, workspaceID, env, "", ""); err != nil {
			return fmt.Errorf("list entities: %w", err)
		}
		if snap.Edges, err = tx.ListEdgesByEnv(ctx, workspaceID, env); err != nil {
			return fmt.Errorf("list edges: %w", err)
		}

		assessment, err := tx.GetAssessment(ctx, workspaceID, env)
		if err != nil {
			if !errors.Is(err, icg.ErrAssessmentNotFound) {
				return fmt.Errorf("get assessment: %w", err)
			}
		} else {
			snap.Assessments = []icg.Assessment{assessment}
		}

		gate, err := tx.GetGate(ctx, workspaceID, env)
		if err != nil {
			return fmt.Errorf("get gate: %w", err)
		}
		snap.Gates = []icg.Gate{gate}
		return nil
	})
	if err != nil {
		return icg.Snapshot{}, fmt.Errorf("icg: export snapshot for env %q: %w", env, err)
	}

	// Policies live behind a separate PolicyStore port, outside the
	// icg.Store transaction boundary — read best-effort right after (policies
	// change far less often than entities/edges, so a few ms of skew here
	// doesn't create the orphaned-reference risk a mid-transaction write would).
	if s.policyStore != nil {
		if snap.Policies, err = s.policyStore.ListPolicies(ctx, "", "", false); err != nil {
			return icg.Snapshot{}, fmt.Errorf("icg: export snapshot for env %q: list policies: %w", env, err)
		}
	}
	return snap, nil
}

// RestoreResult reports what RestoreSnapshot found (dry_run) or applied.
// Entities gets the full New/Updated/Unchanged breakdown from the existing
// reconciler (the part of a restore an operator actually needs to inspect
// before trusting it); the catalogs restore is idempotent upsert-by-PK with
// nothing meaningful to diff, so they're reported as plain counts.
type RestoreResult struct {
	Env                string       `json:"env"`
	DryRun             bool         `json:"dry_run"`
	Entities           ImportResult `json:"entities"`
	EdgesTotal         int          `json:"edges_total"`
	TypesTotal         int          `json:"types_total"`
	RelationTypesTotal int          `json:"relation_types_total"`
	PoliciesTotal      int          `json:"policies_total"`
	TemplatesTotal     int          `json:"templates_total"`
}

// RestoreSnapshot re-materializes snap into the live ICG store — the
// inverse of Export. Reuses the same idempotent reconciliation core as
// icg.import-from-state/icg.discover (reconcileEntities/ensureEntityTypes)
// for entities, treating a Snapshot as just another import source. Order is
// fixed and matters: EntityTypes/RelationTypes before Entities (RegisterEntity
// validates type_id exists) before Edges (LinkEdge validates relation_type
// and from/to entities exist) — never reordered, never partially applied
// past the first hard failure. dryRun reports the entity diff without
// writing anything; every write below is itself idempotent (UpsertEntityType/
// UpsertRelationType/UpsertTemplate/UpsertEdge/UpsertAssessment/UpsertGate all
// upsert by PK), except AddPolicy, whose ErrDuplicatePolicy is treated as
// "already restored", not a failure.
func (s *Service) RestoreSnapshot(ctx context.Context, snap icg.Snapshot, dryRun bool) (RestoreResult, error) {
	if snap.Env == "" {
		return RestoreResult{}, fmt.Errorf("icg: snapshot has no env")
	}
	if snap.WorkspaceID == "" {
		return RestoreResult{}, fmt.Errorf("%w: snapshot has no workspace_id", icg.ErrInvalidWorkspaceID)
	}
	result := RestoreResult{
		Env: snap.Env, DryRun: dryRun,
		EdgesTotal: len(snap.Edges), TypesTotal: len(snap.EntityTypes),
		RelationTypesTotal: len(snap.RelationTypes), PoliciesTotal: len(snap.Policies),
		TemplatesTotal: len(snap.Templates),
	}

	entityDiff, err := s.reconcileEntities(ctx, snap.WorkspaceID, snap.Env, "icg-snapshot", snap.Entities, nil, true)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("icg: restore snapshot for env %q: diff entities: %w", snap.Env, err)
	}
	result.Entities = entityDiff
	if dryRun {
		return result, nil
	}

	for _, t := range snap.EntityTypes {
		if err := s.store.UpsertEntityType(ctx, t); err != nil {
			return RestoreResult{}, fmt.Errorf("icg: restore snapshot for env %q: entity type %q: %w", snap.Env, t.ID, err)
		}
	}
	for _, t := range snap.RelationTypes {
		if err := s.store.UpsertRelationType(ctx, t); err != nil {
			return RestoreResult{}, fmt.Errorf("icg: restore snapshot for env %q: relation type %q: %w", snap.Env, t.ID, err)
		}
	}
	if s.policyStore != nil {
		for _, p := range snap.Policies {
			if err := s.policyStore.AddPolicy(ctx, p); err != nil && !errors.Is(err, icg.ErrDuplicatePolicy) {
				return RestoreResult{}, fmt.Errorf("icg: restore snapshot for env %q: policy %q: %w", snap.Env, p.ID, err)
			}
		}
	}
	for _, t := range snap.Templates {
		if err := s.store.UpsertTemplate(ctx, t); err != nil {
			return RestoreResult{}, fmt.Errorf("icg: restore snapshot for env %q: template %q: %w", snap.Env, t.EntityType, err)
		}
	}

	if _, err := s.reconcileEntities(ctx, snap.WorkspaceID, snap.Env, "icg-snapshot", snap.Entities, nil, false); err != nil {
		return RestoreResult{}, fmt.Errorf("icg: restore snapshot for env %q: apply entities: %w", snap.Env, err)
	}
	for _, e := range snap.Edges {
		e.WorkspaceID = snap.WorkspaceID
		if _, err := s.LinkEdge(ctx, e); err != nil {
			return RestoreResult{}, fmt.Errorf("icg: restore snapshot for env %q: edge %q: %w", snap.Env, e.ID, err)
		}
	}
	for _, a := range snap.Assessments {
		a.WorkspaceID = snap.WorkspaceID
		if err := s.store.UpsertAssessment(ctx, a); err != nil {
			return RestoreResult{}, fmt.Errorf("icg: restore snapshot for env %q: assessment: %w", snap.Env, err)
		}
	}
	for _, g := range snap.Gates {
		g.WorkspaceID = snap.WorkspaceID
		if err := s.store.UpsertGate(ctx, g); err != nil {
			return RestoreResult{}, fmt.Errorf("icg: restore snapshot for env %q: gate: %w", snap.Env, err)
		}
	}

	result.Entities.Persisted = true
	return result, nil
}
