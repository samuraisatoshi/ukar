package icgapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ResolveConfig derives config values for env from the ICG graph outputs using
// the well-known value-source catalog (EP-115 W4). Unresolved keys (no source
// entity/output in the graph) are returned so the caller/gate can block a deploy
// that would otherwise need a hand-typed value.
func (s *Service) ResolveConfig(ctx context.Context, workspaceID, env string) (icg.Resolution, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return icg.Resolution{}, err
	}
	if env == "" {
		return icg.Resolution{}, fmt.Errorf("icg.resolve-config: env is required")
	}
	entities, err := s.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return icg.Resolution{}, fmt.Errorf("icg.resolve-config: list entities: %w", err)
	}
	return icg.ResolveValues(icg.WellKnownValueSources(), entities), nil
}
