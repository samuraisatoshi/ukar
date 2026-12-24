package dmapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Orphan-layer pruning: rules and decisions live in
// 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md (Decisions, Terminology).

// ErrOrphanScopeUnavailable is returned when the service is not fully wired.
var ErrOrphanScopeUnavailable = errors.New("dmapp: orphan-scope service is not fully wired")

// ErrNoRegisteredRoot is returned when a workspace has neither a registered root nor a
// directory, so nothing can be told apart as live.
var ErrNoRegisteredRoot = errors.New("no registered root and no directory: every layer would look orphaned")

// OrphanScopeRoots lists the roots registered for a workspace.
type OrphanScopeRoots interface {
	ListRoots(ctx context.Context, workspaceID string) ([]domainmap.DomainRoot, error)
}

// WorkspaceDirLookup returns the directory registered for a workspace, or
// domainmap.ErrNotFound when the workspace does not exist.
type WorkspaceDirLookup func(ctx context.Context, workspaceID string) (string, error)

// PathResolver returns the canonical (symlink-resolved) form of a path.
type PathResolver func(path string) (string, error)

// OrphanScopeService finds the layers whose root is no longer registered and
// removes them through the pruner, or previews the removal.
type OrphanScopeService struct {
	scopes  domainmap.ScopeStateRepo
	roots   OrphanScopeRoots
	wsDir   WorkspaceDirLookup
	resolve PathResolver
	pruner  domainmap.OrphanScopePruner
	purger  domainmap.VectorPurger
	stamps  domainmap.ScopeStampReader // optional: only RemovableOrphanFiles needs it
}

// NewOrphanScopeService wires the service; every dependency is required.
func NewOrphanScopeService(
	scopes domainmap.ScopeStateRepo,
	roots OrphanScopeRoots,
	wsDir WorkspaceDirLookup,
	resolve PathResolver,
	pruner domainmap.OrphanScopePruner,
) *OrphanScopeService {
	return &OrphanScopeService{scopes: scopes, roots: roots, wsDir: wsDir, resolve: resolve, pruner: pruner}
}

// SetVectorPurger wires the optional ghost-vector purge that follows an apply.
func (s *OrphanScopeService) SetVectorPurger(p domainmap.VectorPurger) { s.purger = p }

// Run prunes (apply=true) or previews (apply=false) the orphan layers of
// workspaceID. Layers are read before the registered roots, so a root added
// while this runs can only make the run keep more, never less.
func (s *OrphanScopeService) Run(ctx context.Context, workspaceID string, apply bool) (domainmap.OrphanPruneReport, error) {
	if s == nil || s.scopes == nil || s.roots == nil || s.wsDir == nil || s.resolve == nil || s.pruner == nil {
		return domainmap.OrphanPruneReport{}, ErrOrphanScopeUnavailable
	}
	scopes, err := s.scopes.GetAll(ctx, workspaceID)
	if err != nil {
		return domainmap.OrphanPruneReport{}, fmt.Errorf("orphan_scope_service: list layers: %w", err)
	}
	registered, err := s.registeredForms(ctx, workspaceID)
	if err != nil {
		return domainmap.OrphanPruneReport{}, err
	}

	keys := make([]string, 0, len(scopes))
	for _, sc := range scopes {
		keys = append(keys, sc.ScopeKey)
	}
	orphans := domainmap.OrphanScopeKeys(keys, registered)
	if len(orphans) == 0 {
		return domainmap.OrphanPruneReport{WorkspaceID: workspaceID, Applied: apply}, nil
	}
	report, err := s.pruner.PruneOrphanScopes(ctx, workspaceID, orphans, apply)
	if err != nil {
		return domainmap.OrphanPruneReport{}, fmt.Errorf("orphan_scope_service: prune: %w", err)
	}
	return purgeAfterRemoval(ctx, s.purger, workspaceID, report, apply)
}

// registeredForms returns every spelling of the roots registered for workspaceID and of
// its directory: the paths a layer's root may legitimately be written as.
func (s *OrphanScopeService) registeredForms(ctx context.Context, workspaceID string) ([]string, error) {
	roots, err := s.roots.ListRoots(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("orphan_scope_service: list roots: %w", err)
	}
	dir, err := s.wsDir(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("orphan_scope_service: workspace directory: %w", err)
	}
	registered := make([]string, 0, 2*(len(roots)+1))
	for _, r := range roots {
		registered = append(registered, s.pathForms(r.Path)...)
	}
	if dir != "" {
		registered = append(registered, s.pathForms(dir)...)
	}
	return registered, nil
}

// SetScopeStampReader wires the read of layers with their analysis time, which
// RemovableOrphanFiles needs to apply the same freshness guard as the prune.
func (s *OrphanScopeService) SetScopeStampReader(r domainmap.ScopeStampReader) { s.stamps = r }

var _ domainmap.OrphanFileSource = (*OrphanScopeService)(nil)

// RemovableOrphanFiles returns the files only removable orphan layers own: the ones a prune
// of workspaceID would remove right now. Nothing is changed. Layers are read before roots,
// as in Run, so a root added meanwhile can only make the answer smaller.
func (s *OrphanScopeService) RemovableOrphanFiles(ctx context.Context, workspaceID string) (map[string]struct{}, error) {
	if s == nil || s.stamps == nil || s.roots == nil || s.wsDir == nil || s.resolve == nil {
		return nil, ErrOrphanScopeUnavailable
	}
	states, err := s.stamps.ListStamped(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("orphan_scope_service: list layers: %w", err)
	}
	registered, err := s.registeredForms(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if len(registered) == 0 {
		// With nothing registered every layer would look orphaned and the index would skip
		// every entity: refuse instead of answering with an empty index.
		return nil, fmt.Errorf("orphan_scope_service: workspace %q: %w", workspaceID, ErrNoRegisteredRoot)
	}
	keys := make([]string, 0, len(states))
	for _, st := range states {
		keys = append(keys, st.ScopeKey)
	}
	orphans := domainmap.OrphanScopeKeys(keys, registered)
	return domainmap.PlanOrphanRemoval(states, orphans).Files(), nil
}

func (s *OrphanScopeService) pathForms(path string) []string { return pathFormsOf(s.resolve, path) }

// pathFormsOf returns the typed form of path and, when it can be computed, its
// resolved form. An unresolvable path keeps only the typed form.
func pathFormsOf(resolve PathResolver, path string) []string {
	forms := []string{filepath.Clean(path)}
	if resolved, err := resolve(path); err == nil && resolved != "" {
		forms = append(forms, resolved)
	}
	return forms
}
