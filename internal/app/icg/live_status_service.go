package icgapp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// SetLiveStatusReader wires the live cloud status reader for
// icg.entity-refresh-status (EP-ICG-LIVE-CMDB); nil disables the feature.
func (s *Service) SetLiveStatusReader(r LiveStatusReader) { s.liveStatusReader = r }

// RefreshEntityLiveStatus pulls live config for entityID from its cloud
// provider and merges it into Metadata["_observed"] with a fresh
// _observed_at timestamp. Requires Metadata["project"] to already be set
// (from discover/import) — there's no other way to know which project to
// query. Goes through UpdateEntity so the credential-shape guard
// (CD-ICG-SECRET-REDACTION-HARDENING) and audit trail apply automatically.
func (s *Service) RefreshEntityLiveStatus(ctx context.Context, workspaceID, entityID string) (icg.Entity, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return icg.Entity{}, err
	}
	if s.liveStatusReader == nil {
		return icg.Entity{}, fmt.Errorf("icg: live status collection not configured")
	}
	existing, err := s.store.GetEntity(ctx, workspaceID, entityID)
	if err != nil {
		return icg.Entity{}, err
	}
	var meta map[string]any
	if len(existing.Metadata) > 0 {
		if err := json.Unmarshal(existing.Metadata, &meta); err != nil {
			meta = map[string]any{}
		}
	} else {
		meta = map[string]any{}
	}
	project, _ := meta["project"].(string)
	if project == "" {
		return icg.Entity{}, fmt.Errorf("icg: entity %q has no metadata.project — required for live status refresh", entityID)
	}
	region, _ := meta["region"].(string)

	fields, found, err := s.liveStatusReader.ReadLiveStatus(ctx, project, region, existing.Name)
	if err != nil {
		return icg.Entity{}, fmt.Errorf("icg: live status refresh for %q: %w", entityID, err)
	}
	if !found {
		return icg.Entity{}, fmt.Errorf("icg: entity %q not found in live cloud state (project=%s region=%s name=%s)", entityID, project, region, existing.Name)
	}
	observed := make(map[string]any, len(fields)+1)
	for k, v := range fields {
		observed[k] = v
	}
	observed["_observed_at"] = time.Now().UTC().Format(time.RFC3339)
	meta["_observed"] = observed

	newMetadata, err := json.Marshal(meta)
	if err != nil {
		return icg.Entity{}, fmt.Errorf("icg: marshal updated metadata for %q: %w", entityID, err)
	}
	return s.UpdateEntity(ctx, workspaceID, entityID, icg.Entity{Metadata: newMetadata})
}
