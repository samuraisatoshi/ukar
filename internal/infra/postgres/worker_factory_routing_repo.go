package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	domain "github.com/samuraisatoshi/ukar/internal/domain/workerfactory"
)

// PgWorkerFactoryRoutingRepo persists per-workspace factory routing preferences.
type PgWorkerFactoryRoutingRepo struct {
	pool *pgxpool.Pool
}

// NewPgWorkerFactoryRoutingRepo builds a Postgres-backed RoutingRepository.
func NewPgWorkerFactoryRoutingRepo(pool *pgxpool.Pool) *PgWorkerFactoryRoutingRepo {
	return &PgWorkerFactoryRoutingRepo{pool: pool}
}

var _ domain.RoutingRepository = (*PgWorkerFactoryRoutingRepo)(nil)

func (r *PgWorkerFactoryRoutingRepo) Get(ctx context.Context, workspaceID string) (domain.RoutingConfig, error) {
	ws := strings.TrimSpace(workspaceID)
	def := domain.RoutingConfig{
		WorkspaceID:    ws,
		DefaultFactory: domain.FactoryNative,
		RoleBindings:   map[string]string{},
	}
	if ws == "" {
		return def, fmt.Errorf("workerfactory: workspace_id is required")
	}
	var (
		defFac, revFac, prefAuth string
		rawBindings              []byte
	)
	err := r.pool.QueryRow(ctx, `
		SELECT default_factory, reviewer_factory, preferred_auth, role_bindings
		FROM worker_factory_routing
		WHERE lower(workspace_id) = lower($1)
	`, ws).Scan(&defFac, &revFac, &prefAuth, &rawBindings)
	if errors.Is(err, pgx.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return def, fmt.Errorf("workerfactory routing get: %w", err)
	}
	if defFac != "" {
		def.DefaultFactory = domain.FactoryID(defFac)
	}
	def.ReviewerFactory = domain.FactoryID(revFac)
	def.PreferredAuth = domain.AuthMode(prefAuth)
	if len(rawBindings) > 0 {
		if err := json.Unmarshal(rawBindings, &def.RoleBindings); err != nil {
			return def, fmt.Errorf("workerfactory routing decode role_bindings: %w", err)
		}
	}
	if def.RoleBindings == nil {
		def.RoleBindings = map[string]string{}
	}
	return def, nil
}

func (r *PgWorkerFactoryRoutingRepo) Save(ctx context.Context, cfg domain.RoutingConfig) error {
	ws := strings.ToLower(strings.TrimSpace(cfg.WorkspaceID))
	if ws == "" {
		return fmt.Errorf("workerfactory: workspace_id is required")
	}
	if cfg.DefaultFactory == "" {
		cfg.DefaultFactory = domain.FactoryNative
	}
	if cfg.RoleBindings == nil {
		cfg.RoleBindings = map[string]string{}
	}
	raw, err := json.Marshal(cfg.RoleBindings)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO worker_factory_routing (workspace_id, default_factory, reviewer_factory, preferred_auth, role_bindings, updated_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6)
		ON CONFLICT (workspace_id) DO UPDATE SET
			default_factory = EXCLUDED.default_factory,
			reviewer_factory = EXCLUDED.reviewer_factory,
			preferred_auth = EXCLUDED.preferred_auth,
			role_bindings = EXCLUDED.role_bindings,
			updated_at = EXCLUDED.updated_at
	`, ws, string(cfg.DefaultFactory), string(cfg.ReviewerFactory), string(cfg.PreferredAuth), string(raw), time.Now().UTC())
	if err != nil {
		return fmt.Errorf("workerfactory routing save: %w", err)
	}
	return nil
}
