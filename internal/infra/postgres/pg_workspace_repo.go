package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// Compile-time assertions.
var _ workspace.WorkspaceRepository = (*PgWorkspaceRepo)(nil)
var _ workspace.WorkspaceDepRepository = (*PgWorkspaceRepo)(nil)

// PgWorkspaceRepo implements WorkspaceRepository and WorkspaceDepRepository.
// All SQL is fully parameterised (OWASP A1).
type PgWorkspaceRepo struct {
	pool *pgxpool.Pool
}

// NewPgWorkspaceRepo returns a workspace repo backed by pool.
func NewPgWorkspaceRepo(pool *pgxpool.Pool) *PgWorkspaceRepo {
	return &PgWorkspaceRepo{pool: pool}
}

// ── WorkspaceRepository ───────────────────────────────────────────────────────

const wsSelectCols = `id, name, directory, description, status,
	primary_language, tech_stack, deploy_target, repo_type, metadata,
	contracts_authority, active_env, token_balance_usd, created_at, updated_at,
	COALESCE(parent_id, ''), COALESCE(workspace_type, 'standalone'),
	COALESCE(ado_org, ''), COALESCE(ado_project, ''), COALESCE(ado_repo_id, ''),
	COALESCE(git_root, ''), COALESCE(vault_rel, '')`

// FindByID returns a workspace by its ID or an error if not found. The match
// is case-insensitive (CD-UKAR-WS-ID-NORMALIZATION): stored workspace IDs are
// historically mixed-case (most are upper, a few like "agent-c" are lower),
// so an identity arriving with different casing — a roster alias, a stale
// UKAR_WORKSPACE_ID env var — must still resolve to the same row. Safe
// because no two stored workspace IDs differ solely by case (verified live;
// lower(id) is a unique key in practice).
func (r *PgWorkspaceRepo) FindByID(ctx context.Context, id string) (*workspace.Workspace, error) {
	q := `SELECT ` + wsSelectCols + ` FROM workspaces WHERE lower(id)=lower($1)`
	w, err := r.scanWorkspace(r.pool.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", workspace.ErrNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.FindByID: %w", err)
	}
	if err := r.loadSubresources(ctx, w); err != nil {
		return nil, err
	}
	return w, nil
}

// ResolveCanonicalID returns the stored canonical casing for a workspace id,
// matched case-insensitively (CD-UKAR-WS-ID-NORMALIZATION), without the
// subresource loads FindByID does — this is the cheap, hot-path lookup used
// by the per-request workspace-header canonicalization middleware and by
// HTTP handlers resolving a raw caller-supplied id. ok=false on no match.
func (r *PgWorkspaceRepo) ResolveCanonicalID(ctx context.Context, id string) (string, bool) {
	var canonical string
	err := r.pool.QueryRow(ctx, `SELECT id FROM workspaces WHERE lower(id)=lower($1)`, id).Scan(&canonical)
	if err != nil {
		return "", false
	}
	return canonical, true
}

// AgentAlias returns the workspace's configured canonical agent alias, or "" when
// unset (EP-120). Callers fall back to the workspace id, which is itself a stable
// identity. A cheap PK read used off the roster announce path. The match is
// case-insensitive (CD-UKAR-WS-ID-NORMALIZATION / CD-WS-CASING-DATA-RECONCILE):
// the roster's internal id form is always uppercase (agentregistry.NormalizeWorkspace),
// independent of the real stored casing in workspaces.id — an exact-match lookup
// here would silently return "" for every workspace whose canonical id isn't
// already uppercase (e.g. "agent-c").
func (r *PgWorkspaceRepo) AgentAlias(ctx context.Context, id string) (string, error) {
	var alias string
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(agent_alias, '') FROM workspaces WHERE lower(id)=lower($1)`, id).Scan(&alias)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("pg_workspace_repo.AgentAlias: %w", err)
	}
	return alias, nil
}

// FindByDirectory returns a workspace by its directory path.
func (r *PgWorkspaceRepo) FindByDirectory(ctx context.Context, dir string) (*workspace.Workspace, error) {
	q := `SELECT ` + wsSelectCols + ` FROM workspaces WHERE directory=$1`
	w, err := r.scanWorkspace(r.pool.QueryRow(ctx, q, dir))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: directory %s", workspace.ErrNotFound, dir)
	}
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.FindByDirectory: %w", err)
	}
	if err := r.loadSubresources(ctx, w); err != nil {
		return nil, err
	}
	return w, nil
}

// List returns all workspaces, optionally filtered by status (empty = all).
func (r *PgWorkspaceRepo) List(ctx context.Context, status string) ([]*workspace.Workspace, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if status != "" {
		rows, err = r.pool.Query(ctx,
			`SELECT `+wsSelectCols+` FROM workspaces WHERE status=$1 ORDER BY id`, status)
	} else {
		rows, err = r.pool.Query(ctx,
			`SELECT `+wsSelectCols+` FROM workspaces ORDER BY id`)
	}
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.List: %w", err)
	}
	defer rows.Close()

	var out []*workspace.Workspace
	for rows.Next() {
		w, err := r.scanWorkspace(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_workspace_repo.List scan: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.List rows: %w", err)
	}
	for _, w := range out {
		if err := r.loadSubresources(ctx, w); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Search returns workspaces whose id or name contains q (case-insensitive), up to 20 results.
func (r *PgWorkspaceRepo) Search(ctx context.Context, q string) ([]*workspace.Workspace, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+wsSelectCols+` FROM workspaces
		 WHERE id ILIKE '%' || $1 || '%'
		    OR name ILIKE '%' || $1 || '%'
		    OR upper($1) = (
		         SELECT string_agg(left(upper(w), 1), '')
		         FROM unnest(string_to_array(id, '_')) AS t(w)
		       )
		 ORDER BY
		   CASE WHEN id = upper($1) THEN 0
		        WHEN name ILIKE $1   THEN 1
		        WHEN id ILIKE $1||'%' THEN 2
		        ELSE 3
		   END, id
		 LIMIT 20`, q)

	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.Search: %w", err)
	}
	defer rows.Close()
	var out []*workspace.Workspace
	for rows.Next() {
		w, err := r.scanWorkspace(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_workspace_repo.Search scan: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.Search rows: %w", err)
	}
	return out, nil
}

// Save upserts a workspace and its sub-resources (envs, cloud projects) in a transaction.
func (r *PgWorkspaceRepo) Save(ctx context.Context, w *workspace.Workspace) error {
	techJSON, err := json.Marshal(w.TechStack)
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.Save: marshal tech_stack: %w", err)
	}
	metaJSON, err := json.Marshal(w.Metadata)
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.Save: marshal metadata: %w", err)
	}
	authJSON, err := json.Marshal(w.ContractsAuth)
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.Save: marshal contracts_authority: %w", err)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.Save: begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	const upsertWS = `
INSERT INTO workspaces
    (id, name, directory, description, status, primary_language, tech_stack,
     deploy_target, repo_type, metadata, contracts_authority, active_env,
     token_balance_usd, created_at, updated_at, parent_id,
     workspace_type, ado_org, ado_project, ado_repo_id, git_root, vault_rel)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)
ON CONFLICT (id) DO UPDATE SET
    name=EXCLUDED.name, directory=EXCLUDED.directory, description=EXCLUDED.description,
    status=EXCLUDED.status, primary_language=EXCLUDED.primary_language,
    tech_stack=EXCLUDED.tech_stack, deploy_target=EXCLUDED.deploy_target,
    repo_type=EXCLUDED.repo_type, metadata=EXCLUDED.metadata,
    contracts_authority=EXCLUDED.contracts_authority, active_env=EXCLUDED.active_env,
    token_balance_usd=EXCLUDED.token_balance_usd, updated_at=EXCLUDED.updated_at,
    parent_id=EXCLUDED.parent_id,
    workspace_type=EXCLUDED.workspace_type, ado_org=EXCLUDED.ado_org,
    ado_project=EXCLUDED.ado_project, ado_repo_id=EXCLUDED.ado_repo_id,
    git_root=EXCLUDED.git_root, vault_rel=EXCLUDED.vault_rel`

	if _, err := tx.Exec(ctx, upsertWS,
		w.ID.String(), w.Name, w.Directory, nullStr(w.Description), string(w.Status),
		nullStr(w.PrimaryLanguage), techJSON, nullStr(string(w.DeployTarget)),
		nullStr(string(w.RepoType)), metaJSON, authJSON, nullStr(w.ActiveEnv),
		w.TokenBalanceUSD, w.CreatedAt, w.UpdatedAt, nullStr(w.ParentWorkspaceID),
		string(w.WorkspaceType), nullStr(w.ADOOrg), nullStr(w.ADOProject), nullStr(w.ADORepoID),
		nullStr(w.GitRoot), nullStr(w.VaultRel),
	); err != nil {

		return fmt.Errorf("pg_workspace_repo.Save: upsert: %w", err)
	}

	// Sync envs: delete all then re-insert.

	if _, err := tx.Exec(ctx, `DELETE FROM workspace_envs WHERE workspace_id=$1`, w.ID.String()); err != nil {
		return fmt.Errorf("pg_workspace_repo.Save: delete envs: %w", err)
	}
	for k, v := range w.Envs {
		if _, err := tx.Exec(ctx,
			`INSERT INTO workspace_envs (workspace_id, key, value) VALUES ($1,$2,$3)
			 ON CONFLICT (workspace_id, key) DO UPDATE SET value=EXCLUDED.value`,
			w.ID.String(), k, v,
		); err != nil {
			return fmt.Errorf("pg_workspace_repo.Save: upsert env %q: %w", k, err)
		}
	}

	// Sync cloud projects: delete all then re-insert.
	if _, err := tx.Exec(ctx, `DELETE FROM workspace_cloud_projects WHERE workspace_id=$1`, w.ID.String()); err != nil {
		return fmt.Errorf("pg_workspace_repo.Save: delete cloud projects: %w", err)
	}
	for _, cp := range w.CloudProjects {
		if _, err := tx.Exec(ctx,
			`INSERT INTO workspace_cloud_projects (workspace_id, project_id, provider, env, is_default)
			 VALUES ($1,$2,$3,$4,$5)
			 ON CONFLICT (workspace_id, project_id, env) DO UPDATE SET
			     provider=EXCLUDED.provider, is_default=EXCLUDED.is_default`,
			w.ID.String(), cp.ID, string(cp.Provider), cp.Env, cp.IsDefault,
		); err != nil {
			return fmt.Errorf("pg_workspace_repo.Save: upsert cloud project %q: %w", cp.ID, err)
		}
	}

	if err := syncExternalPaths(ctx, tx, w.ID.String(), w.ExternalPaths); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// Delete removes a workspace by ID (cascades to deps/envs/cloud projects via FK).
// Callers that need the dependents-block/force semantics (CD-WORKSPACE-DELETE)
// should use DeleteChecked instead — this method performs no safety check.
func (r *PgWorkspaceRepo) Delete(ctx context.Context, id string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM workspaces WHERE id=$1`, id); err != nil {
		return fmt.Errorf("pg_workspace_repo.Delete: %w", err)
	}
	return nil
}

// Rename atomically updates the workspace ID and all dependency FK references in a single transaction.
func (r *PgWorkspaceRepo) Rename(ctx context.Context, oldID, newID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.Rename: begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Update FKs in deps and parent references (they reference workspaces.id).
	if _, err := tx.Exec(ctx, `UPDATE workspace_deps SET source_id=$1 WHERE source_id=$2`, newID, oldID); err != nil {
		return fmt.Errorf("pg_workspace_repo.Rename: update dep source: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE workspace_deps SET target_id=$1 WHERE target_id=$2`, newID, oldID); err != nil {
		return fmt.Errorf("pg_workspace_repo.Rename: update dep target: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE workspaces SET parent_id=$1 WHERE parent_id=$2`, newID, oldID); err != nil {
		return fmt.Errorf("pg_workspace_repo.Rename: update parent_id refs: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE workspaces SET id=$1, updated_at=$2 WHERE id=$3`, newID, time.Now().UTC(), oldID); err != nil {
		return fmt.Errorf("pg_workspace_repo.Rename: update id: %w", err)
	}
	return tx.Commit(ctx)
}

// ── WorkspaceDepRepository ────────────────────────────────────────────────────

// FindDeps returns all outgoing dependencies for the given source workspace.
func (r *PgWorkspaceRepo) FindDeps(ctx context.Context, sourceID string) ([]workspace.WorkspaceDep, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, source_id, target_id, dep_type, COALESCE(description,'') FROM workspace_deps WHERE source_id=$1`,
		sourceID)
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.FindDeps: %w", err)
	}
	defer rows.Close()
	return scanDeps(rows)
}

// FindDependents returns all incoming dependencies for the given target workspace.
func (r *PgWorkspaceRepo) FindDependents(ctx context.Context, targetID string) ([]workspace.WorkspaceDep, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, source_id, target_id, dep_type, COALESCE(description,'') FROM workspace_deps WHERE target_id=$1`,
		targetID)
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.FindDependents: %w", err)
	}
	defer rows.Close()
	return scanDeps(rows)
}

// SaveDep upserts a workspace dependency.
func (r *PgWorkspaceRepo) SaveDep(ctx context.Context, dep workspace.WorkspaceDep) error {
	const q = `
INSERT INTO workspace_deps (source_id, target_id, dep_type, description)
VALUES ($1,$2,$3,$4)
ON CONFLICT (source_id, target_id) DO UPDATE SET
    dep_type=EXCLUDED.dep_type, description=EXCLUDED.description`
	if _, err := r.pool.Exec(ctx, q, dep.SourceID, dep.TargetID, dep.DepType, nullStr(dep.Description)); err != nil {
		return fmt.Errorf("pg_workspace_repo.SaveDep: %w", err)
	}
	return nil
}

// DeleteDep removes a dependency by (sourceID, targetID).
func (r *PgWorkspaceRepo) DeleteDep(ctx context.Context, sourceID, targetID string) error {
	if _, err := r.pool.Exec(ctx,
		`DELETE FROM workspace_deps WHERE source_id=$1 AND target_id=$2`, sourceID, targetID,
	); err != nil {
		return fmt.Errorf("pg_workspace_repo.DeleteDep: %w", err)
	}
	return nil
}

// FindGroupMembers is implemented in pg_workspace_repo_group.go (kept in a
// separate file to stay within the 550-LOC/file limit — SOLID+DDD).

// ── Helpers ───────────────────────────────────────────────────────────────────

func (r *PgWorkspaceRepo) scanWorkspace(row rowScanner) (*workspace.Workspace, error) {
	var (
		w            workspace.Workspace
		desc         *string
		primaryLang  *string
		techJSON     []byte
		deployTarget *string
		repoType     *string
		metaJSON     []byte
		authJSON     []byte
		activeEnv    *string
		idStr        string
		statusStr    string
		wsTypeStr    string
		adoOrg       string
		adoProject   string
		adoRepoID    string
	)
	if err := row.Scan(
		&idStr, &w.Name, &w.Directory, &desc, &statusStr,
		&primaryLang, &techJSON, &deployTarget, &repoType, &metaJSON,
		&authJSON, &activeEnv, &w.TokenBalanceUSD, &w.CreatedAt, &w.UpdatedAt,
		&w.ParentWorkspaceID, &wsTypeStr, &adoOrg, &adoProject, &adoRepoID,
		&w.GitRoot, &w.VaultRel,
	); err != nil {

		return nil, err
	}

	wid, err := workspace.NewWorkspaceID(idStr)
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo: invalid stored id %q: %w", idStr, err)
	}
	w.ID = wid
	w.Status = workspace.WorkspaceStatus(statusStr)
	if desc != nil {
		w.Description = *desc
	}
	if primaryLang != nil {
		w.PrimaryLanguage = *primaryLang
	}
	if deployTarget != nil {
		w.DeployTarget = workspace.DeployTarget(*deployTarget)
	}
	if repoType != nil {
		w.RepoType = workspace.RepoType(*repoType)
	}
	if activeEnv != nil {
		w.ActiveEnv = *activeEnv
	}
	if err := json.Unmarshal(techJSON, &w.TechStack); err != nil {
		w.TechStack = []string{}
	}
	if err := json.Unmarshal(metaJSON, &w.Metadata); err != nil {
		w.Metadata = make(map[string]interface{})
	}
	var auth []string
	if err := json.Unmarshal(authJSON, &auth); err != nil {
		auth = []string{}
	}
	w.ContractsAuth = auth
	w.Envs = make(map[string]string)
	w.CloudProjects = []workspace.CloudProjectEntry{}
	w.WorkspaceType = workspace.WorkspaceType(wsTypeStr)
	w.ADOOrg = adoOrg
	w.ADOProject = adoProject
	w.ADORepoID = adoRepoID
	return &w, nil

}

func (r *PgWorkspaceRepo) loadSubresources(ctx context.Context, w *workspace.Workspace) error {
	// Load envs.
	rows, err := r.pool.Query(ctx,
		`SELECT key, value FROM workspace_envs WHERE workspace_id=$1`, w.ID.String())
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.loadEnvs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return err
		}
		w.Envs[k] = v
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// Load cloud projects.
	cpRows, err := r.pool.Query(ctx,
		`SELECT project_id, provider, env, is_default FROM workspace_cloud_projects WHERE workspace_id=$1`,
		w.ID.String())
	if err != nil {
		return fmt.Errorf("pg_workspace_repo.loadCloudProjects: %w", err)
	}
	defer cpRows.Close()
	for cpRows.Next() {
		var cp workspace.CloudProjectEntry
		var prov string
		if err := cpRows.Scan(&cp.ID, &prov, &cp.Env, &cp.IsDefault); err != nil {
			return err
		}
		cp.Provider = workspace.CloudProvider(prov)
		w.CloudProjects = append(w.CloudProjects, cp)
	}
	if err := cpRows.Err(); err != nil {
		return err
	}

	if err := r.loadExternalPaths(ctx, w); err != nil { return err }
	r.applyHostBinding(ctx, w)
	return nil
}

func scanDeps(rows pgx.Rows) ([]workspace.WorkspaceDep, error) {
	var out []workspace.WorkspaceDep
	for rows.Next() {
		var d workspace.WorkspaceDep
		if err := rows.Scan(&d.ID, &d.SourceID, &d.TargetID, &d.DepType, &d.Description); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// FindByDirectoryPrefix returns the workspace whose Directory is the longest
// prefix of absPath. Returns nil, nil when no workspace owns the path.
// Archived workspaces are excluded: an archived duplicate with a deeper
// registered Directory must never silently outrank an active ancestor
// (CD-WORKSPACE-RESOLVER-ARCHIVED-FIX) — callers that need to resolve to an
// archived workspace anyway (e.g. to reactivate it) should use List/FindByID.
func (r *PgWorkspaceRepo) FindByDirectoryPrefix(ctx context.Context, absPath string) (*workspace.Workspace, error) {
	// CD-UKAR-WS-ID-NORMALIZATION: macOS (APFS) and Windows filesystems are
	// case-insensitive by default, so a session's actual cwd casing can differ
	// from the Directory value stored at registration time (e.g. "agent-C" on
	// disk vs "agent-c" as typed into a terminal) and still be the SAME
	// directory. A case-sensitive prefix match then misses the real owner and
	// falls through to a less-specific ancestor workspace. Linux filesystems
	// ARE case-sensitive, so this must stay exact there, or two genuinely
	// different directories differing only by case would wrongly collapse.
	likeOp := "LIKE"
	if runtime.GOOS != "linux" {
		likeOp = "ILIKE"
	}
	if bound, berr := r.findByHostBindingPrefix(ctx, absPath, likeOp); berr == nil && bound != nil {
		return bound, nil
	}
	q := `SELECT ` + wsSelectCols + `
	      FROM workspaces
	      WHERE $1 ` + likeOp + ` directory || '%' AND status != 'archived'
	      ORDER BY length(directory) DESC
	      LIMIT 1`

	w, err := r.scanWorkspace(r.pool.QueryRow(ctx, q, absPath))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pg_workspace_repo.FindByDirectoryPrefix: %w", err)
	}
	if err := r.loadSubresources(ctx, w); err != nil {
		return nil, err
	}
	return w, nil
}

// nullStr maps an empty string to a SQL NULL pointer.
func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
