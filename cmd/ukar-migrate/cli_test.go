package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/installer"
)

type fakeMigrator struct {
	upCalls       []string
	statusCalls   []string
	upErr         error
	status        postgres.MigrationStatus
	statusErr     error
	statusHadDead bool
}

func (f *fakeMigrator) Up(dsn string) error {
	f.upCalls = append(f.upCalls, dsn)
	return f.upErr
}

func (f *fakeMigrator) Status(ctx context.Context, dsn string) (postgres.MigrationStatus, error) {
	f.statusCalls = append(f.statusCalls, dsn)
	_, f.statusHadDead = ctx.Deadline()
	return f.status, f.statusErr
}

func runWith(f *fakeMigrator, args ...string) (code int, stdout, stderr string) {
	var out, errBuf bytes.Buffer
	code = run(args, &out, &errBuf, deps{
		migrator:      f,
		dsn:           func() string { return "postgres://test/dsn" },
		statusTimeout: time.Minute,
	})
	return code, out.String(), errBuf.String()
}

func TestRun_NoArgumentOrAnUnknownOneIsAUsageErrorThatTouchesNothing(t *testing.T) {
	cases := map[string][]string{
		"no argument":        nil,
		"unknown subcommand": {"migrate"},
		"wrong case":         {"UP"},
		"empty string":       {""},
		"flag":               {"--help"},
		"status with extra":  {"status", "extra"},
		"up with extra":      {"up", "--force"},
		"two subcommands":    {"up", "status"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fakeMigrator{}

			code, stdout, stderr := runWith(f, args...)

			if code != exitUsage {
				t.Fatalf("exit code = %d, want %d", code, exitUsage)
			}
			if !strings.Contains(stderr, "usage: ukar-migrate <up|status>") {
				t.Fatalf("stderr = %q, want the usage message", stderr)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty on a usage error", stdout)
			}
			if len(f.upCalls)+len(f.statusCalls) != 0 {
				t.Fatalf("database was touched on a usage error: up=%v status=%v", f.upCalls, f.statusCalls)
			}
		})
	}
}

func TestRun_UpAppliesMigrationsAndNeverReadsStatus(t *testing.T) {
	f := &fakeMigrator{}

	code, stdout, stderr := runWith(f, "up")

	if code != exitOK || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty stderr", code, stderr)
	}
	if !strings.Contains(stdout, "migrations applied") {
		t.Fatalf("stdout = %q, want the applied confirmation", stdout)
	}
	if len(f.upCalls) != 1 || f.upCalls[0] != "postgres://test/dsn" || len(f.statusCalls) != 0 {
		t.Fatalf("up=%v status=%v, want one Up with the configured DSN and no Status", f.upCalls, f.statusCalls)
	}
}

func TestRun_UpFailureExitsOneWithTheCauseOnStderr(t *testing.T) {
	f := &fakeMigrator{upErr: errors.New("postgres: migrate up: boom")}

	code, stdout, stderr := runWith(f, "up")

	if code != exitFailure || stdout != "" || !strings.Contains(stderr, "boom") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q, want 1, empty, and the cause", code, stdout, stderr)
	}
}

func TestRun_StatusPrintsOnlyTheLineAndNeverApplies(t *testing.T) {
	f := &fakeMigrator{status: postgres.NewMigrationStatus(0, false, false, false, 148)}

	code, stdout, stderr := runWith(f, "status")

	if code != exitOK || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want 0 and empty stderr (the installer parses combined output)", code, stderr)
	}
	if want := "version=0 dirty=false latest=148 known=false\n"; stdout != want {
		t.Fatalf("stdout = %q, want %q", stdout, want)
	}
	if len(f.upCalls) != 0 {
		t.Fatalf("status applied migrations: Up called with %v", f.upCalls)
	}
	if len(f.statusCalls) != 1 || !f.statusHadDead {
		t.Fatalf("status calls = %v with deadline = %v, want one call bounded by a timeout", f.statusCalls, f.statusHadDead)
	}
}

func TestRun_StatusFailureExitsOneWithTheCauseOnStderr(t *testing.T) {
	f := &fakeMigrator{statusErr: errors.New("postgres: status connect: refused")}

	code, stdout, stderr := runWith(f, "status")

	if code != exitFailure || stdout != "" || !strings.Contains(stderr, "refused") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q, want 1, empty, and the cause", code, stdout, stderr)
	}
	if len(f.upCalls) != 0 {
		t.Fatalf("a failed status must not fall back to applying: Up called with %v", f.upCalls)
	}
}

func TestStatusLine_RoundTripsThroughTheInstallerParser(t *testing.T) {
	cases := []struct {
		name string
		in   postgres.MigrationStatus
		want installer.MigrationState
	}{
		{"current", postgres.NewMigrationStatus(148, false, false, true, 148), installer.MigrationState{Version: 148, Applied: true, Latest: 148, Known: true}},
		{"nothing applied", postgres.NewMigrationStatus(0, false, true, true, 148), installer.MigrationState{Latest: 148, Known: true}},
		{"wedged at 0", postgres.NewMigrationStatus(0, false, false, false, 148), installer.MigrationState{Applied: true, Latest: 148}},
		{"dirty", postgres.NewMigrationStatus(57, true, false, true, 148), installer.MigrationState{Version: 57, Applied: true, Dirty: true, Latest: 148, Known: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, _ := runWith(&fakeMigrator{status: tc.in}, "status")
			if code != exitOK {
				t.Fatalf("exit = %d, want 0", code)
			}

			got, err := installer.ParseMigrationStatus(stdout)
			if err != nil {
				t.Fatalf("installer cannot parse the line ukar-migrate prints (%q): %v", stdout, err)
			}
			if got != tc.want {
				t.Fatalf("parsed %+v from %q, want %+v", got, stdout, tc.want)
			}
		})
	}
}
