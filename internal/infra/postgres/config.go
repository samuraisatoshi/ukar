package postgres

import "os"

// defaultDSN is a local-dev fallback; production supplies UKAR_PG_DSN.
// #nosec G101 -- Local-dev fallback matching internal/installer defaultPgDSN; production uses UKAR_PG_DSN.
const defaultDSN = "postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"

// Config holds Postgres connection settings.
type Config struct {
	DSN string
}

// ConfigFromEnv reads connection settings from the environment. UKAR_PG_DSN
// overrides the local-dev default. Credentials live only in the environment,
// never in source.
func ConfigFromEnv() Config {
	dsn := os.Getenv("UKAR_PG_DSN")
	if dsn == "" {
		dsn = defaultDSN
	}
	return Config{DSN: dsn}
}
