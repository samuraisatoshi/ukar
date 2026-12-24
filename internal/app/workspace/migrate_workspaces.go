// Package workspace — migrate_workspaces.go
// WorkspaceMigrateService discovers UKAR/UKAR workspace directories under a
// root path and registers them idempotently in the UKAR Postgres database.
// Relationships are detected by directory nesting and linked via WorkspaceDepRepository.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ── Markers ───────────────────────────────────────────────────────────────────

// markerFiles trigger workspace discovery when found in a directory.
var markerFiles = []string{
	filepath.Join("config", "ukar.yaml"),
	filepath.Join("config", "ukar.yaml"),
	".ukar",
}

// langDetectors maps a filename to the primary language it signals.
var langDetectors = []struct {
	file string
	lang string
}{
	{"go.mod", "Go"},
	{"package.json", "TypeScript"},
	{"pyproject.toml", "Python"},
	{"setup.py", "Python"},
	{"pom.xml", "Java"},
	{"build.gradle", "Java"},
	{"Cargo.toml", "Rust"},
	{"*.csproj", "C#"},
}

// idSanitizer replaces characters invalid in a WorkspaceID with underscores.
var idSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// ── Public types ──────────────────────────────────────────────────────────────

// MigrateReport summarises a WalkAndRegister run.
type MigrateReport struct {
	Registered int            `json:"registered"`
	Updated    int            `json:"updated"`
	LinksAdded int            `json:"links_added"`
	Failures   []MigrateError `json:"failures,omitempty"`
	DryRun     bool           `json:"dry_run"`
}

// MigrateError records a single workspace that could not be processed.
type MigrateError struct {
	Directory string `json:"directory"`
	Reason    string `json:"reason"`
}

// MigrateOptions configures a WalkAndRegister run.
type MigrateOptions struct {
	Root   string
	DryRun bool
}

// ── Service ───────────────────────────────────────────────────────────────────

// WorkspaceMigrateService orchestrates workspace discovery and registration.
type WorkspaceMigrateService struct {
	repo    workspace.WorkspaceRepository
	depRepo workspace.WorkspaceDepRepository
}

// NewWorkspaceMigrateService constructs the service.
func NewWorkspaceMigrateService(
	repo workspace.WorkspaceRepository,
	depRepo workspace.WorkspaceDepRepository,
) *WorkspaceMigrateService {
	return &WorkspaceMigrateService{repo: repo, depRepo: depRepo}
}

// WalkAndRegister scans root recursively for workspace markers, registers each
// workspace idempotently, then links orchestrator→component relationships.
func (s *WorkspaceMigrateService) WalkAndRegister(ctx context.Context, opts MigrateOptions) (MigrateReport, error) {
	if opts.Root == "" {
		return MigrateReport{}, errors.New("migrate: root directory is required")
	}
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return MigrateReport{}, fmt.Errorf("migrate: resolve root: %w", err)
	}

	discovered, err := walkDiscovery(root)
	if err != nil {
		return MigrateReport{}, fmt.Errorf("migrate: walk: %w", err)
	}

	report := MigrateReport{DryRun: opts.DryRun}

	// Pass 1: register all discovered workspaces.
	registered := make(map[string]*workspace.Workspace, len(discovered))
	for _, d := range discovered {
		w, action, regErr := s.upsertWorkspace(ctx, d, opts.DryRun)
		if regErr != nil {
			report.Failures = append(report.Failures, MigrateError{Directory: d.Dir, Reason: regErr.Error()})
			continue
		}
		registered[d.Dir] = w
		switch action {
		case "registered":
			report.Registered++
		case "updated":
			report.Updated++
		}
	}

	// Pass 2: link orchestrator→component by directory nesting.
	for childDir, childWS := range registered {
		parentDir := nearestParent(childDir, registered)
		if parentDir == "" {
			continue
		}
		parentWS := registered[parentDir]
		if !opts.DryRun {
			dep := workspace.WorkspaceDep{
				SourceID: parentWS.ID.String(),
				TargetID: childWS.ID.String(),
				DepType:  "orchestrates",
			}
			if linkErr := s.depRepo.SaveDep(ctx, dep); linkErr != nil {
				report.Failures = append(report.Failures, MigrateError{
					Directory: childDir,
					Reason:    fmt.Sprintf("link %s→%s: %s", parentWS.ID, childWS.ID, linkErr),
				})
				continue
			}
			// Persist typed parent reference on the child aggregate.
			childWS.ParentWorkspaceID = parentWS.ID.String()
			if saveErr := s.repo.Save(ctx, childWS); saveErr != nil {
				report.Failures = append(report.Failures, MigrateError{
					Directory: childDir,
					Reason:    fmt.Sprintf("set parent_id on %s: %s", childWS.ID, saveErr),
				})
			}
		}
		report.LinksAdded++
	}

	return report, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

// discoveredWS holds metadata extracted from filesystem discovery.
type discoveredWS struct {
	Dir  string
	ID   string
	Name string
	Lang string
}

// walkDiscovery walks root and returns one entry per workspace directory.
func walkDiscovery(root string) ([]discoveredWS, error) {
	var out []discoveredWS
	seen := make(map[string]bool)

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable dirs
		}
		if !d.IsDir() {
			return nil
		}
		if isSkippedDir(d.Name()) {
			return filepath.SkipDir
		}

		for _, marker := range markerFiles {
			target := filepath.Join(path, marker)
			if _, statErr := os.Stat(target); statErr == nil {
				if !seen[path] {
					seen[path] = true
					out = append(out, extractMetadata(path))
				}
				break
			}
		}
		return nil
	})
	return out, err
}

// isSkippedDir returns true for directories that should never be traversed.
func isSkippedDir(name string) bool {
	switch name {
	case ".git", "node_modules", "vendor", "dist", ".ukar", "__pycache__", ".venv", "venv":
		return true
	}
	return false
}

// extractMetadata derives workspace ID, name, and language from a directory.
func extractMetadata(dir string) discoveredWS {
	base := filepath.Base(dir)
	id := idSanitizer.ReplaceAllString(strings.ToUpper(base), "_")
	if len(id) > 64 {
		id = id[:64]
	}
	name := base
	lang := detectLang(dir)
	return discoveredWS{Dir: dir, ID: id, Name: name, Lang: lang}
}

// detectLang inspects known build/manifest files to guess the primary language.
func detectLang(dir string) string {
	for _, d := range langDetectors {
		if strings.Contains(d.file, "*") {
			// glob match
			pattern := filepath.Join(dir, d.file)
			matches, _ := filepath.Glob(pattern)
			if len(matches) > 0 {
				return d.lang
			}
		} else {
			if _, err := os.Stat(filepath.Join(dir, d.file)); err == nil {
				return d.lang
			}
		}
	}
	return ""
}

// upsertWorkspace registers a discovered workspace, updating it if already present.
// Returns the workspace, the action taken ("registered" | "updated"), and any error.
func (s *WorkspaceMigrateService) upsertWorkspace(ctx context.Context, d discoveredWS, dryRun bool) (*workspace.Workspace, string, error) {
	existing, err := s.repo.FindByDirectory(ctx, d.Dir)
	if err == nil && existing != nil {
		// workspace already registered — update metadata
		techStack := []string{}
		if d.Lang != "" {
			techStack = []string{d.Lang}
		}
		existing.Update(d.Name, "", d.Lang, techStack, "", "")
		if !dryRun {
			if saveErr := s.repo.Save(ctx, existing); saveErr != nil {
				return nil, "", fmt.Errorf("update %q: %w", d.Dir, saveErr)
			}
		}
		return existing, "updated", nil
	}

	// New workspace — check ID collision and derive a unique one if needed.
	wsID := d.ID
	if _, findErr := s.repo.FindByID(ctx, wsID); findErr == nil {
		// ID already taken by a different directory — append suffix
		wsID = wsID + "_" + fmt.Sprintf("%04x", len(d.Dir)%0xffff)
		if len(wsID) > 64 {
			wsID = wsID[:64]
		}
	}

	techStack := []string{}
	if d.Lang != "" {
		techStack = []string{d.Lang}
	}
	w, newErr := workspace.NewWorkspace(wsID, d.Name, d.Dir)
	if newErr != nil {
		return nil, "", fmt.Errorf("construct workspace for %q: %w", d.Dir, newErr)
	}
	w.PrimaryLanguage = d.Lang
	w.TechStack = techStack

	if !dryRun {
		if saveErr := s.repo.Save(ctx, w); saveErr != nil {
			return nil, "", fmt.Errorf("save workspace %q: %w", wsID, saveErr)
		}
	}
	return w, "registered", nil
}

// nearestParent finds the longest directory path in registered that is a strict
// ancestor of childDir. Returns "" if none found.
func nearestParent(childDir string, registered map[string]*workspace.Workspace) string {
	best := ""
	for dir := range registered {
		if dir == childDir {
			continue
		}
		rel, err := filepath.Rel(dir, childDir)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		// dir is an ancestor — pick the longest (most specific) one
		if len(dir) > len(best) {
			best = dir
		}
	}
	return best
}
