package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

func stubMigrateUKARDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(binDir, migrateBinaryName()), "")
	// A developer's own UKAR_DB_URL must not leak into assertions about what the probes set.
	t.Setenv("UKAR_DB_URL", "")
	return dir
}

func assertOnlyStatusRun(t *testing.T, r *fakeRunner, ukarDir string) {
	t.Helper()
	bin := filepath.Join(ukarDir, "bin", migrateBinaryName())
	if len(r.runs) != 1 || len(r.runs[0]) != 2 || r.runs[0][0] != bin || r.runs[0][1] != "status" {
		t.Fatalf("runner calls = %v, want exactly [[%s status]] (the probe must be read-only)", r.runs, bin)
	}
}

func TestParseMigrationStatus_AcceptsTheDocumentedLine(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want MigrationState
	}{
		{"current", "version=148 dirty=false latest=148 known=true", MigrationState{Version: 148, Applied: true, Latest: 148, Known: true}},
		{"nothing applied", "version=none dirty=false latest=148 known=true", MigrationState{Latest: 148, Known: true}},
		{"wedged at version 0", "version=0 dirty=false latest=148 known=false", MigrationState{Version: 0, Applied: true, Latest: 148}},
		{"dirty", "version=57 dirty=true latest=148 known=true", MigrationState{Version: 57, Applied: true, Dirty: true, Latest: 148, Known: true}},
		{"surrounding noise lines", "warming up\n  version=3 dirty=false latest=9 known=true  \n", MigrationState{Version: 3, Applied: true, Latest: 9, Known: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseMigrationStatus(tc.out)
			if err != nil {
				t.Fatalf("ParseMigrationStatus(%q): %v", tc.out, err)
			}
			if got != tc.want {
				t.Fatalf("ParseMigrationStatus(%q) = %+v, want %+v", tc.out, got, tc.want)
			}
		})
	}
}

func TestParseMigrationStatus_RejectsAnythingElseInsteadOfDefaulting(t *testing.T) {
	bad := map[string]string{
		"empty":                 "",
		"old binary applied up": "ukar-migrate: migrations applied",
		"missing key":           "version=1 dirty=false latest=2",
		"unknown key":           "version=1 dirty=false latest=2 known=true extra=1",
		"repeated key":          "version=1 version=2 dirty=false latest=2 known=true",
		"token without equals":  "version=1 dirty=false latest=2 known",
		"bad bool":              "version=1 dirty=maybe latest=2 known=true",
		"bad version":           "version=abc dirty=false latest=2 known=true",
		"negative version":      "version=-1 dirty=false latest=2 known=true",
		"negative latest":       "version=1 dirty=false latest=-2 known=true",
		"two status lines":      "version=1 dirty=false latest=2 known=true\nversion=2 dirty=false latest=2 known=true",
	}
	for name, out := range bad {
		if got, err := ParseMigrationStatus(out); err == nil {
			t.Errorf("%s: ParseMigrationStatus(%q) = %+v, want an error", name, out, got)
		}
	}
}

func TestMigrationState_HealthClassification(t *testing.T) {
	cases := []struct {
		name  string
		state MigrationState
		want  MigrationHealth
	}{
		{"current and clean", MigrationState{Version: 148, Applied: true, Latest: 148, Known: true}, MigrationHealthy},
		{"dirty", MigrationState{Version: 148, Applied: true, Dirty: true, Latest: 148, Known: true}, MigrationDirty},
		{"dirty wins over unknown", MigrationState{Version: 0, Applied: true, Dirty: true, Latest: 148}, MigrationDirty},
		{"version 0 clean has no migration file", MigrationState{Version: 0, Applied: true, Latest: 148}, MigrationVersionUnknown},
		{"version past the latest", MigrationState{Version: 200, Applied: true, Latest: 148, Known: true}, MigrationVersionUnknown},
		{"behind", MigrationState{Version: 100, Applied: true, Latest: 148, Known: true}, MigrationBehind},
		{"nothing applied", MigrationState{Latest: 148, Known: true}, MigrationBehind},
	}
	for _, tc := range cases {
		if got := tc.state.Health(); got != tc.want {
			t.Errorf("%s: Health() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCheckMigrationHealth_EveryUnhealthyStateIsAProblem(t *testing.T) {
	fatal := i18n.T(i18n.KeyPgFatalPrefix)
	cases := []struct {
		name        string
		out         string
		err         error
		wantOK      string
		wantProblem string
	}{
		{"healthy", "version=148 dirty=false latest=148 known=true", nil, i18n.T(i18n.KeyPgOK), ""},
		{"dirty", "version=57 dirty=true latest=148 known=true", nil, "", fatal + i18n.T(i18n.KeyPgMigrationDirtyWarn)},
		{"version 0 clean", "version=0 dirty=false latest=148 known=false", nil, "",
			fatal + fmt.Sprintf(i18n.T(i18n.KeyPgMigrationVersionUnknownWarnTemplate), "0", 148)},
		{"behind", "version=100 dirty=false latest=148 known=true", nil, "",
			fatal + fmt.Sprintf(i18n.T(i18n.KeyPgMigrationBehindWarnTemplate), "100", 148)},
		{"nothing applied", "version=none dirty=false latest=148 known=true", nil, "",
			fatal + fmt.Sprintf(i18n.T(i18n.KeyPgMigrationBehindWarnTemplate), "none", 148)},
		{"probe failed", "", errors.New("connection refused"), "", fatal + "connection refused"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{UKARDir: stubMigrateUKARDir(t)}
			r := &fakeRunner{runOut: tc.out, runErr: tc.err}

			ok, problem := checkMigrationHealth(cfg, r)

			if ok != tc.wantOK || problem != tc.wantProblem {
				t.Fatalf("checkMigrationHealth = (%q, %q), want (%q, %q)", ok, problem, tc.wantOK, tc.wantProblem)
			}
			assertOnlyStatusRun(t, r, cfg.UKARDir)
		})
	}
}

func TestCheckMigrationHealth_UnparsableOutputIsAProblemNeverOK(t *testing.T) {
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	r := &fakeRunner{runOut: "ukar-migrate: migrations applied"}

	ok, problem := checkMigrationHealth(cfg, r)

	if ok != "" || !strings.HasPrefix(problem, i18n.T(i18n.KeyPgFatalPrefix)) {
		t.Fatalf("unparsable status output reported as (%q, %q), want a PostgreSQL problem", ok, problem)
	}
	assertOnlyStatusRun(t, r, cfg.UKARDir)
}

func TestRunMigrationsStatus_UsesTheSharedDSNOnlyForTheCall(t *testing.T) {
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	t.Setenv("UKAR_PG_DSN", "postgres://prior@elsewhere/x")
	var dsnDuring, deadVarDuring string
	r := &fakeRunner{runOut: "version=1 dirty=false latest=1 known=true"}
	r.onRun = func(string, []string) {
		dsnDuring, deadVarDuring = os.Getenv("UKAR_PG_DSN"), os.Getenv("UKAR_DB_URL")
	}

	if _, err := RunMigrationsStatus(cfg, r); err != nil {
		t.Fatalf("RunMigrationsStatus: %v", err)
	}

	if dsnDuring != defaultPgDSN {
		t.Fatalf("UKAR_PG_DSN during status = %q, want the shared DSN", dsnDuring)
	}
	if deadVarDuring != "" {
		t.Fatalf("UKAR_DB_URL = %q during status: the binary never reads it", deadVarDuring)
	}
	if got := os.Getenv("UKAR_PG_DSN"); got != "postgres://prior@elsewhere/x" {
		t.Fatalf("UKAR_PG_DSN after status = %q, want the prior value restored", got)
	}
}

func TestCheckMigrationHealth_PreservesMultilinePgxError(t *testing.T) {
	dir := stubMigrateUKARDir(t)
	r := &fakeRunner{
		runErr: errors.New("failed to connect to `user=ukar database=ukar`:\n  127.0.0.1:5432: dial error: connection refused\n  extra line"),
	}
	_, problem := checkMigrationHealth(Config{UKARDir: dir}, r)
	if !strings.Contains(problem, "connection refused") {
		t.Fatalf("problem truncated pgx cause: %q", problem)
	}
}

func TestCheckMigrationHealth_HonorsBYORemoteAndSkipLocal(t *testing.T) {
	dir := stubMigrateUKARDir(t)
	var seenDSN string
	r := &fakeRunner{
		runOut: "version=174 dirty=false latest=174 known=true",
		onRun: func(string, []string) {
			seenDSN = os.Getenv("UKAR_PG_DSN")
		},
	}
	const remoteDSN = "postgres://remote:secret@db.example:5432/ukar?sslmode=require"
	ok, problem := checkMigrationHealth(Config{UKARDir: dir, RemotePGDSN: remoteDSN, SkipLocalPostgres: true}, r)
	if problem != "" || ok == "" {
		t.Fatalf("expected healthy remote check, got ok=%q problem=%q", ok, problem)
	}
	if seenDSN != remoteDSN {
		t.Fatalf("checkMigrationHealth used DSN %q, want %q", seenDSN, remoteDSN)
	}

	rSkip := &fakeRunner{}
	ok, problem = checkMigrationHealth(Config{UKARDir: dir, SkipLocalPostgres: true}, rSkip)
	if problem != "" || ok == "" || len(rSkip.runs) != 0 {
		t.Fatalf("SkipLocalPostgres without DSN should skip local probe; ok=%q problem=%q runs=%v", ok, problem, rSkip.runs)
	}
}
