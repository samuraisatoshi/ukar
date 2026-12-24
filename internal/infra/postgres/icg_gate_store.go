package postgres

import (
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ─── Gate ─────────────────────────────────────────────────────────────────────
// CD-ICG-WORKSPACE-ID-MANDATORY: keyed by (workspace_id, env) — two
// workspaces may each have their own gate for an env literally named "dev".

func (s *PgICGStore) GetGate(ctx context.Context, workspaceID, env string) (icg.Gate, error) {
	var g icg.Gate
	err := s.q.QueryRow(ctx, `
		SELECT workspace_id, env, status, blocked_reason, updated_at, next_run_at
		FROM icg_gates WHERE workspace_id = $1 AND env = $2
	`, workspaceID, env).Scan(&g.WorkspaceID, &g.Env, &g.Status, &g.BlockedReason, &g.UpdatedAt, &g.NextRunAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return icg.Gate{WorkspaceID: workspaceID, Env: env, Status: icg.GateOpen}, nil
	}
	return g, err
}

func (s *PgICGStore) UpsertGate(ctx context.Context, g icg.Gate) error {
	_, err := s.q.Exec(ctx, `
		INSERT INTO icg_gates (workspace_id, env, status, blocked_reason, updated_at, next_run_at)
		VALUES ($1, $2, $3, $4, now(), $5)
		ON CONFLICT (workspace_id, env) DO UPDATE SET
			status         = EXCLUDED.status,
			blocked_reason = EXCLUDED.blocked_reason,
			updated_at     = now(),
			next_run_at    = EXCLUDED.next_run_at
	`, g.WorkspaceID, g.Env, string(g.Status), g.BlockedReason, g.NextRunAt)
	return err
}

func (s *PgICGStore) ListGates(ctx context.Context, workspaceID string) ([]icg.Gate, error) {
	rows, err := s.q.Query(ctx, `
		SELECT workspace_id, env, status, blocked_reason, updated_at, next_run_at
		FROM icg_gates WHERE workspace_id = $1 ORDER BY env
	`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []icg.Gate
	for rows.Next() {
		var g icg.Gate
		if err := rows.Scan(&g.WorkspaceID, &g.Env, &g.Status, &g.BlockedReason, &g.UpdatedAt, &g.NextRunAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// ─── SessionMarker ────────────────────────────────────────────────────────────
// Keyed by (session_id, workspace_id, env).

func (s *PgICGStore) GetSessionMarker(ctx context.Context, workspaceID, sessionID, env string) (icg.SessionMarker, bool, error) {
	var m icg.SessionMarker
	err := s.q.QueryRow(ctx, `
		SELECT session_id, workspace_id, env, checks, override, override_reason, expires_at
		FROM icg_session_markers WHERE session_id = $1 AND workspace_id = $2 AND env = $3
	`, sessionID, workspaceID, env).Scan(&m.SessionID, &m.WorkspaceID, &m.Env, &m.Checks, &m.Override, &m.OverrideReason, &m.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return icg.SessionMarker{}, false, nil
	}
	if err != nil {
		return icg.SessionMarker{}, false, err
	}
	return m, true, nil
}

func (s *PgICGStore) UpsertSessionMarker(ctx context.Context, m icg.SessionMarker) error {
	checks := m.Checks
	if checks == nil {
		checks = []string{}
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO icg_session_markers (session_id, workspace_id, env, checks, override, override_reason, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (session_id, workspace_id, env) DO UPDATE SET
			checks          = EXCLUDED.checks,
			override        = EXCLUDED.override,
			override_reason = EXCLUDED.override_reason,
			expires_at      = EXCLUDED.expires_at
	`, m.SessionID, m.WorkspaceID, m.Env, checks, m.Override, m.OverrideReason, m.ExpiresAt)
	return err
}

// ─── ComplianceRun ────────────────────────────────────────────────────────────
// Keyed by (workspace_id, env, id) — id is already globally unique (uuid-ish),
// workspace_id is carried for scoped listing.

func (s *PgICGStore) InsertComplianceRun(ctx context.Context, r icg.ComplianceRun) error {
	var entityID *string
	if r.EntityID != "" {
		entityID = &r.EntityID
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO icg_compliance_runs (id, workspace_id, env, policy_id, entity_id, status, detail)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, r.ID, r.WorkspaceID, r.Env, r.PolicyID, entityID, r.Status, r.Detail)
	return err
}

func (s *PgICGStore) ListComplianceRuns(ctx context.Context, workspaceID, env string, limit int) ([]icg.ComplianceRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.q.Query(ctx, `
		SELECT id, workspace_id, env, policy_id, COALESCE(entity_id,''), status, detail, created_at
		FROM icg_compliance_runs WHERE workspace_id = $1 AND env = $2
		ORDER BY created_at DESC LIMIT $3
	`, workspaceID, env, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []icg.ComplianceRun
	for rows.Next() {
		var r icg.ComplianceRun
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.Env, &r.PolicyID, &r.EntityID, &r.Status, &r.Detail, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ─── Env→Workspace mapping ────────────────────────────────────────────────────
// Keyed by (workspace_id, env) since CD-ICG-WORKSPACE-ID-MANDATORY — two
// workspaces may each independently link an env literally named "dev".

func (s *PgICGStore) SetEnvWorkspace(ctx context.Context, workspaceID, env string) error {
	_, err := s.q.Exec(ctx, `
		INSERT INTO icg_env_workspace (workspace_id, env)
		VALUES ($1, $2)
		ON CONFLICT (workspace_id, env) DO NOTHING
	`, workspaceID, env)
	return err
}

func (s *PgICGStore) GetEnvWorkspace(ctx context.Context, workspaceID, env string) (bool, error) {
	var exists bool
	err := s.q.QueryRow(ctx, `
		SELECT true FROM icg_env_workspace WHERE workspace_id = $1 AND env = $2
	`, workspaceID, env).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return exists, err
}

func (s *PgICGStore) ListEnvWorkspaces(ctx context.Context) ([]icg.EnvWorkspace, error) {
	rows, err := s.q.Query(ctx, `SELECT env, workspace_id FROM icg_env_workspace ORDER BY workspace_id, env`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []icg.EnvWorkspace
	for rows.Next() {
		var ew icg.EnvWorkspace
		if err := rows.Scan(&ew.Env, &ew.WorkspaceID); err != nil {
			return nil, err
		}
		out = append(out, ew)
	}
	return out, rows.Err()
}
