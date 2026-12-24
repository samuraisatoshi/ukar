package dmapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// DomainRootService is a thin application-layer wrapper over
// domainmap.DomainRootRepo: it owns domain-object construction (validation
// via domainmap.NewDomainRoot) so HTTP handlers never build a DomainRoot by
// hand (EP-DOMAINMAP-MULTI-ROOT card 4).
type DomainRootService struct {
	repo domainmap.DomainRootRepo
}

// NewDomainRootService constructs a DomainRootService. repo is required.
func NewDomainRootService(repo domainmap.DomainRootRepo) *DomainRootService {
	return &DomainRootService{repo: repo}
}

// AddRoot validates and persists a DomainRoot for workspaceID. Rejects a
// path that overlaps (strict ancestor or descendant) with an
// already-registered root's path — dm_entities has no scope_key column, so
// two nested roots could prune each other's rows on re-analyze
// (CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS, resíduo 1). Registering the SAME
// path under a different name/language is still allowed (see
// domainmap.PathsOverlap).
//
// repo.Add is an upsert on (workspace_id, name) — re-adding an EXISTING name
// with an edited path is the documented way to move/rename a root, not a
// second registration. The overlap check must exclude that root's OWN prior
// entry (by Name) from the comparison, or editing "backend" from /repo to
// /repo/backend would be rejected as "overlaps with root backend (/repo)" —
// i.e. overlapping with itself (round-1 review Major #1).
func (s *DomainRootService) AddRoot(ctx context.Context, workspaceID, name, path, language string) (domainmap.DomainRoot, error) {
	root, err := domainmap.NewDomainRoot(workspaceID, name, path, language)
	if err != nil {
		return domainmap.DomainRoot{}, err
	}
	existing, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return domainmap.DomainRoot{}, fmt.Errorf("domain_root_service: add: list existing roots: %w", err)
	}
	for _, other := range existing {
		if other.Name == root.Name {
			continue // editing this SAME root (upsert), not a second registration
		}
		if domainmap.PathsOverlap(root.Path, other.Path) {
			return domainmap.DomainRoot{}, fmt.Errorf("%w: %q overlaps with root %q (%q)",
				domainmap.ErrOverlappingRootPath, root.Path, other.Name, other.Path)
		}
	}
	if err := s.repo.Add(ctx, root); err != nil {
		return domainmap.DomainRoot{}, fmt.Errorf("domain_root_service: add: %w", err)
	}
	return root, nil
}

// ListRoots returns every DomainRoot registered for workspaceID.
func (s *DomainRootService) ListRoots(ctx context.Context, workspaceID string) ([]domainmap.DomainRoot, error) {
	roots, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("domain_root_service: list: %w", err)
	}
	return roots, nil
}

// RemoveRoot deletes the DomainRoot named name for workspaceID.
func (s *DomainRootService) RemoveRoot(ctx context.Context, workspaceID, name string) error {
	if err := s.repo.Remove(ctx, workspaceID, name); err != nil {
		return fmt.Errorf("domain_root_service: remove: %w", err)
	}
	return nil
}

// ResolveRootName looks up the DomainRoot registered as name for
// workspaceID and returns its Path and Language — used by handleAnalyze to
// resolve a root_name request into the (Root, Language) pair that
// domainmap.ComputeScopeKey needs (the ScopeKey is computed from the
// resolved Path, not the name, so it matches whatever a caller would get by
// passing that same path directly via root=).
func (s *DomainRootService) ResolveRootName(ctx context.Context, workspaceID, name string) (path, language string, err error) {
	roots, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return "", "", fmt.Errorf("domain_root_service: resolve %q: %w", name, err)
	}
	for _, r := range roots {
		if r.Name == name {
			return r.Path, r.Language, nil
		}
	}
	return "", "", domainmap.ErrNotFound
}
