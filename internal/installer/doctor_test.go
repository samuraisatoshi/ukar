package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunDoctorChecks_NoPriorInstallSkipsEverything(t *testing.T) {
	setTempHome(t)

	report := RunDoctorChecks(Config{}, &fakeRunner{})

	if report.PriorInstallDetected {
		t.Fatalf("PriorInstallDetected = true on a machine with neither ~/.ukar/env nor ~/.claude.json")
	}
	if len(report.Findings) != 0 {
		t.Fatalf("Findings = %v, want none when no prior install was detected", report.Findings)
	}
}

func TestRunDoctorChecks_DetectsHardcodedWorkspaceID(t *testing.T) {
	home := setTempHome(t)
	writeFileHelper(t, filepath.Join(home, ".claude.json"), `{
  "mcpServers": {
    "ukar-kanban": {
      "command": "node",
      "env": {"UKAR_WORKSPACE_ID": "default"}
    }
  }
}`)

	report := RunDoctorChecks(Config{}, &fakeRunner{})

	if !report.PriorInstallDetected {
		t.Fatalf("PriorInstallDetected = false, want true (~/.claude.json exists)")
	}
	if !hasFinding(report, "workspace-id-hardcoded") {
		t.Fatalf("Findings = %v, want workspace-id-hardcoded", report.Findings)
	}
}

func TestRunDoctorChecks_DetectsMissingReasoningModel(t *testing.T) {
	home := setTempHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".ukar"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(home, ".ukar", "env"), "UKAR_WORKSPACE_ID=default\nUKAR_PG_DSN=postgres://ukar:ukar@localhost:5432/ukar\n")

	report := RunDoctorChecks(Config{}, &fakeRunner{})

	if !report.PriorInstallDetected {
		t.Fatalf("PriorInstallDetected = false, want true (~/.ukar/env exists)")
	}
	if !hasFinding(report, "ollama-reasoning-model-missing") {
		t.Fatalf("Findings = %v, want ollama-reasoning-model-missing", report.Findings)
	}
}

func TestRunDoctorChecks_NoFindingsOnAHealthyInstall(t *testing.T) {
	home := setTempHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".ukar"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(home, ".ukar", "env"),
		"UKAR_PG_DSN=postgres://ukar:ukar@localhost:5432/ukar\nOLLAMA_REASONING_MODEL=gpt-oss:20b\n")
	writeFileHelper(t, filepath.Join(home, ".claude.json"), `{
  "mcpServers": {
    "ukar-kanban": {"command": "node", "env": {}}
  }
}`)

	report := RunDoctorChecks(Config{UKARDir: stubMigrateUKARDir(t)}, &fakeRunner{runOut: "version=148 dirty=false latest=148 known=true"})

	if !report.PriorInstallDetected {
		t.Fatalf("PriorInstallDetected = false, want true")
	}
	if len(report.Findings) != 0 {
		t.Fatalf("unexpected findings on a healthy install: %+v", report.Findings)
	}
}

func hasFinding(report DoctorReport, id string) bool {
	for _, f := range report.Findings {
		if f.ID == id {
			return true
		}
	}
	return false
}

func writeFileHelper(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("writeFile(%s): %v", path, err)
	}
}

func TestPatchMissingReasoningModel_AppendsWithoutLosingExistingContent(t *testing.T) {
	home := setTempHome(t)
	envDir := filepath.Join(home, ".ukar")
	if err := os.MkdirAll(envDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	envPath := filepath.Join(envDir, "env")
	original := "UKAR_WORKSPACE_ID=my-custom-ws\nUKAR_PG_DSN=postgres://custom@host/db\n# a user comment I wrote myself\n"
	writeFileHelper(t, envPath, original)

	msg, err := PatchMissingReasoningModel()
	if err != nil {
		t.Fatalf("PatchMissingReasoningModel: %v", err)
	}
	if msg == "" {
		t.Fatalf("expected a non-empty confirmation message")
	}

	got, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read patched file: %v", err)
	}
	gotStr := string(got)
	if !strings.Contains(gotStr, "UKAR_WORKSPACE_ID=my-custom-ws") {
		t.Fatalf("patch lost existing content: %q", gotStr)
	}
	if !strings.Contains(gotStr, "# a user comment I wrote myself") {
		t.Fatalf("patch lost existing user comment: %q", gotStr)
	}
	if !strings.Contains(gotStr, "OLLAMA_REASONING_MODEL=gpt-oss:20b") {
		t.Fatalf("patch did not add the pin: %q", gotStr)
	}
}

func TestPatchMissingReasoningModel_IdempotentWhenAlreadyPresent(t *testing.T) {
	home := setTempHome(t)
	envDir := filepath.Join(home, ".ukar")
	if err := os.MkdirAll(envDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	envPath := filepath.Join(envDir, "env")
	original := "UKAR_WORKSPACE_ID=default\nOLLAMA_REASONING_MODEL=gpt-oss:20b-cloud\n"
	writeFileHelper(t, envPath, original)

	if _, err := PatchMissingReasoningModel(); err != nil {
		t.Fatalf("PatchMissingReasoningModel: %v", err)
	}

	got, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(got) != original {
		t.Fatalf("file changed when OLLAMA_REASONING_MODEL was already present: got %q, want unchanged %q", got, original)
	}
}

func TestRunDoctorChecks_SkipsReasoningPinForNonOllamaProvider(t *testing.T) {
	home := setTempHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".ukar"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(home, ".ukar", "env"), "UKAR_PG_DSN=postgres://ukar:ukar@localhost:5432/ukar\nUKAR_AI_PROVIDER=grok-bot\n")
	report := RunDoctorChecks(Config{}, &fakeRunner{})
	if hasFinding(report, "ollama-reasoning-model-missing") {
		t.Fatalf("must not flag ollama-reasoning-model-missing when UKAR_AI_PROVIDER=grok-bot: %+v", report.Findings)
	}
}
