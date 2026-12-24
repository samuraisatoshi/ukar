package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

var _ agentregistry.AgentProfileRepo = (*PgAgentProfileRepo)(nil)

// PgAgentProfileRepo implements AgentProfileRepo using pgx.
type PgAgentProfileRepo struct{ pool *pgxpool.Pool }

// NewPgAgentProfileRepo returns a PgAgentProfileRepo backed by pool.
func NewPgAgentProfileRepo(pool *pgxpool.Pool) *PgAgentProfileRepo {
	return &PgAgentProfileRepo{pool: pool}
}

// Save upserts an AgentProfile. The built_in flag is never overwritten on conflict.
func (r *PgAgentProfileRepo) Save(ctx context.Context, p agentregistry.AgentProfile) error {
	const q = `
INSERT INTO agent_profiles
    (id, display_name, role, system_prompt, model_primary, model_fallbacks,
     capabilities, allowed_tools, status, built_in, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
ON CONFLICT (id) DO UPDATE SET
    display_name    = EXCLUDED.display_name,
    role            = EXCLUDED.role,
    system_prompt   = EXCLUDED.system_prompt,
    model_primary   = EXCLUDED.model_primary,
    model_fallbacks = EXCLUDED.model_fallbacks,
    capabilities    = EXCLUDED.capabilities,
    allowed_tools   = EXCLUDED.allowed_tools,
    status          = EXCLUDED.status,
    updated_at      = EXCLUDED.updated_at
WHERE agent_profiles.built_in = false`

	// Coalesce nil slices to empty arrays: the array columns are NOT NULL, and
	// pgx encodes a nil []string as SQL NULL (the column default never applies to
	// an explicit INSERT value) — which violated the constraint and 500'd every
	// HTTP agent.register, whose handler leaves ModelFallbacks unset (CD-758).
	fallbacks := p.ModelFallbacks
	if fallbacks == nil {
		fallbacks = []string{}
	}
	capabilities := p.Capabilities
	if capabilities == nil {
		capabilities = []string{}
	}
	allowedTools := p.AllowedTools
	if allowedTools == nil {
		allowedTools = []string{}
	}

	_, err := r.pool.Exec(ctx, q,
		string(p.ID),
		p.DisplayName,
		string(p.Role),
		p.SystemPrompt,
		p.ModelPrimary,
		fallbacks,
		capabilities,
		allowedTools,
		string(p.Status),
		p.BuiltIn,
		p.CreatedAt,
		p.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("agentprofile: save %q: %w", p.ID, err)
	}
	return nil
}

// SaveConditional upserts p, guarding the update branch with a CAS check on
// updated_at. When no row exists yet, the plain INSERT succeeds regardless of
// expectedUpdatedAt (the ON CONFLICT WHERE clause only gates the UPDATE
// branch). When a row exists and its updated_at no longer matches
// expectedUpdatedAt — another write already changed it — the UPDATE branch
// is skipped and RowsAffected is 0, reported back as (false, nil) rather than
// an error (CD-AGENTREGISTRY-UPDATE-FOLLOWUPS).
func (r *PgAgentProfileRepo) SaveConditional(ctx context.Context, p agentregistry.AgentProfile, expectedUpdatedAt time.Time) (bool, error) {
	const q = `
INSERT INTO agent_profiles
    (id, display_name, role, system_prompt, model_primary, model_fallbacks,
     capabilities, allowed_tools, status, built_in, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
ON CONFLICT (id) DO UPDATE SET
    display_name    = EXCLUDED.display_name,
    role            = EXCLUDED.role,
    system_prompt   = EXCLUDED.system_prompt,
    model_primary   = EXCLUDED.model_primary,
    model_fallbacks = EXCLUDED.model_fallbacks,
    capabilities    = EXCLUDED.capabilities,
    allowed_tools   = EXCLUDED.allowed_tools,
    status          = EXCLUDED.status,
    updated_at      = EXCLUDED.updated_at
WHERE agent_profiles.built_in = false AND agent_profiles.updated_at = $13`

	fallbacks := p.ModelFallbacks
	if fallbacks == nil {
		fallbacks = []string{}
	}
	capabilities := p.Capabilities
	if capabilities == nil {
		capabilities = []string{}
	}
	allowedTools := p.AllowedTools
	if allowedTools == nil {
		allowedTools = []string{}
	}

	tag, err := r.pool.Exec(ctx, q,
		string(p.ID),
		p.DisplayName,
		string(p.Role),
		p.SystemPrompt,
		p.ModelPrimary,
		fallbacks,
		capabilities,
		allowedTools,
		string(p.Status),
		p.BuiltIn,
		p.CreatedAt,
		p.UpdatedAt,
		expectedUpdatedAt,
	)
	if err != nil {
		return false, fmt.Errorf("agentprofile: save conditional %q: %w", p.ID, err)
	}
	return tag.RowsAffected() > 0, nil
}

// FindByID returns a profile by its ID.
func (r *PgAgentProfileRepo) FindByID(ctx context.Context, id agentregistry.AgentProfileID) (agentregistry.AgentProfile, error) {
	const q = `
SELECT id, display_name, role, system_prompt, model_primary, model_fallbacks,
       capabilities, allowed_tools, status, built_in, created_at, updated_at
FROM agent_profiles WHERE id = $1`

	row := r.pool.QueryRow(ctx, q, string(id))
	p, err := scanProfile(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentregistry.AgentProfile{}, agentregistry.ErrProfileNotFound
	}
	return p, err
}

// FindByCapability returns all profiles whose capabilities array contains capability.
func (r *PgAgentProfileRepo) FindByCapability(ctx context.Context, capability string) ([]agentregistry.AgentProfile, error) {
	const q = `
SELECT id, display_name, role, system_prompt, model_primary, model_fallbacks,
       capabilities, allowed_tools, status, built_in, created_at, updated_at
FROM agent_profiles WHERE capabilities @> ARRAY[$1::text]`

	rows, err := r.pool.Query(ctx, q, capability)
	if err != nil {
		return nil, fmt.Errorf("agentprofile: find by capability %q: %w", capability, err)
	}
	return collectProfiles(rows)
}

// FindByStatus returns all profiles with the given status.
func (r *PgAgentProfileRepo) FindByStatus(ctx context.Context, s agentregistry.AgentStatus) ([]agentregistry.AgentProfile, error) {
	const q = `
SELECT id, display_name, role, system_prompt, model_primary, model_fallbacks,
       capabilities, allowed_tools, status, built_in, created_at, updated_at
FROM agent_profiles WHERE status = $1`

	rows, err := r.pool.Query(ctx, q, string(s))
	if err != nil {
		return nil, fmt.Errorf("agentprofile: find by status %q: %w", s, err)
	}
	return collectProfiles(rows)
}

// FindAll returns all profiles.
func (r *PgAgentProfileRepo) FindAll(ctx context.Context) ([]agentregistry.AgentProfile, error) {
	const q = `
SELECT id, display_name, role, system_prompt, model_primary, model_fallbacks,
       capabilities, allowed_tools, status, built_in, created_at, updated_at
FROM agent_profiles ORDER BY id`

	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("agentprofile: find all: %w", err)
	}
	return collectProfiles(rows)
}

// Delete removes a profile by ID.
func (r *PgAgentProfileRepo) Delete(ctx context.Context, id agentregistry.AgentProfileID) error {
	const q = `DELETE FROM agent_profiles WHERE id = $1`
	tag, err := r.pool.Exec(ctx, q, string(id))
	if err != nil {
		return fmt.Errorf("agentprofile: delete %q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return agentregistry.ErrProfileNotFound
	}
	return nil
}

// Exists reports whether a profile with the given ID exists.
func (r *PgAgentProfileRepo) Exists(ctx context.Context, id agentregistry.AgentProfileID) (bool, error) {
	const q = `SELECT 1 FROM agent_profiles WHERE id = $1`
	var n int
	err := r.pool.QueryRow(ctx, q, string(id)).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("agentprofile: exists %q: %w", id, err)
	}
	return true, nil
}

// ── helpers ──────────────────────────────────────────────────────────────────

type scannable interface {
	Scan(dest ...any) error
}

func scanProfile(row scannable) (agentregistry.AgentProfile, error) {
	var (
		p         agentregistry.AgentProfile
		id, role  string
		status    string
		createdAt time.Time
		updatedAt time.Time
	)
	err := row.Scan(
		&id,
		&p.DisplayName,
		&role,
		&p.SystemPrompt,
		&p.ModelPrimary,
		&p.ModelFallbacks,
		&p.Capabilities,
		&p.AllowedTools,
		&status,
		&p.BuiltIn,
		&createdAt,
		&updatedAt,
	)
	if err != nil {
		return agentregistry.AgentProfile{}, err
	}
	p.ID = agentregistry.AgentProfileID(id)
	p.Role = agentregistry.AgentRole(role)
	p.Status = agentregistry.AgentStatus(status)
	p.CreatedAt = createdAt
	p.UpdatedAt = updatedAt
	return p, nil
}

func collectProfiles(rows pgx.Rows) ([]agentregistry.AgentProfile, error) {
	defer rows.Close()
	var out []agentregistry.AgentProfile
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, fmt.Errorf("agentprofile: scan row: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
