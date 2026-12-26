package workspace

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
)

// WorkspaceService orchestrates workspace use cases.
type WorkspaceService struct {
	repo    workspace.WorkspaceRepository
	depRepo workspace.WorkspaceDepRepository
	// onComponentJoin, when set, is invoked after an orchestrator→component link
	// is added (EP-117 auto-promotion): shared deploy config moves to the
	// orchestrator scope. Best-effort hook wired at the composition root.
	onComponentJoin func(ctx context.Context, orchestrator, component string) error
}

// NewWorkspaceService constructs the application service.
func NewWorkspaceService(repo workspace.WorkspaceRepository, depRepo workspace.WorkspaceDepRepository) *WorkspaceService {
	return &WorkspaceService{repo: repo, depRepo: depRepo}
}

// SetComponentJoinHook registers the EP-117 auto-promotion callback fired when a
// component joins an orchestrator via workspace.Link (depType component/orchestrates).
func (s *WorkspaceService) SetComponentJoinHook(fn func(ctx context.Context, orchestrator, component string) error) {
	s.onComponentJoin = fn
}

// isComponentDep reports whether a dep type encodes an orchestrator→component edge.
func isComponentDep(depType string) bool {
	return depType == "component" || depType == "orchestrates"
}

// Register creates and persists a new workspace. Rejects an id that collides
// case-insensitively with a DIFFERENT existing workspace
// (CD-UKAR-WS-ID-NORMALIZATION): FindByID now matches case-insensitively
// everywhere else in the system, so two stored ids differing only by case
// (e.g. "agent-c" and "Agent-C") would be indistinguishable to every
// lookup/authorization check downstream. Only a byte-for-byte identical id
// (same casing) is left alone — Save is an upsert and bootstrap/installer
// code relies on Register being idempotent when called again with the exact
// id it used before. A different casing of an existing id is a collision,
// not a re-registration, and is rejected above.
func (s *WorkspaceService) Register(ctx context.Context, id, name, dir string) (*workspace.Workspace, error) {
	w, err := workspace.NewWorkspace(id, name, dir)
	if err != nil {
		return nil, err
	}
	existing, ferr := s.repo.FindByID(ctx, id)
	if ferr == nil && existing != nil && existing.ID.String() != id {
		return nil, fmt.Errorf("workspace.Register: id %q collides case-insensitively with existing workspace %q", id, existing.ID.String())
	}
	// EP-GROOMING-DETERMINISM: a workspace that does not exist yet gets card policy v2. A second registration of an
	// existing workspace keeps its stored value, and never sets v2. Any other read error leaves the safe value, v1.
	switch {
	case ferr == nil && existing != nil:
		preserveExistingOnReregister(w, existing)
	case errors.Is(ferr, workspace.ErrNotFound):
		if err := w.SetCardPolicy(workspace.CardPolicyV2); err != nil {
			return nil, fmt.Errorf("workspace.Register: %w", err)
		}
	}
	if err := s.repo.Save(ctx, w); err != nil {
		return nil, fmt.Errorf("workspace.Register: %w", err)
	}
	return w, nil
}

// SetCardPolicy changes the card policy of an existing workspace (EP-GROOMING-DETERMINISM): v1 is the previous
// behavior and v2 is the new behavior. Only the exact values v1 and v2 are allowed. A refused value changes nothing.
func (s *WorkspaceService) SetCardPolicy(ctx context.Context, id string, p workspace.CardPolicy) (*workspace.Workspace, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := w.SetCardPolicy(p); err != nil {
		return nil, fmt.Errorf("workspace.SetCardPolicy: %w", err)
	}
	if err := s.repo.Save(ctx, w); err != nil {
		return nil, fmt.Errorf("workspace.SetCardPolicy: %w", err)
	}
	return w, nil
}

// SetGitRoot sets and validates the workspace's GitRoot (CD-WORKSPACE-GITROOT-FIELD):
// the exact git checkout used by worktree.manage/cardtask.dispatch/envprobe,
// separate from Directory (the broader prefix used for workspace.info
// lookups — may be a parent folder containing sibling checkouts). Validated
// via worktreeinfra.ResolveRepoRoot BEFORE persisting (exists, contained in
// Directory, is its own git toplevel) — a bad value is rejected here, at
// registration time, instead of surfacing later as a corrupted worktree.
// gitRoot="" clears it (falls back to the legacy Directory-as-toplevel rule
// at resolution time).
func (s *WorkspaceService) SetGitRoot(ctx context.Context, id, gitRoot string) (*workspace.Workspace, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if gitRoot != "" {
		if _, verr := validateRepoRoot(gitRoot, w.Directory); verr != nil {
			return nil, fmt.Errorf("workspace.SetGitRoot: %w", verr)
		}
	}
	w.GitRoot = gitRoot
	if err := s.repo.Save(ctx, w); err != nil {
		return nil, fmt.Errorf("workspace.SetGitRoot: %w", err)
	}
	return w, nil
}

// validateRepoRoot keeps the existing worktreeinfra dependency inside service.go
// so sibling files in app/workspace add zero new archtest R3 edges.
func validateRepoRoot(gitRoot, dir string) (string, error) {
	return worktreeinfra.ResolveRepoRoot(gitRoot, dir)
}

// SetVaultRel sets and validates the workspace's VaultRel (CD-WORKSPACE-
// VAULTREL-FIELD): the vault path relative to Directory used by
// rag.vault-reindex — orthogonal to GitRoot, never affects git/worktree
// resolution. Validated before persisting: must not be absolute and must not
// escape Directory via "..". Existence on disk is NOT required at
// registration time (the vault may not exist yet). vaultRel="" clears it
// (falls back to the legacy default "obsidian-vault" at index time).
func (s *WorkspaceService) SetVaultRel(ctx context.Context, id, vaultRel string) (*workspace.Workspace, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if vaultRel != "" {
		if filepath.IsAbs(vaultRel) {
			return nil, fmt.Errorf("workspace.SetVaultRel: vault_rel must be relative to Directory, got absolute path %q", vaultRel)
		}
		if strings.Contains(vaultRel, "..") {
			return nil, fmt.Errorf("workspace.SetVaultRel: vault_rel must not contain \"..\", got %q", vaultRel)
		}
	}
	w.VaultRel = vaultRel
	if err := s.repo.Save(ctx, w); err != nil {
		return nil, fmt.Errorf("workspace.SetVaultRel: %w", err)
	}
	return w, nil
}

// GetInfo returns a workspace by ID or directory. Directory resolution
// matches the longest registered prefix (FindByDirectoryPrefix), not exact
// equality — a cwd inside a workspace's git worktree subdirectory (mandatory
// work mode since 2026-08-28) still resolves to the owning workspace instead
// of 404ing (CD-WORKSPACE-INFO-WORKTREE-PREFIX-MATCH). An exact directory
// match is trivially the longest possible prefix, so existing callers see no
// behavior change. migrate_workspaces.go's discovery flow calls
// FindByDirectory directly and is unaffected — it deliberately needs exact
// equality to detect an already-registered directory during upsert.
func (s *WorkspaceService) GetInfo(ctx context.Context, id, dir string) (*workspace.Workspace, error) {
	if id != "" {
		return s.repo.FindByID(ctx, id)
	}
	if dir != "" {
		w, err := s.repo.FindByDirectoryPrefix(ctx, dir)
		if err != nil {
			return nil, err
		}
		if w == nil {
			return nil, fmt.Errorf("%w: directory %s", workspace.ErrNotFound, dir)
		}
		return w, nil
	}
	return nil, errors.New("id or directory is required")
}

// List returns all workspaces, optionally filtered by status.
func (s *WorkspaceService) List(ctx context.Context, status string) ([]*workspace.Workspace, error) {
	return s.repo.List(ctx, status)
}

// Resolve searches workspaces by keyword (case-insensitive match on id or name).
func (s *WorkspaceService) Resolve(ctx context.Context, q string) ([]*workspace.Workspace, error) {
	if q == "" {
		return nil, errors.New("q is required")
	}
	q = strings.NewReplacer("-", "_", " ", "_").Replace(q)
	return s.repo.Search(ctx, q)
}

// UpdateFields applies partial updates to an existing workspace.
func (s *WorkspaceService) UpdateFields(ctx context.Context, id, name, description, primaryLanguage string, techStack []string, deployTarget workspace.DeployTarget, repoType workspace.RepoType) (*workspace.Workspace, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	w.Update(name, description, primaryLanguage, techStack, deployTarget, repoType)
	if err := s.repo.Save(ctx, w); err != nil {
		return nil, fmt.Errorf("workspace.Update: %w", err)
	}
	return w, nil
}

// Link manages workspace dependency edges.
// action: "add" | "remove" | "list"
func (s *WorkspaceService) Link(ctx context.Context, action, sourceID, targetID, depType, description string) ([]workspace.WorkspaceDep, error) {
	switch action {
	case "add":
		if sourceID == "" || targetID == "" || depType == "" {
			return nil, errors.New("sourceId, targetId, and depType are required for add")
		}
		dep := workspace.WorkspaceDep{SourceID: sourceID, TargetID: targetID, DepType: depType, Description: description}
		if err := s.depRepo.SaveDep(ctx, dep); err != nil {
			return nil, fmt.Errorf("workspace.Link add: %w", err)
		}
		// EP-117: a component joining an orchestrator promotes its shared deploy
		// config to the orchestrator scope. sourceID=orchestrator, targetID=component.
		if isComponentDep(depType) {
			// Convenience auto-set (CD-WORKSPACE-COMPONENT-PARENT-FIELD): only fills
			// ParentWorkspaceID when still empty — changing an already-set parent is
			// an explicit decision made via workspace.register/update, not a side
			// effect of linking.
			if target, err := s.repo.FindByID(ctx, targetID); err == nil && target.ParentWorkspaceID == "" {
				target.SetParent(sourceID)
				if err := s.repo.Save(ctx, target); err != nil {
					return nil, fmt.Errorf("workspace.Link add: set parent on join: %w", err)
				}
			}
			if s.onComponentJoin != nil {
				if err := s.onComponentJoin(ctx, sourceID, targetID); err != nil {
					return nil, fmt.Errorf("workspace.Link add: component-join promotion: %w", err)
				}
			}
		}
		return nil, nil
	case "remove":
		if sourceID == "" || targetID == "" {
			return nil, errors.New("sourceId and targetId are required for remove")
		}
		if err := s.depRepo.DeleteDep(ctx, sourceID, targetID); err != nil {
			return nil, fmt.Errorf("workspace.Link remove: %w", err)
		}
		return nil, nil
	case "list":
		id := sourceID
		if id == "" {
			id = targetID
		}
		if id == "" {
			return nil, errors.New("sourceId or targetId is required for list")
		}
		deps, err := s.depRepo.FindDeps(ctx, id)
		if err != nil {
			return nil, err
		}
		dependents, err := s.depRepo.FindDependents(ctx, id)
		if err != nil {
			return nil, err
		}
		return append(deps, dependents...), nil
	default:
		return nil, fmt.Errorf("unknown link action %q", action)
	}
}

// Rename atomically renames a workspace ID and propagates to all dep FK refs.
func (s *WorkspaceService) Rename(ctx context.Context, oldID, newID string) error {
	if oldID == "" || newID == "" {
		return errors.New("oldId and newId are required")
	}
	// Ensure source exists.
	w, err := s.repo.FindByID(ctx, oldID)
	if err != nil {
		return fmt.Errorf("workspace %q not found", oldID)
	}
	// Ensure target does not exist.
	existing, _ := s.repo.FindByID(ctx, newID)
	if existing != nil {
		return fmt.Errorf("workspace %q already exists", newID)
	}
	// The Postgres repo's Rename implementation handles the atomic ID update.
	renamer, ok := s.repo.(interface {
		Rename(ctx context.Context, oldID, newID string) error
	})
	if !ok {
		return errors.New("repository does not support atomic rename")
	}
	_ = w
	return renamer.Rename(ctx, oldID, newID)
}

// SetEnv sets an env variable on a workspace.
func (s *WorkspaceService) SetEnv(ctx context.Context, id, key, value string) error {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err := w.SetEnv(key, value); err != nil {
		return err
	}
	return s.repo.Save(ctx, w)
}

// UnsetEnv removes an env variable from a workspace.
func (s *WorkspaceService) UnsetEnv(ctx context.Context, id, key string) error {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	w.UnsetEnv(key)
	return s.repo.Save(ctx, w)
}

// GetContext returns the workspace metadata map as context.
func (s *WorkspaceService) GetContext(ctx context.Context, id string) (map[string]interface{}, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return w.Metadata, nil
}

// SetContext replaces the workspace metadata map.
func (s *WorkspaceService) SetContext(ctx context.Context, id string, context map[string]interface{}) error {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	w.Metadata = context
	return s.repo.Save(ctx, w)
}

// UpsertCloudProject adds or updates a cloud project entry on the workspace.
func (s *WorkspaceService) UpsertCloudProject(ctx context.Context, id string, entry workspace.CloudProjectEntry) (*workspace.Workspace, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := w.UpsertCloudProject(entry); err != nil {
		return nil, err
	}
	if err := s.repo.Save(ctx, w); err != nil {
		return nil, err
	}
	return w, nil
}

// RemoveCloudProject removes a cloud project entry from the workspace.
func (s *WorkspaceService) RemoveCloudProject(ctx context.Context, id, projectID, env string) (bool, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return false, err
	}
	removed := w.RemoveCloudProject(projectID, env)
	if removed {
		if err := s.repo.Save(ctx, w); err != nil {
			return false, err
		}
	}
	return removed, nil
}

// AddExternalPath registers an approved external filesystem path on the
// workspace (CD-WORKSPACE-EXTERNAL-PATH-REGISTRY).
func (s *WorkspaceService) AddExternalPath(ctx context.Context, id, path, reason string) (*workspace.Workspace, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := w.AddExternalPath(path, reason); err != nil {
		return nil, err
	}
	if err := s.repo.Save(ctx, w); err != nil {
		return nil, err
	}
	return w, nil
}

// RemoveExternalPath revokes a previously-approved external path from the workspace.
func (s *WorkspaceService) RemoveExternalPath(ctx context.Context, id, path string) (bool, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return false, err
	}
	removed := w.RemoveExternalPath(path)
	if removed {
		if err := s.repo.Save(ctx, w); err != nil {
			return false, err
		}
	}
	return removed, nil
}

// SetActiveEnv sets the active environment on the workspace.
func (s *WorkspaceService) SetActiveEnv(ctx context.Context, id, env string) error {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err := w.SetActiveEnv(env); err != nil {
		return err
	}
	return s.repo.Save(ctx, w)
}

// Archive marks the workspace as archived.
func (s *WorkspaceService) Archive(ctx context.Context, id string) error {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err := w.Archive(); err != nil {
		return err
	}
	return s.repo.Save(ctx, w)
}

// Activate marks the workspace as active.
func (s *WorkspaceService) Activate(ctx context.Context, id string) error {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err := w.Activate(); err != nil {
		return err
	}
	return s.repo.Save(ctx, w)
}

// DependentsError indicates a workspace delete was blocked because it has
// dependents (CD-WORKSPACE-DELETE) — real user work (cards, epics, sprints,
// cardtasks, KB entries, tips, envs, cloud projects, cross-workspace deps,
// side tasks, roadmap items, child workspaces) that would be silently
// orphaned by a hard delete. Retry with force=true to delete anyway.
type DependentsError struct {
	Counts map[string]int
}

func (e *DependentsError) Error() string {
	parts := make([]string, 0, len(e.Counts))
	for k, v := range e.Counts {
		parts = append(parts, fmt.Sprintf("%s=%d", k, v))
	}
	sort.Strings(parts)
	return fmt.Sprintf("workspace has dependents (%s) — use force=true to delete anyway (they will be orphaned, not cascade-deleted), or migrate/archive them first", strings.Join(parts, ", "))
}

// Delete permanently removes a workspace (CD-WORKSPACE-DELETE) — irreversible,
// unlike Archive. Blocked by default when the workspace has dependents; returns
// a *DependentsError listing the non-zero categories. force=true skips the
// check and deletes unconditionally — dependents are NOT cascade-deleted, they
// become orphaned (referencing a workspace_id that no longer exists), except
// the few tables with a real FK (workspace_deps/envs/cloud_projects CASCADE,
// ctx_sessions/kb_cards.target_workspace_id SET NULL). The dependents check
// and the delete itself run atomically in one transaction (repo.DeleteChecked),
// closing the race window between a standalone count and the delete.
func (s *WorkspaceService) Delete(ctx context.Context, id string, force bool) error {
	if _, err := s.repo.FindByID(ctx, id); err != nil {
		return err
	}
	counts, err := s.repo.DeleteChecked(ctx, id, force)
	if err != nil {
		return fmt.Errorf("workspace.Delete: %w", err)
	}
	if len(counts) > 0 {
		return &DependentsError{Counts: counts}
	}
	return nil
}

// SetGitCoords updates workspace_type, Azure DevOps repository coordinates,
// and (optionally) the orchestrator this workspace belongs to.
// parentWorkspaceID, when non-empty, must resolve to an existing workspace of
// type orchestrator and must not equal id itself (CD-WORKSPACE-COMPONENT-PARENT-FIELD).
func (s *WorkspaceService) SetGitCoords(ctx context.Context, id string, wsType workspace.WorkspaceType, adoOrg, adoProject, adoRepoID, parentWorkspaceID string) (*workspace.Workspace, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if wsType != "" {
		if !wsType.Valid() {
			return nil, fmt.Errorf("invalid workspace_type %q: must be standalone, orchestrator, or component", wsType)
		}
		w.WorkspaceType = wsType
	}
	if parentWorkspaceID != "" {
		if parentWorkspaceID == id {
			return nil, workspace.ErrSelfParent
		}
		parent, err := s.repo.FindByID(ctx, parentWorkspaceID)
		if err != nil {
			return nil, fmt.Errorf("parent workspace %q: %w", parentWorkspaceID, err)
		}
		if parent.WorkspaceType != workspace.TypeOrchestrator {
			return nil, workspace.ErrParentNotOrchestrator
		}
		w.SetParent(parentWorkspaceID)
	}
	w.SetADOCoords(adoOrg, adoProject, adoRepoID)
	if err := w.ValidateGitConfig(); err != nil {
		return nil, err
	}
	if err := s.repo.Save(ctx, w); err != nil {
		return nil, fmt.Errorf("workspace.SetGitCoords: %w", err)
	}
	return w, nil
}
