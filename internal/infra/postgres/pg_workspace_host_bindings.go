package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"gopkg.in/yaml.v3"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// HostBinding maps one logical workspace ID to machine-local filesystem paths.
// No credentials are stored here.
type HostBinding struct {
	WorkspaceID   string                       `yaml:"workspace_id" json:"workspace_id"`
	HostID        string                       `yaml:"host_id,omitempty" json:"host_id,omitempty"`
	Directory     string                       `yaml:"directory" json:"directory"`
	GitRoot       string                       `yaml:"git_root,omitempty" json:"git_root,omitempty"`
	VaultRel      string                       `yaml:"vault_rel,omitempty" json:"vault_rel,omitempty"`
	ExternalPaths []workspace.ExternalPathEntry `yaml:"external_paths,omitempty" json:"external_paths,omitempty"`
	UpdatedAt     time.Time                    `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
}

type localBindingsFile struct {
	HostID   string                 `yaml:"host_id,omitempty"`
	Bindings map[string]HostBinding `yaml:"bindings"`
}

// ResolveHostID returns the logical machine identifier used to scope local path bindings.
// Precedence: UKAR_HOST_ID env var -> lowercased OS hostname -> "local".
func ResolveHostID() string {
	if id := strings.TrimSpace(os.Getenv("UKAR_HOST_ID")); id != "" {
		return strings.ToLower(id)
	}
	if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
		return strings.ToLower(strings.TrimSpace(h))
	}
	return "local"
}

// DefaultLocalBindingsPath returns ~/.ukar/local-bindings.yaml.
func DefaultLocalBindingsPath() string {
	if p := strings.TrimSpace(os.Getenv("UKAR_LOCAL_BINDINGS_PATH")); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".ukar", "local-bindings.yaml")
	}
	return filepath.Join(home, ".ukar", "local-bindings.yaml")
}

// LoadLocalBindings reads machine-local path overrides from YAML. Missing files return an empty map.
func LoadLocalBindings(path string) (map[string]HostBinding, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultLocalBindingsPath()
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]HostBinding{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("local bindings read %s: %w", path, err)
	}
	var lf localBindingsFile
	if err := yaml.Unmarshal(raw, &lf); err != nil {
		return nil, fmt.Errorf("local bindings parse %s: %w", path, err)
	}
	out := make(map[string]HostBinding, len(lf.Bindings))
	for k, v := range lf.Bindings {
		wsID := strings.TrimSpace(v.WorkspaceID)
		if wsID == "" {
			wsID = strings.TrimSpace(k)
		}
		v.WorkspaceID = wsID
		if strings.TrimSpace(v.HostID) == "" {
			v.HostID = lf.HostID
		}
		out[strings.ToLower(wsID)] = v
	}
	return out, nil
}

// SaveLocalBinding atomically saves one workspace path binding to path (mode 0644, secret-free).
func SaveLocalBinding(path string, b HostBinding) error {
	if strings.TrimSpace(path) == "" {
		path = DefaultLocalBindingsPath()
	}
	if strings.TrimSpace(b.WorkspaceID) == "" || strings.TrimSpace(b.Directory) == "" {
		return errors.New("host binding requires workspace_id and directory")
	}
	existing, err := LoadLocalBindings(path)
	if err != nil {
		return err
	}
	if strings.TrimSpace(b.HostID) == "" {
		b.HostID = ResolveHostID()
	}
	b.UpdatedAt = time.Now().UTC()
	existing[strings.ToLower(b.WorkspaceID)] = b

	lf := localBindingsFile{
		HostID:   ResolveHostID(),
		Bindings: make(map[string]HostBinding, len(existing)),
	}
	for _, v := range existing {
		lf.Bindings[v.WorkspaceID] = v
	}
	encoded, err := yaml.Marshal(lf)
	if err != nil {
		return fmt.Errorf("local bindings marshal: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("local bindings mkdir: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o644); err != nil {
		return fmt.Errorf("local bindings write tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("local bindings rename: %w", err)
	}
	return nil
}

func applyBindingToWorkspace(w *workspace.Workspace, b HostBinding) {
	if strings.TrimSpace(b.Directory) != "" {
		w.Directory = b.Directory
	}
	if strings.TrimSpace(b.GitRoot) != "" {
		w.GitRoot = b.GitRoot
	}
	if strings.TrimSpace(b.VaultRel) != "" {
		w.VaultRel = b.VaultRel
	}
	if len(b.ExternalPaths) > 0 {
		w.ExternalPaths = append([]workspace.ExternalPathEntry(nil), b.ExternalPaths...)
	}
}

func isUndefinedTableErr(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42P01"
}

// UpsertHostBinding persists a host-local path mapping without mutating the shared workspaces row.
func (r *PgWorkspaceRepo) UpsertHostBinding(ctx context.Context, b HostBinding) error {
	if strings.TrimSpace(b.WorkspaceID) == "" || strings.TrimSpace(b.Directory) == "" {
		return errors.New("pg_workspace_repo.UpsertHostBinding: workspace_id and directory are required")
	}
	hostID := strings.ToLower(strings.TrimSpace(b.HostID))
	if hostID == "" {
		hostID = ResolveHostID()
	}
	extJSON, err := json.Marshal(b.ExternalPaths)
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.UpsertHostBinding: marshal external_paths: %w", err)
	}
	if len(extJSON) == 0 || string(extJSON) == "null" {
		extJSON = []byte("[]")
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO workspace_host_bindings
			(workspace_id, host_id, directory, git_root, vault_rel, external_paths, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (workspace_id, host_id) DO UPDATE SET
			directory      = EXCLUDED.directory,
			git_root       = EXCLUDED.git_root,
			vault_rel      = EXCLUDED.vault_rel,
			external_paths = EXCLUDED.external_paths,
			updated_at     = now()`,
		b.WorkspaceID, hostID, b.Directory, nullStr(b.GitRoot), nullStr(b.VaultRel), extJSON,
	)
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.UpsertHostBinding: %w", err)
	}
	return nil
}

// FindHostBinding returns the DB host binding for (workspaceID, hostID), or nil when absent.
func (r *PgWorkspaceRepo) FindHostBinding(ctx context.Context, workspaceID, hostID string) (*HostBinding, error) {
	if r.pool == nil {
		return nil, nil
	}
	hid := strings.ToLower(strings.TrimSpace(hostID))
	if hid == "" {
		hid = ResolveHostID()
	}
	var b HostBinding
	var gitRoot, vaultRel string
	var extRaw []byte
	err := r.pool.QueryRow(ctx, `
		SELECT workspace_id, host_id, directory, COALESCE(git_root,''), COALESCE(vault_rel,''),
		       COALESCE(external_paths,'[]'::jsonb), updated_at
		FROM workspace_host_bindings
		WHERE lower(workspace_id)=lower($1) AND lower(host_id)=$2`,
		workspaceID, hid,
	).Scan(&b.WorkspaceID, &b.HostID, &b.Directory, &gitRoot, &vaultRel, &extRaw, &b.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) || isUndefinedTableErr(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.FindHostBinding: %w", err)
	}
	b.GitRoot = gitRoot
	b.VaultRel = vaultRel
	_ = json.Unmarshal(extRaw, &b.ExternalPaths)
	return &b, nil
}

// ListHostBindings returns all DB host bindings recorded for workspaceID.
func (r *PgWorkspaceRepo) ListHostBindings(ctx context.Context, workspaceID string) ([]HostBinding, error) {
	if r.pool == nil {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT workspace_id, host_id, directory, COALESCE(git_root,''), COALESCE(vault_rel,''),
		       COALESCE(external_paths,'[]'::jsonb), updated_at
		FROM workspace_host_bindings
		WHERE lower(workspace_id)=lower($1)
		ORDER BY host_id`, workspaceID)
	if isUndefinedTableErr(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.ListHostBindings: %w", err)
	}
	defer rows.Close()
	var out []HostBinding
	for rows.Next() {
		var b HostBinding
		var extRaw []byte
		if err := rows.Scan(&b.WorkspaceID, &b.HostID, &b.Directory, &b.GitRoot, &b.VaultRel, &extRaw, &b.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(extRaw, &b.ExternalPaths)
		out = append(out, b)
	}
	return out, rows.Err()
}

// applyHostBinding overlays local YAML binding first, then DB workspace_host_bindings for this host.
func (r *PgWorkspaceRepo) applyHostBinding(ctx context.Context, w *workspace.Workspace) {
	if w == nil {
		return
	}
	if dbBind, err := r.FindHostBinding(ctx, w.ID.String(), ResolveHostID()); err == nil && dbBind != nil {
		applyBindingToWorkspace(w, *dbBind)
	}
	if localMap, err := LoadLocalBindings(DefaultLocalBindingsPath()); err == nil {
		if lb, ok := localMap[strings.ToLower(w.ID.String())]; ok {
			applyBindingToWorkspace(w, lb)
		}
	}
}

func pathMatchesPrefix(absPath, dir string) bool {
	if dir == "" {
		return false
	}
	if runtime.GOOS != "linux" {
		return strings.HasPrefix(strings.ToLower(absPath), strings.ToLower(dir))
	}
	return strings.HasPrefix(absPath, dir)
}

func (r *PgWorkspaceRepo) findByHostBindingPrefix(ctx context.Context, absPath, likeOp string) (*workspace.Workspace, error) {
	// 1. Check local YAML overlay first (zero network RTT).
	if localMap, err := LoadLocalBindings(DefaultLocalBindingsPath()); err == nil && len(localMap) > 0 {
		var best *HostBinding
		for _, b := range localMap {
			bCopy := b
			if pathMatchesPrefix(absPath, bCopy.Directory) && (best == nil || len(bCopy.Directory) > len(best.Directory)) {
				best = &bCopy
			}
		}
		if best != nil {
			w, ferr := r.FindByID(ctx, best.WorkspaceID)
			if ferr == nil && w != nil && w.Status != workspace.StatusArchived {
				return w, nil
			}
		}
	}

	// 2. Check DB workspace_host_bindings for the current host_id.
	if r.pool == nil {
		return nil, nil
	}
	q := `SELECT ` + wsSelectCols + `
	      FROM workspaces w
	      JOIN workspace_host_bindings b ON lower(b.workspace_id) = lower(w.id)
	      WHERE lower(b.host_id) = $2 AND $1 ` + likeOp + ` b.directory || '%' AND w.status != 'archived'
	      ORDER BY length(b.directory) DESC
	      LIMIT 1`
	w, err := r.scanWorkspace(r.pool.QueryRow(ctx, q, absPath, ResolveHostID()))
	if errors.Is(err, pgx.ErrNoRows) || isUndefinedTableErr(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.findByHostBindingPrefix: %w", err)
	}
	if err := r.loadSubresources(ctx, w); err != nil {
		return nil, err
	}
	return w, nil
}
