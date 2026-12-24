package icgapp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// reconcileEntities computes the New/Updated/Unchanged diff of the given
// entities against the current graph for (workspaceID, env) and, unless
// dryRun, upserts them idempotently (auto-registering any missing entity
// type first). It is the shared reconciliation core behind both
// icg.import-from-state (W0, CD-1110) and icg.discover (W1+W2).
func (s *Service) reconcileEntities(ctx context.Context, workspaceID, env, source string, entities []icg.Entity, skipped []string, dryRun bool) (ImportResult, error) {
	existing, err := s.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return ImportResult{}, fmt.Errorf("icg.reconcile: list entities: %w", err)
	}
	byID := make(map[string]icg.Entity, len(existing))
	for _, e := range existing {
		byID[e.ID] = e
	}

	result := ImportResult{Source: source, Env: env, Parsed: len(entities), TypesSkipped: skipped}
	for _, e := range entities {
		switch cur, found := byID[e.ID]; {
		case !found:
			result.New = append(result.New, diffItem(e))
		case entityChanged(cur, e):
			result.Updated = append(result.Updated, diffItem(e))
		default:
			result.Unchanged++
		}
	}

	if dryRun {
		return result, nil
	}

	if err := s.ensureEntityTypes(ctx, entities); err != nil {
		return ImportResult{}, err
	}
	for _, e := range entities {
		// Callers (parsers, cloud listers) build entities without knowing
		// workspaceID — it's the reconciler's job, not theirs, to stamp it.
		e.WorkspaceID = workspaceID
		if _, err := s.RegisterEntity(ctx, e); err != nil {
			return ImportResult{}, fmt.Errorf("icg.reconcile: register %s/%s: %w", e.TypeID, e.Name, err)
		}
	}
	result.Persisted = true
	return result, nil
}

// entitiesFromResources maps discovered CloudResources to ICG entities. Kind is
// already the ICG type_id (see CD-1103), so this is a 1:1 projection; region,
// project and labels are preserved as metadata.
func entitiesFromResources(resources []CloudResource, workspaceID, env string) []icg.Entity {
	out := make([]icg.Entity, 0, len(resources))
	for _, r := range resources {
		name := normalizeName(r.Name)
		if name == "" {
			continue
		}
		out = append(out, icg.Entity{
			ID:          deriveEntityID(env, r.Kind, name),
			TypeID:      r.Kind,
			Env:         env,
			Name:        name,
			WorkspaceID: workspaceID,
			Metadata:    resourceMetadata(r),
		})
	}
	return out
}

// ReconcileResources maps discovered cloud resources to ICG entities and
// reconciles them into the graph (idempotent upsert; dryRun computes the diff
// only). Consumed by icg.discover (CD-1105).
func (s *Service) ReconcileResources(ctx context.Context, workspaceID, env, provider string, resources []CloudResource, dryRun bool) (ImportResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return ImportResult{}, err
	}
	if env == "" {
		return ImportResult{}, fmt.Errorf("icg.reconcile: env is required")
	}
	source := provider
	if source == "" {
		source = "discover"
	}
	return s.reconcileEntities(ctx, workspaceID, env, source, entitiesFromResources(resources, workspaceID, env), nil, dryRun)
}

// resourceMetadata builds entity metadata JSON from a resource's region,
// project and labels. Always returns valid JSON ("{}" when empty).
func resourceMetadata(r CloudResource) json.RawMessage {
	meta := map[string]any{}
	if r.Region != "" {
		meta["region"] = r.Region
	}
	if r.Project != "" {
		meta["project"] = r.Project
	}
	if len(r.Labels) > 0 {
		meta["labels"] = r.Labels
	}
	if len(meta) == 0 {
		return json.RawMessage("{}")
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return json.RawMessage("{}")
	}
	return b
}
