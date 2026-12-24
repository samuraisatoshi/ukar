//go:build integration

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres/pgtest"
	"github.com/samuraisatoshi/ukar/internal/installer"
)

const binPendingVersion = 4

func binBuild(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "ukar-migrate")
	build := exec.Command("go", "build", "-mod=mod", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ukar-migrate: %v\n%s", err, out)
	}
	return bin
}

func binRun(t *testing.T, bin, dsn string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "UKAR_PG_DSN="+dsn)
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		code = 0
	case errors.As(err, &exitErr):
		code = exitErr.ExitCode()
	default:
		t.Fatalf("run %s %v: %v", bin, args, err)
	}
	return code, out.String(), errBuf.String()
}

func binStatus(t *testing.T, bin, dsn string) installer.MigrationState {
	t.Helper()
	code, stdout, stderr := binRun(t, bin, dsn, "status")
	if code != 0 || stderr != "" {
		t.Fatalf("status exit = %d, stderr = %q, want 0 and empty (state was readable)", code, stderr)
	}
	state, err := installer.ParseMigrationStatus(stdout)
	if err != nil {
		t.Fatalf("installer cannot parse %q: %v", stdout, err)
	}
	return state
}

func binAssertUnchanged(t *testing.T, dsn, before string) {
	t.Helper()
	if after := pgtest.Snapshot(t, dsn); after != before {
		t.Fatalf("the command changed the database\n--- before ---\n%s--- after ---\n%s", before, after)
	}
}

func TestUkarMigrateBinary_StatusIsReadOnlyAndUpApplies(t *testing.T) {
	dsn := pgtest.StartPgvector(t)
	bin := binBuild(t)
	latest := int64(pgtest.LatestUpVersion(t, "../../internal/infra/postgres/migrations"))

	for name, args := range map[string][]string{"no argument": nil, "unknown argument": {"migrate"}, "status with extra": {"status", "x"}} {
		t.Run(name+" is a usage error that applies nothing", func(t *testing.T) {
			before := pgtest.Snapshot(t, dsn)

			code, stdout, stderr := binRun(t, bin, dsn, args...)

			if code != 2 || stdout != "" || !strings.Contains(stderr, "usage: ukar-migrate <up|status>") {
				t.Fatalf("exit = %d, stdout = %q, stderr = %q, want 2, empty, usage", code, stdout, stderr)
			}
			binAssertUnchanged(t, dsn, before)
		})
	}

	t.Run("status on a fresh database creates nothing", func(t *testing.T) {
		before := pgtest.Snapshot(t, dsn)

		state := binStatus(t, bin, dsn)

		if state.Applied || state.Dirty || state.Latest != latest || state.Health() != installer.MigrationBehind {
			t.Fatalf("state = %+v, want nothing applied, clean, latest=%d, behind", state, latest)
		}
		binAssertUnchanged(t, dsn, before)
	})

	t.Run("status with migrations pending changes nothing", func(t *testing.T) {
		if err := postgres.RunMigrationsToVersion(dsn, binPendingVersion); err != nil {
			t.Fatalf("RunMigrationsToVersion: %v", err)
		}
		before := pgtest.Snapshot(t, dsn)

		state := binStatus(t, bin, dsn)

		if state.Version != binPendingVersion || state.Latest != latest || state.Health() != installer.MigrationBehind {
			t.Fatalf("state = %+v, want version=%d behind latest=%d", state, binPendingVersion, latest)
		}
		binAssertUnchanged(t, dsn, before)
	})

	t.Run("up applies the pending migrations", func(t *testing.T) {
		before := pgtest.Snapshot(t, dsn)

		code, stdout, stderr := binRun(t, bin, dsn, "up")

		if code != 0 || !strings.Contains(stdout, "migrations applied") {
			t.Fatalf("up exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		if pgtest.Snapshot(t, dsn) == before {
			t.Fatal("up left the schema unchanged although migrations were pending")
		}
		state := binStatus(t, bin, dsn)
		if state.Version != latest || state.Health() != installer.MigrationHealthy {
			t.Fatalf("state after up = %+v, want version=%d healthy", state, latest)
		}
	})

	t.Run("version 0 clean (the released wedge) is unknown and left alone", func(t *testing.T) {
		pgtest.Exec(t, dsn, `UPDATE schema_migrations SET version = 0, dirty = false`)
		before := pgtest.Snapshot(t, dsn)

		state := binStatus(t, bin, dsn)

		if !state.Applied || state.Version != 0 || state.Dirty || state.Known || state.Health() != installer.MigrationVersionUnknown {
			t.Fatalf("state = %+v, want applied version=0 clean known=false -> version unknown", state)
		}
		binAssertUnchanged(t, dsn, before)
	})

	t.Run("dirty flag is reported and left alone", func(t *testing.T) {
		pgtest.Exec(t, dsn, `UPDATE schema_migrations SET version = 57, dirty = true`)
		before := pgtest.Snapshot(t, dsn)

		state := binStatus(t, bin, dsn)

		if !state.Dirty || state.Version != 57 || state.Health() != installer.MigrationDirty {
			t.Fatalf("state = %+v, want version=57 dirty", state)
		}
		binAssertUnchanged(t, dsn, before)
	})

	t.Run("status on an unreachable database fails with exit 1", func(t *testing.T) {
		code, stdout, stderr := binRun(t, bin, "postgres://ukar:pw@127.0.0.1:1/ukar?sslmode=disable&connect_timeout=2", "status")

		if code != 1 || stdout != "" || !strings.Contains(stderr, "status") {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q, want 1, empty, a status error", code, stdout, stderr)
		}
	})
}
