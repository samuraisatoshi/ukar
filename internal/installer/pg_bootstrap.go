package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// bootstrapDatabase runs the ordered flow against a running server: pgvector probe, role, database, extension, migrations.
// Nothing is created before the probe passes, so a server without pgvector is left untouched.
func bootstrapDatabase(cfg Config, r Runner, p pgPlatform, t PgTarget) ([]string, error) {
	if err := probeServerPgvector(r, t, p); err != nil {
		return nil, err
	}
	notes := []string{i18n.T(i18n.KeyPgvectorOKNote)}

	if err := ensureRole(r, t); err != nil {
		return notes, err
	}
	if err := ensureDatabase(r, t); err != nil {
		return notes, err
	}
	notes = append(notes, i18n.T(i18n.KeyRoleDbOKNote))

	if err := enablePgvector(r, t, p); err != nil {
		return notes, err
	}
	msg, err := runMigrationsWithDSN(cfg, r, t.appDSN())
	if err != nil {
		return notes, err
	}
	return append(notes, msg), nil
}

// ensureRole creates the ukar role or, on a re-run, resets its password; old installers left it without one.
func ensureRole(r Runner, t PgTarget) error {
	attrs := fmt.Sprintf("%s WITH SUPERUSER LOGIN PASSWORD '%s'", pgAppRole, pgAppPassword)
	sql := fmt.Sprintf("DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '%s') THEN CREATE ROLE %s; ELSE ALTER ROLE %s; END IF; END $$",
		pgAppRole, attrs, attrs)
	if _, err := t.psqlAdmin(r, "postgres", sql); err != nil {
		return fmt.Errorf(i18n.T(i18n.KeyCreateRoleErrTemplate), errors.New(redactPasswords(err.Error())))
	}
	return nil
}

// ensureDatabase creates the ukar database owned by the ukar role unless it already exists (checked in the catalog, not by error text).
func ensureDatabase(r Runner, t PgTarget) error {
	out, err := t.psqlAdmin(r, "postgres", fmt.Sprintf("SELECT 1 FROM pg_database WHERE datname = '%s'", pgAppDatabase))
	if err != nil {
		return fmt.Errorf(i18n.T(i18n.KeyCreateDbErrTemplate), err)
	}
	if strings.TrimSpace(out) == "1" {
		return nil
	}
	if _, err := t.psqlAdmin(r, "postgres", fmt.Sprintf("CREATE DATABASE %s OWNER %s", pgAppDatabase, pgAppRole)); err != nil {
		return fmt.Errorf(i18n.T(i18n.KeyCreateDbErrTemplate), err)
	}
	return nil
}

// RunMigrations executes bin/ukar-migrate up against the canonical local DSN.
func RunMigrations(cfg Config, r Runner) (string, error) {
	return runMigrationsWithDSN(cfg, r, defaultPgDSN)
}

func runMigrationsWithDSN(cfg Config, r Runner, dsn string) (string, error) {
	bin := filepath.Join(cfg.UKARDir, "bin", migrateBinaryName())
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf(i18n.T(i18n.KeyMigrateBinMissingTemplate), migrateBinaryName())
	}
	restore := scopedEnv(map[string]string{"UKAR_PG_DSN": dsn})
	defer restore()
	if out, err := r.Run(bin, "up"); err != nil {
		return out, fmt.Errorf(i18n.T(i18n.KeyMigrationsErrTemplate), err)
	}
	return i18n.T(i18n.KeyMigrationsApplied), nil
}
