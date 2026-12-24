package dmapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Scoped reset: rules and decisions live in 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md
// (Decisions 4, Terminology). It reuses the orphan-layer prune engine and its freshness guard.

var (
	// ErrRootSelectorInvalid reports a selector that is missing, conflicting or malformed.
	ErrRootSelectorInvalid = errors.New("dmapp: root selector is invalid")
	// ErrRootSelectorUnknown reports a selector that matches no registered root.
	ErrRootSelectorUnknown = errors.New("dmapp: root selector matches no registered root")
)

// RootSelector picks one registered root by path or by name (exactly one of the two),
// optionally narrowed to a language and an extract mode. Same field names as analyze.
type RootSelector struct {
	Root, RootName, Language, Mode string
}

// ScopedResetService removes the stored layers of one registered root, or previews it.
type ScopedResetService struct {
	scopes  domainmap.ScopeStateRepo
	roots   OrphanScopeRoots
	wsDir   WorkspaceDirLookup
	resolve PathResolver
	pruner  domainmap.OrphanScopePruner
	purger  domainmap.VectorPurger
}

// NewScopedResetService wires the service; every dependency is required.
func NewScopedResetService(
	scopes domainmap.ScopeStateRepo,
	roots OrphanScopeRoots,
	wsDir WorkspaceDirLookup,
	resolve PathResolver,
	pruner domainmap.OrphanScopePruner,
) *ScopedResetService {
	return &ScopedResetService{scopes: scopes, roots: roots, wsDir: wsDir, resolve: resolve, pruner: pruner}
}

// SetVectorPurger wires the optional ghost-vector purge that follows an apply.
func (s *ScopedResetService) SetVectorPurger(p domainmap.VectorPurger) { s.purger = p }

// Run removes (apply=true) or previews (apply=false) the layers of the selected root.
// A selector that matches nothing is an error; a registered root without layers is an
// empty report.
func (s *ScopedResetService) Run(ctx context.Context, workspaceID string, sel RootSelector, apply bool) (domainmap.OrphanPruneReport, error) {
	if s == nil || s.scopes == nil || s.roots == nil || s.wsDir == nil || s.resolve == nil || s.pruner == nil {
		return domainmap.OrphanPruneReport{}, ErrOrphanScopeUnavailable
	}
	if err := validateRootSelector(sel); err != nil {
		return domainmap.OrphanPruneReport{}, err
	}
	// Layers are read before roots, like the orphan prune: a concurrent change keeps more.
	scopes, err := s.scopes.GetAll(ctx, workspaceID)
	if err != nil {
		return domainmap.OrphanPruneReport{}, fmt.Errorf("scoped_reset_service: list layers: %w", err)
	}
	roots, err := s.roots.ListRoots(ctx, workspaceID)
	if err != nil {
		return domainmap.OrphanPruneReport{}, fmt.Errorf("scoped_reset_service: list roots: %w", err)
	}
	dir, err := s.wsDir(ctx, workspaceID)
	if err != nil {
		return domainmap.OrphanPruneReport{}, fmt.Errorf("scoped_reset_service: workspace directory: %w", err)
	}
	rootPath, language, err := s.resolveSelector(sel, roots, dir)
	if err != nil {
		return domainmap.OrphanPruneReport{}, err
	}

	keys := make([]string, 0, len(scopes))
	for _, sc := range scopes {
		keys = append(keys, sc.ScopeKey)
	}
	targets := domainmap.ScopeKeysForRoot(keys, s.pathForms(rootPath), language, sel.Mode)
	if len(targets) == 0 {
		return domainmap.OrphanPruneReport{WorkspaceID: workspaceID, Applied: apply}, nil
	}
	report, err := s.pruner.PruneOrphanScopes(ctx, workspaceID, targets, apply)
	if err != nil {
		return domainmap.OrphanPruneReport{}, fmt.Errorf("scoped_reset_service: prune: %w", err)
	}
	return purgeAfterRemoval(ctx, s.purger, workspaceID, report, apply)
}

func validateRootSelector(sel RootSelector) error {
	switch {
	case sel.Root == "" && sel.RootName == "":
		return fmt.Errorf("%w: give root or root_name", ErrRootSelectorInvalid)
	case sel.Root != "" && sel.RootName != "":
		return fmt.Errorf("%w: give root or root_name, not both", ErrRootSelectorInvalid)
	case sel.Mode != "" && sel.Mode != string(domainmap.ExtractModeSyntax) && sel.Mode != string(domainmap.ExtractModeTypeCheck):
		return fmt.Errorf("%w: mode must be %s or %s", ErrRootSelectorInvalid, domainmap.ExtractModeSyntax, domainmap.ExtractModeTypeCheck)
	}
	return nil
}

// resolveSelector returns the root path and the language to narrow to. A name carries its
// registered language unless one is given (like analyze); a raw path must be a registered
// root or the workspace directory, anything else belongs to the orphan prune.
func (s *ScopedResetService) resolveSelector(sel RootSelector, roots []domainmap.DomainRoot, dir string) (path, language string, err error) {
	language = sel.Language
	if sel.RootName != "" {
		for _, r := range roots {
			if r.Name == sel.RootName {
				if language == "" {
					language = r.Language
				}
				return r.Path, language, nil
			}
		}
		return "", "", fmt.Errorf("%w: root_name %q", ErrRootSelectorUnknown, sel.RootName)
	}
	want := s.pathForms(sel.Root)
	registered := make([]string, 0, len(roots)+1)
	for _, r := range roots {
		registered = append(registered, r.Path)
	}
	if dir != "" {
		registered = append(registered, dir)
	}
	for _, p := range registered {
		if domainmap.SameRootPath(want, s.pathForms(p)) {
			return sel.Root, language, nil
		}
	}
	return "", "", fmt.Errorf("%w: root %q is not registered (unregistered roots are removed by the orphan prune)", ErrRootSelectorUnknown, sel.Root)
}

func (s *ScopedResetService) pathForms(path string) []string { return pathFormsOf(s.resolve, path) }

// purgeAfterRemoval purges the ghost vectors a successful apply left behind. A purge
// failure keeps the removal report and wraps ErrVectorPurgeFailed: nothing is rolled back.
func purgeAfterRemoval(ctx context.Context, purger domainmap.VectorPurger, workspaceID string, report domainmap.OrphanPruneReport, apply bool) (domainmap.OrphanPruneReport, error) {
	if !apply || purger == nil || len(report.Layers) == 0 {
		return report, nil
	}
	vectors, err := purger.PurgeGhostVectors(ctx, workspaceID, true)
	report.Vectors = &vectors
	if err != nil {
		return report, fmt.Errorf("%w: %w", domainmap.ErrVectorPurgeFailed, err)
	}
	return report, nil
}
