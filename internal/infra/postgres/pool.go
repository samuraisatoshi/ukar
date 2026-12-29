// Package postgres provides the Postgres/pgvector infrastructure for ukar-core:
// a pgx connection pool and a golang-migrate runner. pgx is pure Go, so the
// CGO_ENABLED=0 single-binary build is preserved.
package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/remotedb"
)

// BuildPoolConfig validates cfg, normalizes remote TLS/search_path defaults, applies
// MaxConns caps, and enables SimpleProtocol for transaction poolers (Supavisor :6543, Neon pooler).
func BuildPoolConfig(cfg Config) (*pgxpool.Config, remotedb.PoolerMode, error) {
	dc := cfg.ToDomain()
	if err := remotedb.ValidateConfig(dc); err != nil {
		return nil, "", fmt.Errorf("postgres: invalid config: %s", remotedb.RedactCredentials(err.Error(), cfg.DSN, cfg.DirectDSN, cfg.IndexDSN, cfg.IndexDirectDSN))
	}
	parsed, err := remotedb.ParseDSN(cfg.DSN)
	if err != nil {
		return nil, "", fmt.Errorf("postgres: parse dsn: %s", remotedb.RedactCredentials(err.Error(), cfg.DSN))
	}
	normDSN, err := remotedb.NormalizeRuntimeDSN(cfg.DSN, cfg.SearchPath)
	if err != nil {
		return nil, "", fmt.Errorf("postgres: normalize dsn: %s", remotedb.RedactCredentials(err.Error(), cfg.DSN))
	}
	poolCfg, err := pgxpool.ParseConfig(normDSN)
	if err != nil {
		return nil, "", fmt.Errorf("postgres: parse pool config: %s", remotedb.RedactCredentials(err.Error(), cfg.DSN, normDSN))
	}
	maxConns := cfg.MaxConns
	if maxConns <= 0 && !parsed.IsLoopback {
		maxConns = remotedb.DefaultRemoteMaxConns
	}
	if maxConns > 0 {
		poolCfg.MaxConns = maxConns
	}
	pm := remotedb.InferPoolerMode(parsed, cfg.PoolerMode)
	if pm == remotedb.PoolerTransaction {
		poolCfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	}
	return poolCfg, pm, nil
}

// NewPool opens a pgx connection pool and verifies connectivity with Ping.
func NewPool(ctx context.Context, cfg Config) (*pgxpool.Pool, error) {
	poolCfg, _, err := BuildPoolConfig(cfg)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: new pool: %s", remotedb.RedactCredentials(err.Error(), cfg.DSN, cfg.DirectDSN))
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping: %s", remotedb.RedactCredentials(err.Error(), cfg.DSN, cfg.DirectDSN))
	}
	return pool, nil
}

// ExtensionStatus reports whether required PostgreSQL extensions are installed and in which schema.
type ExtensionStatus struct {
	VectorSchema string `json:"vector_schema,omitempty"`
	PgTrgmSchema string `json:"pg_trgm_schema,omitempty"`
	VectorOK     bool   `json:"vector_ok"`
	PgTrgmOK     bool   `json:"pg_trgm_ok"`
}

// Ready reports whether both vector and pg_trgm extensions are available.
func (s ExtensionStatus) Ready() bool { return s.VectorOK && s.PgTrgmOK }

// Missing returns the list of missing required extension names.
func (s ExtensionStatus) Missing() []string {
	var out []string
	if !s.VectorOK {
		out = append(out, "vector")
	}
	if !s.PgTrgmOK {
		out = append(out, "pg_trgm")
	}
	return out
}

// PreflightExtensions checks vector and pg_trgm availability across public, extensions, or any schema.
func PreflightExtensions(ctx context.Context, pool *pgxpool.Pool) (ExtensionStatus, error) {
	var st ExtensionStatus
	rows, err := pool.Query(ctx, `
		SELECT e.extname, n.nspname
		FROM pg_extension e
		JOIN pg_namespace n ON n.oid = e.extnamespace
		WHERE e.extname IN ('vector', 'pg_trgm')`)
	if err != nil {
		return st, fmt.Errorf("postgres: extension preflight: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, schema string
		if err := rows.Scan(&name, &schema); err != nil {
			return st, err
		}
		switch strings.ToLower(name) {
		case "vector":
			st.VectorOK = true
			st.VectorSchema = schema
		case "pg_trgm":
			st.PgTrgmOK = true
			st.PgTrgmSchema = schema
		}
	}
	return st, rows.Err()
}
