package installer

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// envWorkspacePinPrefix is the ~/.ukar/env line an install before v0.6.0 wrote.
const envWorkspacePinPrefix = "UKAR_WORKSPACE_ID="

// detectEnvWorkspacePin flags a ~/.ukar/env that pins one workspace
// (CD-WORKSPACE-GLOBAL-PIN). start-ukar.sh loads that file into ukar-core, so the
// pin becomes the boot workspace that receives every request with no workspace.
func detectEnvWorkspacePin(_ Config) *DoctorFinding {
	path, err := ukarEnvFilePath()
	if err != nil {
		slog.Debug("installer doctor: no ~/.ukar/env path, no workspace-pin finding", "error", err)
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		slog.Debug("installer doctor: cannot read ~/.ukar/env, no workspace-pin finding", "path", path, "error", err)
		return nil
	}
	if _, removed := withoutWorkspacePin(string(data)); !removed {
		return nil
	}
	return &DoctorFinding{
		ID:          "env-workspace-pin",
		Description: i18n.T(i18n.KeyDoctorEnvWorkspacePinDescription),
		Detail:      fmt.Sprintf(i18n.T(i18n.KeyDoctorEnvWorkspacePinDetailTemplate), path),
		Fix: func(_ Config, _ Runner) (string, error) {
			return removeEnvWorkspacePin(path)
		},
	}
}

// removeEnvWorkspacePin rewrites the env file without the pin line and keeps
// every other line, comment and the 0600 mode.
func removeEnvWorkspacePin(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s to remove UKAR_WORKSPACE_ID: %w", path, err)
	}
	out, removed := withoutWorkspacePin(string(data))
	if !removed {
		return "UKAR_WORKSPACE_ID is not in " + path, nil
	}
	if err := os.WriteFile(path, []byte(out), 0o600); err != nil {
		return "", fmt.Errorf("write %s without UKAR_WORKSPACE_ID: %w", path, err)
	}
	return "removed UKAR_WORKSPACE_ID from " + path + " (restart ukar-core to apply)", nil
}

// withoutWorkspacePin returns content without its UKAR_WORKSPACE_ID lines.
func withoutWorkspacePin(content string) (string, bool) {
	lines := strings.SplitAfter(content, "\n")
	kept := lines[:0]
	removed := false
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), envWorkspacePinPrefix) {
			removed = true
			continue
		}
		kept = append(kept, l)
	}
	return strings.Join(kept, ""), removed
}
