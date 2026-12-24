//go:build integration

package installer

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	plainPostgresImage  = "postgres:16"
	pgvectorImage       = "pgvector/pgvector:pg16"
	integrationAdminPwd = "postgres"
)

// startServer runs one throwaway server whose superuser is postgres (so the ukar role does not exist yet)
// and returns a target aimed at its mapped port. A missing container runtime or psql fails the test.
func startServer(t *testing.T, image string) PgTarget {
	t.Helper()
	t.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	if _, err := exec.LookPath("psql"); err != nil {
		t.Fatalf("integration tests drive the real psql client, which is not on PATH: %v", err)
	}
	ctx := context.Background()
	ctr, err := tcpostgres.Run(ctx, image,
		tcpostgres.WithDatabase("postgres"), tcpostgres.WithUsername("postgres"), tcpostgres.WithPassword(integrationAdminPwd),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second)),
	)
	if err != nil {
		t.Fatalf("cannot start %s (a container runtime is required; this test does not skip): %v", image, err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(context.Background()) })
	host, err := ctr.Host(ctx)
	if err != nil {
		t.Fatalf("container host: %v", err)
	}
	port, err := ctr.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatalf("mapped port: %v", err)
	}
	return PgTarget{Host: host, Port: port.Port(), AdminUser: "postgres", AdminPassword: integrationAdminPwd}
}

// installTreeWithRealMigrate builds the real ukar-migrate into <dir>/bin, as the package would ship it.
func installTreeWithRealMigrate(t *testing.T) Config {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin", migrateBinaryName())
	if err := os.MkdirAll(filepath.Dir(bin), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	build := exec.Command("go", "build", "-mod=mod", "-o", bin, "../../cmd/ukar-migrate")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ukar-migrate: %v\n%s", err, out)
	}
	return Config{UKARDir: dir}
}

func adminValue(t *testing.T, target PgTarget, sql string) string {
	t.Helper()
	out, err := target.psqlAdmin(ExecRunner{}, "postgres", sql)
	if err != nil {
		t.Fatalf("admin query %q: %v", sql, err)
	}
	return strings.TrimSpace(out)
}

func TestIntegration_PlainPostgresFailsTheProbeAndNothingIsCreated(t *testing.T) {
	target := startServer(t, plainPostgresImage)
	cfg := installTreeWithRealMigrate(t)

	_, err := bootstrapDatabase(cfg, ExecRunner{}, pgPlatform{OS: OSLinux, PM: PkgApt}, target)

	missing, ok := asPgvectorMissing(err)
	if !ok {
		t.Fatalf("err = %v, want the pgvector-missing error from a server without the extension", err)
	}
	for _, want := range []string{"16.", "/usr/share/postgresql/16/extension", "sudo apt install postgresql-16-pgvector"} {
		if !strings.Contains(missing.Error(), want) {
			t.Errorf("message lacks %q:\n%s", want, missing.Error())
		}
	}
	if got := adminValue(t, target, "SELECT count(*) FROM pg_roles WHERE rolname = 'ukar'"); got != "0" {
		t.Fatalf("ukar roles after a failed probe = %s, want 0: the flow must stop before any role/database work", got)
	}
	if got := adminValue(t, target, "SELECT count(*) FROM pg_database WHERE datname = 'ukar'"); got != "0" {
		t.Fatalf("ukar databases after a failed probe = %s, want 0", got)
	}

	mac := probeServerPgvector(ExecRunner{}, target, macPlatform)
	if mac == nil || !strings.Contains(mac.Error(), "brew install postgresql@17 pgvector") {
		t.Fatalf("the same server on a macOS platform must print the brew fix, got: %v", mac)
	}
}

func TestIntegration_PgvectorServerBootstrapsAndFixesAnOldPasswordlessRole(t *testing.T) {
	target := startServer(t, pgvectorImage)
	cfg := installTreeWithRealMigrate(t)
	r := ExecRunner{}
	// Old installers ran `createuser --superuser ukar`: a role with no password.
	adminValue(t, target, "CREATE ROLE ukar WITH SUPERUSER LOGIN")
	if _, err := target.psqlApp(r, "SELECT 1"); err == nil {
		t.Fatal("precondition failed: TCP login as ukar already works without a password (trust auth), so this test could not prove the password fix")
	}

	notes, err := bootstrapDatabase(cfg, r, pgPlatform{OS: OSLinux, PM: PkgApt}, target)

	if err != nil {
		t.Fatalf("bootstrapDatabase: %v", err)
	}
	if len(notes) != 3 {
		t.Fatalf("notes = %v, want pgvector ok, role/db ok, migrations applied", notes)
	}
	if out, err := target.psqlApp(r, "SELECT 1"); err != nil || strings.TrimSpace(out) != "1" {
		t.Fatalf("password login as ukar over TCP after bootstrap: out=%q err=%v", out, err)
	}
	if ok, problem := checkMigrationHealthDSN(cfg, r, target.appDSN()); problem != "" || ok == "" {
		t.Fatalf("schema health after bootstrap = (%q, %q), want healthy", ok, problem)
	}
	if got, _ := target.psqlApp(r, "SELECT extname FROM pg_extension WHERE extname = 'vector'"); strings.TrimSpace(got) != "vector" {
		t.Fatalf("vector extension not enabled in the ukar database: %q", got)
	}

	if _, err := bootstrapDatabase(cfg, r, pgPlatform{OS: OSLinux, PM: PkgApt}, target); err != nil {
		t.Fatalf("re-running the bootstrap (alter-role path) failed: %v", err)
	}
	if _, problem := checkMigrationHealthDSN(cfg, r, target.appDSN()); problem != "" {
		t.Fatalf("schema health after the re-run: %s", problem)
	}
}

// The macOS strategy branches on pg_isready's exit code; prove it survives the real ExecRunner's error wrapping.
func TestIntegration_PgIsReadyExitCodesThroughTheRealRunner(t *testing.T) {
	if _, err := exec.LookPath("pg_isready"); err != nil {
		t.Fatalf("integration tests drive the real pg_isready, which is not on PATH: %v", err)
	}
	target := startServer(t, plainPostgresImage)

	if code, err := target.readyCode(ExecRunner{}); err != nil || code != 0 {
		t.Fatalf("running server: code=%d err=%v, want 0 (accepting)", code, err)
	}
	closed := target
	closed.Port = "1"
	if code, err := closed.readyCode(ExecRunner{}); err != nil || code != 2 {
		t.Fatalf("nothing listening: code=%d err=%v, want 2 (no response)", code, err)
	}
	if _, err := (PgTarget{BinDir: t.TempDir()}).readyCode(ExecRunner{}); err == nil {
		t.Fatal("a pg_isready that cannot run at all must be an error, not an exit code")
	}
}
