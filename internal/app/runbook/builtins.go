package runbookapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// BuiltinRunbooks returns the runbooks UKAR ships with. They encode privileged
// local sequences the agent may author but only the human should execute.
func BuiltinRunbooks(workspaceID string) []runbook.Runbook {
	return []runbook.Runbook{
		{
			ID:          "ukar-core-redeploy",
			WorkspaceID: workspaceID,
			Title:       "Rebuild, sign and restart ukar-core (launchd)",
			Description: "Recompiles dist/ukar-core, code-signs it (macOS hang fix), then restarts the " +
				"launchd-managed singleton via launchctl kickstart — order avoids the codesign/mtime trap. " +
				"NEVER restart with a background ./dev/run.sh: it competes with launchd's KeepAlive and " +
				"triggers a respawn/rebuild storm.",
			Steps: []runbook.Step{
				{
					Description: "Rebuild the binary from current source",
					Command:     "go build -mod=mod -trimpath -o dist/ukar-core ./cmd/ukar-core/...",
					Target:      runbook.TargetLocal,
					TimeoutSec:  600,
				},
				{
					Description: "Code-sign the fresh binary (macOS first-exec hang fix)",
					Command:     "codesign --force --sign - dist/ukar-core",
					Target:      runbook.TargetLocal,
					TimeoutSec:  120,
				},
				{
					Description: "Restart the launchd-managed singleton (no race)",
					Command:     "launchctl kickstart -k gui/$(id -u)/dev.ukar.core && sleep 2 && echo restarted",
					Target:      runbook.TargetLocal,
					Confirm:     true,
					TimeoutSec:  60,
				},
			},
		},
		{
			ID:          "gcloud-adc-setup",
			WorkspaceID: workspaceID,
			Title:       "Set up GCP Application Default Credentials",
			Description: "Runs the interactive gcloud ADC login in the user's shell so live-GCP " +
				"tools work (CD-1140). The human authenticates with their own credentials; the " +
				"agent never handles credentials. Pass --param project=<id> to also set the project.",
			Steps: []runbook.Step{
				{
					Description: "Authenticate Application Default Credentials (opens browser)",
					Command:     "gcloud auth application-default login",
					Target:      runbook.TargetLocal,
					Interactive: true,
					TimeoutSec:  300,
					Expected:    "Credentials saved",
				},
				{
					Description: "Set the active gcloud project",
					Command:     "gcloud config set project {{project}}",
					Target:      runbook.TargetLocal,
					Requires:    []string{"project"},
					TimeoutSec:  30,
				},
			},
		},
	}
}

// SeedBuiltins upserts the built-in runbooks for a workspace. It is idempotent
// (Register is a versioned upsert) and safe to call on every boot.
func (s *Service) SeedBuiltins(ctx context.Context, workspaceID string) error {
	for _, rb := range BuiltinRunbooks(workspaceID) {
		if _, err := s.Register(ctx, rb); err != nil {
			return fmt.Errorf("runbook_service: seed builtin %q: %w", rb.ID, err)
		}
	}
	return nil
}
