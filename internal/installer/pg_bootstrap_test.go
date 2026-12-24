package installer

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

var (
	macPlatform   = pgPlatform{OS: OSMacOS, PM: PkgBrew}
	localTarget   = PgTarget{Host: "localhost", Port: "5432"}
	versionOutput = "16.4 (Debian 16.4-1.pgdg120+2)"
)

func migrateBinPath(cfg Config) string {
	return filepath.Join(cfg.UKARDir, "bin", migrateBinaryName())
}

func TestBootstrapDatabase_RunsProbeRoleDatabaseExtensionMigrateInThatOrder(t *testing.T) {
	t.Setenv("PGPASSWORD", "")
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	r := newScript("psql").on("pg_available_extensions", "1", nil).on("FROM pg_database", "", nil)
	type seen struct{ password, dsn string }
	envAt := map[int]seen{}
	r.onRun = func(string, []string) {
		envAt[len(r.runs)-1] = seen{os.Getenv("PGPASSWORD"), os.Getenv("UKAR_PG_DSN")}
	}

	notes, err := bootstrapDatabase(cfg, r, macPlatform, localTarget)

	if err != nil {
		t.Fatalf("bootstrapDatabase: %v", err)
	}
	steps := []string{"pg_available_extensions", "DO $$", "FROM pg_database", "CREATE DATABASE", "CREATE EXTENSION", migrateBinPath(cfg) + " up"}
	prev := -1
	for _, step := range steps {
		at := r.index(step)
		if at <= prev {
			t.Fatalf("step %q ran at %d, want after %d (probe -> role -> db -> extension -> migrate); runs: %v", step, at, prev, r.runs)
		}
		prev = at
	}
	if len(notes) != 3 || notes[0] != i18n.T(i18n.KeyPgvectorOKNote) {
		t.Fatalf("notes = %v, want pgvector ok, role/db ok, migrations applied", notes)
	}
	if got := envAt[r.index("DO $$")].password; got != "" {
		t.Fatalf("admin call carried PGPASSWORD=%q, want none for a trust/peer admin", got)
	}
	if got := envAt[r.index("CREATE EXTENSION")].password; got != pgAppPassword {
		t.Fatalf("extension call PGPASSWORD=%q, want the shared app password", got)
	}
	if got := envAt[r.index(migrateBinPath(cfg)+" up")].dsn; got != defaultPgDSN {
		t.Fatalf("migrate ran with UKAR_PG_DSN=%q, want the shared DSN", got)
	}
	for _, run := range r.runs {
		if strings.Contains(strings.Join(run, " "), "postgres://") {
			t.Fatalf("a DSN with credentials reached argv: %v", run)
		}
	}
}

func TestBootstrapDatabase_MissingPgvectorStopsBeforeAnyWriteWithAnActionableMessage(t *testing.T) {
	cases := []struct {
		name     string
		platform pgPlatform
		want     []string
	}{
		{"macOS", macPlatform, []string{"brew install postgresql@17 pgvector", "brew services start postgresql@17"}},
		{"debian", pgPlatform{OS: OSLinux, PM: PkgApt}, []string{"sudo apt install postgresql-16-pgvector"}},
		{"fedora", pgPlatform{OS: OSLinux, PM: PkgDnf}, []string{"sudo dnf install pgvector_16"}},
		{"arch", pgPlatform{OS: OSLinux, PM: PkgPacman}, []string{"sudo pacman -S pgvector"}},
		{"windows", pgPlatform{OS: OSWindows, PM: PkgWinget}, []string{"official release", "lib and share"}},
		{"linux without a manager", pgPlatform{OS: OSLinux, PM: PkgNone}, []string{"pgvector extension for PostgreSQL 16"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{UKARDir: stubMigrateUKARDir(t)}
			r := newScript("psql").on("pg_available_extensions", "", nil).
				on("SHOW server_version", versionOutput, nil).on("FROM pg_config", "/usr/share/postgresql/16", nil)

			_, err := bootstrapDatabase(cfg, r, tc.platform, localTarget)

			missing, ok := asPgvectorMissing(err)
			if !ok {
				t.Fatalf("err = %v, want a pgvector-missing error", err)
			}
			want := append([]string{"16.4", "/usr/share/postgresql/16/extension"}, tc.want...)
			for _, w := range want {
				if !strings.Contains(missing.Error(), w) {
					t.Errorf("message lacks %q:\n%s", w, missing.Error())
				}
			}
			for _, forbidden := range []string{"DO $$", "CREATE DATABASE", "CREATE EXTENSION", " up", "pg_database"} {
				if r.index(forbidden) != -1 {
					t.Fatalf("%q ran although pgvector is missing; runs: %v", forbidden, r.runs)
				}
			}
		})
	}
}

func TestExtensionDir_FallsBackToTheBinDirPgConfig(t *testing.T) {
	cases := map[string]string{"/opt/pg/share": "/opt/pg/share/extension", `C:\pg\share`: `C:\pg\share\extension`}
	for sharedir, want := range cases {
		r := newScript().on("FROM pg_config", "", errors.New("permission denied for view pg_config")).on("pg_config --sharedir", sharedir, nil)

		if got := (PgTarget{BinDir: "/opt/pg/bin"}).extensionDir(r); got != want {
			t.Errorf("extensionDir = %q, want %q", got, want)
		}
		if at := r.index("pg_config --sharedir"); at == -1 || r.runs[at][0] != filepath.Join("/opt/pg/bin", "pg_config") {
			t.Errorf("fallback must use the target's pg_config, runs: %v", r.runs)
		}
	}
}

func TestPgvectorMissing_UnknownVersionAndDirAreSaidSo(t *testing.T) {
	r := newScript().on("pg_available_extensions", "", nil).on("SHOW server_version", "", errors.New("boom")).
		on("FROM pg_config", "", errors.New("boom")).on("pg_config --sharedir", "", errors.New("not found"))

	err := probeServerPgvector(r, localTarget, pgPlatform{OS: OSLinux, PM: PkgApt})

	unknown := i18n.T(i18n.KeyPgUnknownValue)
	if err == nil || strings.Count(err.Error(), unknown) != 2 || !strings.Contains(err.Error(), "postgresql-<major>-pgvector") {
		t.Fatalf("err = %v, want unknown version and directory plus a <major> placeholder", err)
	}
}

func TestProbe_UnreachableServerIsADistinctErrorAndNothingElseRuns(t *testing.T) {
	cause := errors.New("psql: FATAL: role \"me\" does not exist")
	r := newScript("psql").on("pg_available_extensions", "", cause)

	_, err := bootstrapDatabase(Config{UKARDir: stubMigrateUKARDir(t)}, r, macPlatform, localTarget)

	var unreachable *pgUnreachableError
	if !errors.As(err, &unreachable) || !errors.Is(err, cause) {
		t.Fatalf("err = %v, want a pgUnreachableError wrapping the psql failure", err)
	}
	if _, isMissing := asPgvectorMissing(err); isMissing || len(r.runs) != 1 {
		t.Fatalf("unreachable must not read as 'missing' and must stop at once; runs: %v", r.runs)
	}
}

func TestProbe_UnexpectedOutputIsAnErrorNotAPass(t *testing.T) {
	r := newScript("psql").on("pg_available_extensions", "WARNING: something", nil)

	err := probeServerPgvector(r, localTarget, macPlatform)

	if err == nil || !strings.Contains(err.Error(), "WARNING: something") {
		t.Fatalf("err = %v, want the unexpected output reported", err)
	}
}

func TestEnablePgvector_FailureCarriesCauseVersionDirAndFixAndSkipsMigrations(t *testing.T) {
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	r := newScript("psql").on("pg_available_extensions", "1", nil).on("FROM pg_database", "1", nil).
		on("CREATE EXTENSION", "", errors.New("ERROR: could not open extension control file")).
		on("SHOW server_version", versionOutput, nil).on("FROM pg_config", "/usr/share/postgresql/16", nil)

	_, err := bootstrapDatabase(cfg, r, pgPlatform{OS: OSLinux, PM: PkgApt}, localTarget)

	if err == nil {
		t.Fatal("want an error when CREATE EXTENSION fails")
	}
	for _, w := range []string{"database ukar", "could not open extension control file", "16.4", "/usr/share/postgresql/16/extension", "postgresql-16-pgvector"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("message lacks %q:\n%s", w, err)
		}
	}
	if r.index(migrateBinPath(cfg)) != -1 {
		t.Fatalf("migrations ran after a failed extension step; runs: %v", r.runs)
	}
}

func TestEnsureRole_CreatesOrResetsThePasswordWithTheSharedConstant(t *testing.T) {
	r := newScript("psql")

	if err := ensureRole(r, localTarget); err != nil {
		t.Fatalf("ensureRole: %v", err)
	}

	stmt := r.runs[0][len(r.runs[0])-1]
	for _, want := range []string{
		"rolname = 'ukar'",
		"CREATE ROLE ukar WITH SUPERUSER LOGIN PASSWORD 'ukar'",
		"ALTER ROLE ukar WITH SUPERUSER LOGIN PASSWORD 'ukar'",
	} {
		if !strings.Contains(stmt, want) {
			t.Errorf("role statement lacks %q:\n%s", want, stmt)
		}
	}
}

func TestEnsureRole_ErrorDoesNotLeakThePasswordLiteral(t *testing.T) {
	echoed := errors.New(`psql -c DO $$ ... CREATE ROLE ukar WITH SUPERUSER LOGIN PASSWORD 'ukar'; ... $$: exit status 3`)
	r := newScript("psql").on("DO $$", "", echoed)

	err := ensureRole(r, localTarget)

	if err == nil || strings.Contains(err.Error(), "PASSWORD 'ukar'") || !strings.Contains(err.Error(), "[MASKED]") {
		t.Fatalf("err = %v, want the password literal masked", err)
	}
}

func TestEnsureDatabase_CreatesOnlyWhenTheCatalogSaysItIsMissingAsItsOwnStatement(t *testing.T) {
	present := newScript("psql").on("FROM pg_database", "1", nil)
	if err := ensureDatabase(present, localTarget); err != nil || present.index("CREATE DATABASE") != -1 {
		t.Fatalf("existing database: err=%v runs=%v, want no CREATE DATABASE", err, present.runs)
	}

	missing := newScript("psql").on("FROM pg_database", "", nil)
	if err := ensureDatabase(missing, localTarget); err != nil {
		t.Fatalf("ensureDatabase: %v", err)
	}
	create := missing.runs[missing.index("CREATE DATABASE")]
	if create[len(create)-1] != "CREATE DATABASE ukar OWNER ukar" || create[len(create)-2] != "-c" {
		t.Fatalf("create call = %v, want exactly one -c statement CREATE DATABASE ukar OWNER ukar", create)
	}
}

func TestPsqlCredentials_TravelInTheEnvironmentOnlyForTheCall(t *testing.T) {
	t.Setenv("PGPASSWORD", "prior")
	target := PgTarget{Host: "h", Port: "1", AdminUser: "postgres", AdminPassword: "adminpw"}
	seen := map[string][2]string{}
	r := newScript("psql")
	r.onRun = func(_ string, args []string) {
		seen[args[len(args)-1]] = [2]string{os.Getenv("PGPASSWORD"), os.Getenv("PGCONNECT_TIMEOUT")}
	}

	_, _ = target.psqlAdmin(r, "postgres", "SELECT 1")
	_, _ = target.psqlApp(r, "SELECT 2")

	if seen["SELECT 1"] != [2]string{"adminpw", pgConnectTimeoutSeconds} || seen["SELECT 2"] != [2]string{pgAppPassword, pgConnectTimeoutSeconds} {
		t.Fatalf("env seen by the calls = %v", seen)
	}
	if os.Getenv("PGPASSWORD") != "prior" {
		t.Fatalf("PGPASSWORD after the calls = %q, want the prior value restored", os.Getenv("PGPASSWORD"))
	}
	if _, set := os.LookupEnv("PGCONNECT_TIMEOUT"); set && os.Getenv("PGCONNECT_TIMEOUT") == pgConnectTimeoutSeconds {
		t.Fatal("PGCONNECT_TIMEOUT leaked past the call")
	}
	for _, run := range r.runs {
		if strings.Contains(strings.Join(run, " "), "adminpw") {
			t.Fatalf("admin password reached argv: %v", run)
		}
	}
}

func TestRunMigrations_UsesUKAR_PG_DSNNotTheDeadVariable(t *testing.T) {
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	var dsn, dead string
	r := newScript()
	r.onRun = func(string, []string) { dsn, dead = os.Getenv("UKAR_PG_DSN"), os.Getenv("UKAR_DB_URL") }

	msg, err := RunMigrations(cfg, r)

	if err != nil || msg != i18n.T(i18n.KeyMigrationsApplied) {
		t.Fatalf("RunMigrations = (%q, %v)", msg, err)
	}
	if dsn != defaultPgDSN || dead != "" {
		t.Fatalf("env during up: UKAR_PG_DSN=%q UKAR_DB_URL=%q, want the shared DSN and no UKAR_DB_URL", dsn, dead)
	}
	if r.index(migrateBinPath(cfg)+" up") != 0 {
		t.Fatalf("runs = %v, want ukar-migrate up", r.runs)
	}
}

func TestRunMigrations_MissingBinaryIsAnError(t *testing.T) {
	r := newScript()

	_, err := RunMigrations(Config{UKARDir: t.TempDir()}, r)

	if err == nil || len(r.runs) != 0 {
		t.Fatalf("err=%v runs=%v, want an error and no command", err, r.runs)
	}
}

func TestSharedDSN_RoleDatabasePasswordAndEnvFileAgree(t *testing.T) {
	u, err := url.Parse(defaultPgDSN)
	if err != nil {
		t.Fatalf("defaultPgDSN is not a URL: %v", err)
	}
	password, _ := u.User.Password()
	if u.User.Username() != pgAppRole || password != pgAppPassword || strings.TrimPrefix(u.Path, "/") != pgAppDatabase {
		t.Fatalf("defaultPgDSN %q disagrees with role/password/database constants", u.Redacted())
	}
	if strings.ContainsAny(pgAppRole+pgAppPassword+pgAppDatabase, "'$\"\\;") {
		t.Fatal("constants are interpolated into SQL and must stay free of quote and escape characters")
	}
	if !strings.Contains(buildEnvFile(Config{WorkspaceID: "ws"}), "UKAR_PG_DSN="+defaultPgDSN+"\n") {
		t.Fatal("~/.ukar/env must carry the shared DSN")
	}
	if got := (PgTarget{Host: "127.0.0.1", Port: "55432"}).appDSN(); got != strings.Replace(strings.Replace(defaultPgDSN, "localhost", "127.0.0.1", 1), "5432", "55432", 1) {
		t.Fatalf("appDSN for a custom endpoint = %q", got)
	}
}

func TestSharedDSN_MatchesTheDefaultUkarMigrateAndUkarCoreUse(t *testing.T) {
	t.Setenv("UKAR_PG_DSN", "")

	if got := postgres.ConfigFromEnv().DSN; got != defaultPgDSN {
		t.Fatalf("infra/postgres default DSN %q != installer defaultPgDSN %q: they must move together", got, defaultPgDSN)
	}
}
