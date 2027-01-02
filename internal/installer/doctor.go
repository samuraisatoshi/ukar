package installer

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// DoctorFinding is one recognized breakage signature matched against a prior
// UKAR install. ID is stable and machine-matchable. Fix is the one-shot
// surgical remediation for this exact finding — nil means none is offered
// (shouldn't happen for a finding this breakage map recognizes, but callers
// must still check before invoking it). Fix is never called by RunDoctorChecks
// itself: detection is always read-only, and applying a fix always requires
// the caller to have gotten explicit confirmation first.
type DoctorFinding struct {
	ID          string
	Description string
	Detail      string
	Fix         func(cfg Config, r Runner) (string, error)
}

// DoctorReport is the result of running every known breakage signature
// against the current machine. PriorInstallDetected distinguishes "nothing
// wrong" from "nothing to check" — a fresh machine with no prior install
// has zero findings for an uninteresting reason, not because it's healthy.
type DoctorReport struct {
	PriorInstallDetected bool
	Findings             []DoctorFinding
}

// RunDoctorChecks matches a prior UKAR install against every known breakage signature (CD-INSTALLER-DOCTOR-HEADLESS-ASSIST).
// Read-only: the only command it runs is `ukar-migrate status` through r; fixes run only after the caller confirms.
func RunDoctorChecks(cfg Config, r Runner) DoctorReport {
	report := DoctorReport{PriorInstallDetected: priorInstallDetected()}
	if !report.PriorInstallDetected {
		return report
	}

	detectors := []func(Config) *DoctorFinding{
		func(c Config) *DoctorFinding { return detectMigrationState(c, r) },
		detectHardcodedWorkspaceID,
		detectEnvWorkspacePin,
		detectMissingReasoningModel,
	}
	for _, detect := range detectors {
		if f := detect(cfg); f != nil {
			report.Findings = append(report.Findings, *f)
		}
	}
	return report
}

// priorInstallDetected reports whether either of the two files a real
// install always produces already exists. Used only to decide whether
// running the breakage signatures is meaningful at all — a machine with
// neither file has never been installed, not merely "healthy".
func priorInstallDetected() bool {
	if envPath, err := ukarEnvFilePath(); err == nil {
		if _, statErr := os.Stat(envPath); statErr == nil {
			return true
		}
	}
	if claudeCfgPath, err := claudeGlobalConfigPath(); err == nil {
		if _, statErr := os.Stat(claudeCfgPath); statErr == nil {
			return true
		}
	}
	return false
}

// detectMigrationState reads the schema with the read-only `ukar-migrate status`. A probe that cannot run (binary missing,
// database unreachable) yields no finding, as the former psql check did; unreadable output is a finding.
func detectMigrationState(cfg Config, r Runner) *DoctorFinding {
	out, err := RunMigrationsStatus(cfg, r)
	if err != nil {
		slog.Debug("installer doctor: migration status probe did not run, no finding", "error", err)
		return nil
	}
	state, err := ParseMigrationStatus(out)
	if err != nil {
		return &DoctorFinding{
			ID:          "migration-status-unreadable",
			Description: i18n.T(i18n.KeyDoctorMigrationStatusUnreadableDescription),
			Detail:      fmt.Sprintf(i18n.T(i18n.KeyDoctorMigrationStatusUnreadableDetailTemplate), compactError(err.Error())),
		}
	}
	switch state.Health() {
	case MigrationDirty:
		return &DoctorFinding{
			ID:          "dirty-migration",
			Description: i18n.T(i18n.KeyDoctorDirtyMigrationDescription),
			Detail:      i18n.T(i18n.KeyDoctorDirtyMigrationDetail),
			Fix:         applyPendingMigrations,
		}
	case MigrationVersionUnknown:
		return &DoctorFinding{
			ID:          "migration-version-unknown",
			Description: i18n.T(i18n.KeyDoctorMigrationVersionUnknownDescription),
			Detail:      fmt.Sprintf(i18n.T(i18n.KeyDoctorMigrationVersionUnknownDetailTemplate), state.CurrentLabel(), state.Latest),
		}
	case MigrationBehind:
		return &DoctorFinding{
			ID:          "migration-behind",
			Description: i18n.T(i18n.KeyDoctorMigrationBehindDescription),
			Detail:      fmt.Sprintf(i18n.T(i18n.KeyDoctorMigrationBehindDetailTemplate), state.CurrentLabel(), state.Latest),
			Fix:         applyPendingMigrations,
		}
	}
	return nil
}

// applyPendingMigrations is the fix for a dirty or behind schema: `ukar-migrate up`, which also self-heals dirty.
func applyPendingMigrations(cfg Config, r Runner) (string, error) {
	return RunMigrations(cfg, r)
}

// detectHardcodedWorkspaceID flags a ~/.claude.json written by a TUI build
// from before CD-MCP-HARDCODED-WORKSPACE-ENV — those always baked a literal
// "UKAR_WORKSPACE_ID" into every MCP server's env block, which permanently
// overrides the per-session cwd-based resolution the fixed template relies
// on.
func detectHardcodedWorkspaceID(_ Config) *DoctorFinding {
	path, err := claudeGlobalConfigPath()
	if err != nil {
		slog.Debug("installer doctor: no ~/.claude.json path, no workspace-id finding", "error", err)
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		slog.Debug("installer doctor: cannot read ~/.claude.json, no workspace-id finding", "path", path, "error", err)
		return nil
	}
	if !bytes.Contains(data, []byte(`"UKAR_WORKSPACE_ID"`)) {
		return nil
	}
	return &DoctorFinding{
		ID:          "workspace-id-hardcoded",
		Description: i18n.T(i18n.KeyDoctorWorkspaceIDHardcodedDescription),
		Detail:      fmt.Sprintf(i18n.T(i18n.KeyDoctorWorkspaceIDHardcodedDetailTemplate), path),
		Fix: func(cfg Config, _ Runner) (string, error) {
			// RegisterClaudeMCP re-renders every MCP server's config/mcp.json.template
			// block wholesale and overwrites it in ~/.claude.json — the fixed
			// template has no UKAR_WORKSPACE_ID key at all, so this alone removes it.
			return RegisterClaudeMCP(cfg)
		},
	}
}

// detectMissingReasoningModel flags a ~/.ukar/env written before
// CD-INSTALLER-OLLAMA-REASONING-LOCAL-DEFAULT — without OLLAMA_REASONING_MODEL
// pinned, the SDD/TLA classifier falls back to its hardcoded Ollama Cloud
// default and every kanban.grooming-validate on a card with cardtasks 503s
// for anyone without Ollama Cloud credentials.
func detectMissingReasoningModel(_ Config) *DoctorFinding {
	path, err := ukarEnvFilePath()
	if err != nil {
		slog.Debug("installer doctor: no ~/.ukar/env path, no reasoning-model finding", "error", err)
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		slog.Debug("installer doctor: cannot read ~/.ukar/env, no reasoning-model finding", "path", path, "error", err)
		return nil
	}
	if bytes.Contains(data, []byte("OLLAMA_REASONING_MODEL=")) ||
		bytes.Contains(data, []byte("UKAR_AI_PROVIDERS_PATH=")) ||
		(bytes.Contains(data, []byte("UKAR_AI_PROVIDER=")) && !bytes.Contains(data, []byte("UKAR_AI_PROVIDER=ollama\n"))) {
		return nil
	}
	return &DoctorFinding{
		ID:          "ollama-reasoning-model-missing",
		Description: i18n.T(i18n.KeyDoctorReasoningModelMissingDescription),
		Detail:      fmt.Sprintf(i18n.T(i18n.KeyDoctorReasoningModelMissingDetailTemplate), path),
		Fix: func(_ Config, _ Runner) (string, error) {
			return PatchMissingReasoningModel()
		},
	}
}
