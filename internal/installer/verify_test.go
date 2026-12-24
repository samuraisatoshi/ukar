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

// verifyFixture builds an install tree with both binaries and a clean HOME, plus a runner that
// answers `ukar-migrate status` with out/err and git identity with a name.
func verifyFixture(t *testing.T, statusOut string, statusErr error) (Config, *scriptRunner) {
	t.Helper()
	setTempHome(t)
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	writeFileHelper(t, filepath.Join(cfg.UKARDir, "bin", coreBinaryName()), "")
	r := newScript("git").on("git config", "Test User", nil).on(" status", statusOut, statusErr)
	return cfg, r
}

func TestVerify_HealthySchemaPasses(t *testing.T) {
	cfg, r := verifyFixture(t, "version=148 dirty=false latest=148 known=true", nil)

	summary, err := Verify(cfg, r)

	if err != nil {
		t.Fatalf("Verify on a healthy install: %v", err)
	}
	if !strings.Contains(summary, i18n.T(i18n.KeyPgOK)) {
		t.Fatalf("summary lacks the PostgreSQL OK line:\n%s", summary)
	}
}

func TestVerify_AnUnhealthyDatabaseFailsTheStep(t *testing.T) {
	fatal := i18n.T(i18n.KeyPgFatalPrefix)
	cases := []struct {
		name string
		out  string
		err  error
		want string
	}{
		{"failed schema: nothing applied", "version=none dirty=false latest=148 known=true", nil,
			fatal + fmt.Sprintf(i18n.T(i18n.KeyPgMigrationBehindWarnTemplate), "none", 148)},
		{"wedged at version 0", "version=0 dirty=false latest=148 known=false", nil,
			fatal + fmt.Sprintf(i18n.T(i18n.KeyPgMigrationVersionUnknownWarnTemplate), "0", 148)},
		{"dirty", "version=57 dirty=true latest=148 known=true", nil, fatal + i18n.T(i18n.KeyPgMigrationDirtyWarn)},
		{"behind the latest", "version=100 dirty=false latest=148 known=true", nil,
			fatal + fmt.Sprintf(i18n.T(i18n.KeyPgMigrationBehindWarnTemplate), "100", 148)},
		{"status unreadable", "ukar-migrate: migrations applied", nil, fatal + "ukar-migrate status: want exactly one version= line"},
		{"database unreachable", "", errors.New("ukar-migrate status: connection refused"), fatal + "ukar-migrate status: connection refused"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, r := verifyFixture(t, tc.out, tc.err)

			summary, err := Verify(cfg, r)

			if err == nil {
				t.Fatalf("Verify succeeded on %q; an install with a broken database must fail", tc.out)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.want)
			}
			if strings.Contains(summary, i18n.T(i18n.KeyPgOK)) {
				t.Fatalf("summary claims PostgreSQL ok:\n%s", summary)
			}
		})
	}
}

func TestVerify_MissingMigrateBinaryIsReportedOnceWithoutRunningStatus(t *testing.T) {
	cfg, r := verifyFixture(t, "version=148 dirty=false latest=148 known=true", nil)
	if err := os.Remove(filepath.Join(cfg.UKARDir, "bin", migrateBinaryName())); err != nil {
		t.Fatalf("remove: %v", err)
	}

	_, err := Verify(cfg, r)

	if err == nil || strings.Count(err.Error(), migrateBinaryName()) != 1 {
		t.Fatalf("error = %v, want the missing binary named exactly once", err)
	}
	if r.index(" status") != -1 {
		t.Fatalf("status must not run without the binary; runs: %v", r.runs)
	}
}

func TestVerify_StillWarnsOnlyForDegradedButFunctionalStates(t *testing.T) {
	cfg, r := verifyFixture(t, "version=148 dirty=false latest=148 known=true", nil)
	r.rules = append([]*scriptRule{{contains: "git config", out: ""}}, r.rules...)

	summary, err := Verify(cfg, r)

	if err != nil {
		t.Fatalf("a missing git identity is a warning, not a failure: %v", err)
	}
	if !strings.Contains(summary, i18n.T(i18n.KeyGitIdentityNotConfiguredWarn)) {
		t.Fatalf("summary lacks the git identity warning:\n%s", summary)
	}
}
