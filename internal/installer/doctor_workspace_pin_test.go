package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// CD-WORKSPACE-GLOBAL-PIN: an old ~/.ukar/env pin is found, and the fix removes
// only that line.
func TestRunDoctorChecks_DetectsAndRemovesTheEnvWorkspacePin(t *testing.T) {
	home := setTempHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".ukar"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	envPath := filepath.Join(home, ".ukar", "env")
	writeFileHelper(t, envPath, "# mine\nUKAR_WORKSPACE_ID=UKAR\nUKAR_PG_DSN=postgres://x\nOLLAMA_REASONING_MODEL=m\n")

	report := RunDoctorChecks(Config{}, &fakeRunner{})
	var finding *DoctorFinding
	for i := range report.Findings {
		if report.Findings[i].ID == "env-workspace-pin" {
			finding = &report.Findings[i]
		}
	}
	if finding == nil {
		t.Fatalf("Findings = %v, want env-workspace-pin", report.Findings)
	}
	if _, err := finding.Fix(Config{}, &fakeRunner{}); err != nil {
		t.Fatalf("Fix: %v", err)
	}
	got, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := "# mine\nUKAR_PG_DSN=postgres://x\nOLLAMA_REASONING_MODEL=m\n"
	if string(got) != want {
		t.Fatalf("env after fix = %q, want %q", got, want)
	}
	if hasFinding(RunDoctorChecks(Config{}, &fakeRunner{}), "env-workspace-pin") {
		t.Fatal("env-workspace-pin still found after the fix")
	}
}

// A fresh install writes no workspace pin, whatever --workspace-id says.
func TestBuildEnvFile_WritesNoWorkspacePin(t *testing.T) {
	for _, ws := range []string{"", "default", "UKAR"} {
		if got := buildEnvFile(Config{WorkspaceID: ws}); strings.Contains(got, envWorkspacePinPrefix) {
			t.Fatalf("buildEnvFile(WorkspaceID=%q) writes %s:\n%s", ws, envWorkspacePinPrefix, got)
		}
	}
}
