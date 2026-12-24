package icgapp

import (
	"context"
	"fmt"
)

// Discover enumerates live resources from a cloud provider and reconciles them
// into the ICG graph (W3 of EP-112, orchestrating the W1 lister + W2 mapper),
// scoped to workspaceID. project may be empty for GCP, in which case it is
// resolved from a 'project' entity already in the graph. dryRun computes the
// diff without persisting.
func (s *Service) Discover(ctx context.Context, workspaceID, provider, project, env string, kinds []string, dryRun bool) (ImportResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return ImportResult{}, err
	}
	if env == "" {
		return ImportResult{}, fmt.Errorf("icg.discover: env is required")
	}
	lister, err := s.listerFor(provider)
	if err != nil {
		return ImportResult{}, err
	}
	if provider == "" {
		provider = lister.Provider()
	}

	if project == "" {
		if ents, lErr := s.store.ListEntities(ctx, workspaceID, env, "", ""); lErr == nil {
			project = driftResolveProjectID(ents)
		}
	}

	resources, err := lister.ListResources(ctx, project, kinds)
	if err != nil {
		return ImportResult{}, fmt.Errorf("icg.discover: list %s resources: %w", provider, err)
	}
	return s.ReconcileResources(ctx, workspaceID, env, provider, resources, dryRun)
}

// SetResourceLister overrides the provider-derived lister. Intended for tests
// and for wiring a preconfigured lister at startup.
func (s *Service) SetResourceLister(l CloudResourceLister) { s.resourceLister = l }

// listerFor returns the injected lister when set (tests), otherwise the lister
// for the provider. Only GCP is supported today; AWS lands in CD-1109.
func (s *Service) listerFor(provider string) (CloudResourceLister, error) {
	if s.resourceLister != nil {
		return s.resourceLister, nil
	}
	switch provider {
	case "", "gcp":
		return NewGcpResourceLister(), nil
	default:
		return nil, fmt.Errorf("icg.discover: unsupported provider %q (gcp only; aws in CD-1109)", provider)
	}
}
