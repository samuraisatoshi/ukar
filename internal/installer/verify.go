package installer

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// Verify runs the post-install sanity checks and returns a human summary. It fails on anything that leaves
// UKAR unusable, including an unreachable or unhealthy database; degraded-but-functional states only warn.
func Verify(cfg Config, r Runner) (string, error) {
	var lines []string
	var fatal []string
	migrateMissing := false

	// 1. Core binaries shipped and executable.
	for _, bin := range []string{coreBinaryName(), migrateBinaryName()} {
		p := filepath.Join(cfg.UKARDir, "bin", bin)
		if _, err := os.Stat(p); err != nil {
			fatal = append(fatal, fmt.Sprintf(i18n.T(i18n.KeyBinMissingTemplate), bin))
			migrateMissing = migrateMissing || bin == migrateBinaryName()
			continue
		}
		lines = append(lines, i18n.T(i18n.KeyBinOKPrefix)+bin)
	}

	// 2. Claude config integrity: every registered UKAR reference must exist.
	if issues := checkClaudeRefs(); len(issues) > 0 {
		fatal = append(fatal, issues...)
	} else {
		lines = append(lines, i18n.T(i18n.KeyClaudeConfigOK))
	}

	// 3. PostgreSQL reachable and schema healthy: fatal otherwise, ukar-core cannot run without it.
	if !migrateMissing {
		if ok, problem := checkMigrationHealth(cfg, r); problem != "" {
			fatal = append(fatal, problem)
		} else {
			lines = append(lines, ok)
		}
	}

	// 4. AI provider readiness (checks the selected provider, not hardcoded Ollama).
	lines = append(lines, checkAIProvider(cfg, r))

	// 5. Git identity — UKAR commits per card; without it git operations fail.
	lines = append(lines, checkGitIdentity(r))

	// 6. Setup steps that are interactive by nature — instruct, never silent.
	lines = append(lines, nextStepLines(cfg, r)...)

	summary := strings.Join(lines, "\n")
	if len(fatal) > 0 {
		return summary, fmt.Errorf(i18n.T(i18n.KeyVerifyFailedTemplate), strings.Join(fatal, "; "))
	}
	return summary, nil
}

func checkAIProvider(cfg Config, r Runner) string {
	provID := strings.ToLower(strings.TrimSpace(cfg.AIProvider))
	if provID == "" || provID == "auto" || provID == "ollama" {
		if ollamaResponds(2 * time.Second) {
			return i18n.T(i18n.KeyOllamaRespondingOK)
		}
		return i18n.T(i18n.KeyOllamaUnavailableWarn)
	}
	opt, ok := FindAIProvider(provID)
	if !ok {
		return fmt.Sprintf("⚠ Unknown AI provider %q", provID)
	}
	switch opt.Kind {
	case "openai_compat":
		if magnitudeResponds(2 * time.Second) {
			return fmt.Sprintf("✓ %s responding", opt.Label)
		}
		return fmt.Sprintf("⚠ %s not responding at %s", opt.Label, opt.BaseURL)
	case "cli_headless":
		if r.LookPath(opt.CLIBinary) {
			return fmt.Sprintf("✓ %s CLI available (%s)", opt.Label, opt.CLIBinary)
		}
		return fmt.Sprintf("⚠ %s CLI (%s) not found on PATH", opt.Label, opt.CLIBinary)
	default:
		if strings.TrimSpace(cfg.AIAPIKey) != "" || strings.TrimSpace(os.Getenv(opt.APIKeyEnv)) != "" {
			return fmt.Sprintf("✓ %s configured (%s)", opt.Label, opt.APIKeyEnv)
		}
		return fmt.Sprintf("⚠ %s selected — set %s in ~/.ukar/env", opt.Label, opt.APIKeyEnv)
	}
}

func checkGitIdentity(r Runner) string {
	if !r.LookPath("git") {
		return i18n.T(i18n.KeyGitMissingWarn)
	}
	name, _ := r.Run("git", "config", "--global", "user.name")
	email, _ := r.Run("git", "config", "--global", "user.email")
	if strings.TrimSpace(name) == "" || strings.TrimSpace(email) == "" {
		return i18n.T(i18n.KeyGitIdentityNotConfiguredWarn)
	}
	return fmt.Sprintf(i18n.T(i18n.KeyGitIdentityOKTemplate), strings.TrimSpace(name))
}

// nextStepLines lists the finishing steps the wizard cannot do for the user
// (interactive logins, restart of the MCP host).
func nextStepLines(cfg Config, r Runner) []string {
	var lines []string
	if TargetIncludesClaude(cfg.CLITarget) && r.LookPath("claude") {
		lines = append(lines, i18n.T(i18n.KeyNextStepClaudeLogin))
	}
	if TargetIncludesOpencode(cfg.CLITarget) && r.LookPath("opencode") {
		lines = append(lines, i18n.T(i18n.KeyNextStepOpencodeLogin))
	}
	lines = append(lines,
		i18n.T(i18n.KeyNextStepStartCore),
		i18n.T(i18n.KeyNextStepRestartCLI))
	return lines
}

// RunMigrationsStatus runs the read-only `ukar-migrate status` against the canonical DSN and returns its
// single `version=... dirty=... latest=... known=...` line (see ParseMigrationStatus).
func RunMigrationsStatus(cfg Config, r Runner) (string, error) {
	return runMigrationsStatusDSN(cfg, r, defaultPgDSN)
}

func runMigrationsStatusDSN(cfg Config, r Runner, dsn string) (string, error) {
	bin := filepath.Join(cfg.UKARDir, "bin", migrateBinaryName())
	if _, err := os.Stat(bin); err != nil {
		return "", errors.New(i18n.T(i18n.KeyMigrateBinMissingShort))
	}
	restore := scopedEnv(map[string]string{"UKAR_PG_DSN": dsn})
	defer restore()
	return r.Run(bin, "status")
}

// checkClaudeRefs inspects ~/.claude/settings.json for UKAR-managed entries
// whose command references a file that does not exist (the exact failure mode
// users hit with v0.4.0 packages).
func checkClaudeRefs() []string {
	path, err := claudeSettingsPath()
	if err != nil {
		slog.Debug("installer verify: no ~/.claude/settings.json path, no ref check", "error", err)
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil // no settings file — nothing registered, nothing broken
	}
	var doc struct {
		Hooks map[string][]struct {
			UKAR   bool `json:"_ukar"`
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
		StatusLine *struct {
			UKAR     bool   `json:"_ukar"`
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return []string{fmt.Sprintf(i18n.T(i18n.KeyInvalidJSONTemplate), path)}
	}

	var issues []string
	for _, entries := range doc.Hooks {
		for _, e := range entries {
			if !e.UKAR {
				continue
			}
			for _, h := range e.Hooks {
				if f := scriptPathFromCommand(h.Command); f != "" && !fileExists(f) {
					issues = append(issues, fmt.Sprintf(i18n.T(i18n.KeyHookDanglingTemplate), f))
				}
			}
		}
	}
	if doc.StatusLine != nil && doc.StatusLine.UKAR {
		if f := scriptPathFromCommand(doc.StatusLine.Command); f != "" && !fileExists(f) {
			issues = append(issues, fmt.Sprintf(i18n.T(i18n.KeyStatuslineDanglingTemplate), f))
		}
	}
	return issues
}

// scriptPathFromCommand extracts the file argument of "node <path>" /
// "bash <path>" commands; empty for anything more complex.
func scriptPathFromCommand(cmd string) string {
	fields := strings.Fields(cmd)
	if len(fields) != 2 {
		return ""
	}
	if fields[0] != "node" && fields[0] != "bash" {
		return ""
	}
	return filepath.FromSlash(fields[1])
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func coreBinaryName() string {
	if DetectOS() == OSWindows {
		return "ukar-core.exe"
	}
	return "ukar-core"
}
