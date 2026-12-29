package postgres

import (
	"os"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/remotedb"
)

// defaultDSN is a local-dev fallback; production supplies UKAR_PG_DSN.
// #nosec G101 -- Local-dev fallback matching internal/installer defaultPgDSN; production uses UKAR_PG_DSN.
const defaultDSN = "postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"

// Config holds Postgres connection settings for local, remote unified, and optional Split DB topologies.
type Config struct {
	DSN            string
	DirectDSN      string
	IndexDSN       string
	IndexDirectDSN string
	Provider       remotedb.ProviderID
	PoolerMode     remotedb.PoolerMode
	MaxConns       int32
	SearchPath     string
	HostID         string
}

// ConfigFromEnv reads connection settings from the environment. UKAR_PG_DSN
// overrides the local-dev default. Credentials live only in the environment,
// never in source or declarative YAML files.
func ConfigFromEnv() Config {
	dsn := strings.TrimSpace(os.Getenv("UKAR_PG_DSN"))
	if dsn == "" {
		dsn = defaultDSN
	}
	var maxConns int32
	if raw := strings.TrimSpace(os.Getenv("UKAR_PG_MAX_CONNS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			maxConns = int32(n)
		}
	}
	return Config{
		DSN:            dsn,
		DirectDSN:      strings.TrimSpace(os.Getenv("UKAR_PG_DIRECT_DSN")),
		IndexDSN:       strings.TrimSpace(os.Getenv("UKAR_INDEX_PG_DSN")),
		IndexDirectDSN: strings.TrimSpace(os.Getenv("UKAR_INDEX_PG_DIRECT_DSN")),
		Provider:       remotedb.ProviderID(strings.ToLower(strings.TrimSpace(os.Getenv("UKAR_PG_PROVIDER")))),
		PoolerMode:     remotedb.PoolerMode(strings.ToLower(strings.TrimSpace(os.Getenv("UKAR_PG_POOLER_MODE")))),
		MaxConns:       maxConns,
		SearchPath:     strings.TrimSpace(os.Getenv("UKAR_PG_SEARCH_PATH")),
		HostID:         strings.TrimSpace(os.Getenv("UKAR_HOST_ID")),
	}
}

// ToDomain converts Config into the pure remotedb.Config representation.
func (c Config) ToDomain() remotedb.Config {
	return remotedb.Config{
		Provider:       c.Provider,
		DSN:            c.DSN,
		DirectDSN:      c.DirectDSN,
		IndexDSN:       c.IndexDSN,
		IndexDirectDSN: c.IndexDirectDSN,
		PoolerMode:     c.PoolerMode,
		MaxConns:       c.MaxConns,
		SearchPath:     c.SearchPath,
		HostID:         c.HostID,
	}
}

// EffectiveMode classifies this config into local, remote_unified, or remote_split.
func (c Config) EffectiveMode() remotedb.DBMode {
	return remotedb.EffectiveMode(c.ToDomain())
}

// IsRemote reports whether the primary control-plane DSN targets a non-loopback host.
func (c Config) IsRemote() bool {
	p, err := remotedb.ParseDSN(c.DSN)
	return err == nil && !p.IsLoopback
}

// IsSplitDB reports whether a separate index-plane DSN is configured.
func (c Config) IsSplitDB() bool {
	return strings.TrimSpace(c.IndexDSN) != ""
}

// MigrationDSN returns the migration-safe DSN, refusing transaction poolers without DirectDSN.
func (c Config) MigrationDSN() (string, error) {
	return remotedb.MigrationDSN(c.ToDomain())
}

// IndexPoolConfig returns the Config used to open and migrate the local index pool in Split DB mode.
func (c Config) IndexPoolConfig() Config {
	return Config{
		DSN:        c.IndexDSN,
		DirectDSN:  c.IndexDirectDSN,
		Provider:   remotedb.ProviderCustom,
		SearchPath: c.SearchPath,
		HostID:     c.HostID,
	}
}
