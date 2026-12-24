package installer

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// priorInstallHome fakes a machine with a prior install whose only possible findings are migration ones.
func priorInstallHome(t *testing.T) {
	t.Helper()
	home := setTempHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".ukar"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(home, ".ukar", "env"), "OLLAMA_REASONING_MODEL=gpt-oss:20b\n")
}

func findingByID(report DoctorReport, id string) *DoctorFinding {
	for i := range report.Findings {
		if report.Findings[i].ID == id {
			return &report.Findings[i]
		}
	}
	return nil
}

func TestRunDoctorChecks_MigrationStatusFindings(t *testing.T) {
	cases := []struct {
		name    string
		out     string
		wantID  string
		wantFix bool
	}{
		{"dirty flag", "version=57 dirty=true latest=148 known=true", "dirty-migration", true},
		{"wedged at version 0, clean", "version=0 dirty=false latest=148 known=false", "migration-version-unknown", false},
		{"version past the latest", "version=200 dirty=false latest=148 known=false", "migration-version-unknown", false},
		{"behind, not dirty", "version=100 dirty=false latest=148 known=true", "migration-behind", true},
		{"nothing applied", "version=none dirty=false latest=148 known=true", "migration-behind", true},
		{"unreadable output", "ukar-migrate: migrations applied", "migration-status-unreadable", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			priorInstallHome(t)
			cfg := Config{UKARDir: stubMigrateUKARDir(t)}
			r := &fakeRunner{runOut: tc.out}

			report := RunDoctorChecks(cfg, r)

			if len(report.Findings) != 1 {
				t.Fatalf("Findings = %+v, want exactly one (%s)", report.Findings, tc.wantID)
			}
			f := findingByID(report, tc.wantID)
			if f == nil {
				t.Fatalf("Findings = %+v, want %s", report.Findings, tc.wantID)
			}
			if f.Description == "" || f.Detail == "" {
				t.Fatalf("finding %s has empty text: %+v", tc.wantID, *f)
			}
			if (f.Fix != nil) != tc.wantFix {
				t.Fatalf("finding %s Fix present = %v, want %v", tc.wantID, f.Fix != nil, tc.wantFix)
			}
			assertOnlyStatusRun(t, r, cfg.UKARDir)
		})
	}
}

func TestRunDoctorChecks_HealthySchemaReportsNothing(t *testing.T) {
	priorInstallHome(t)
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	r := &fakeRunner{runOut: "version=148 dirty=false latest=148 known=true"}

	report := RunDoctorChecks(cfg, r)

	if len(report.Findings) != 0 {
		t.Fatalf("Findings = %+v, want none for a current, clean schema", report.Findings)
	}
	assertOnlyStatusRun(t, r, cfg.UKARDir)
}

func TestRunDoctorChecks_UnrunnableProbeReportsNoFinding(t *testing.T) {
	priorInstallHome(t)
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	r := &fakeRunner{runErr: errors.New("connection refused")}

	report := RunDoctorChecks(cfg, r)

	if len(report.Findings) != 0 {
		t.Fatalf("Findings = %+v, want none when the probe cannot run (same as the former psql detector)", report.Findings)
	}
}

func TestRunDoctorChecks_MissingMigrateBinaryDoesNotRunAnything(t *testing.T) {
	priorInstallHome(t)
	r := &fakeRunner{runOut: "version=0 dirty=false latest=148 known=false"}

	report := RunDoctorChecks(Config{UKARDir: t.TempDir()}, r)

	if len(report.Findings) != 0 || len(r.runs) != 0 {
		t.Fatalf("Findings = %+v, runs = %v, want neither without bin/ukar-migrate", report.Findings, r.runs)
	}
}

func TestRunDoctorChecks_BehindFixRunsUp(t *testing.T) {
	priorInstallHome(t)
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	r := &fakeRunner{runOut: "version=100 dirty=false latest=148 known=true"}

	f := findingByID(RunDoctorChecks(cfg, r), "migration-behind")
	if f == nil || f.Fix == nil {
		t.Fatalf("want a migration-behind finding with a Fix, got %+v", f)
	}
	r.runs = nil
	if _, err := f.Fix(cfg, r); err != nil {
		t.Fatalf("Fix: %v", err)
	}
	bin := filepath.Join(cfg.UKARDir, "bin", migrateBinaryName())
	if len(r.runs) != 1 || r.runs[0][0] != bin || r.runs[0][1] != "up" {
		t.Fatalf("Fix ran %v, want exactly [[%s up]]", r.runs, bin)
	}
}
