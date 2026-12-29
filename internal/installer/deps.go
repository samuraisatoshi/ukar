package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// BuildPlan detects the current host state and returns the wizard line items:
// every runtime dependency plus optional actions (models, background service).
// Missing items come pre-selected; installed items appear as already done.
func BuildPlan(cfg Config, r Runner) []Dependency {
	pm := DetectPkgManagerFull(r)
	models := InstalledModels(r)

	deps := []Dependency{
		{
			Key:       DepGit,
			Name:      "Git",
			Detail:    i18n.T(i18n.KeyDepGitDetail),
			Installed: r.LookPath("git"),
			Install: func(r Runner) (string, error) {
				return installPkg(r, pm, pkgIDs{
					Brew: "git", Winget: "Git.Git", Choco: "git",
					Apt: "git", Dnf: "git", Pacman: "git",
				})
			},
		},
		{
			Key:  DepPostgres,
			Name: "PostgreSQL + pgvector",
			Detail: func() string {
				if cfg.SkipLocalPostgres || (cfg.DBProvider != "" && cfg.DBProvider != "local") {
					return "skipped (BYO remote PostgreSQL configured)"
				}
				return i18n.T(i18n.KeyDepPostgresDetail)
			}(),
			Installed: cfg.SkipLocalPostgres || (cfg.DBProvider != "" && cfg.DBProvider != "local") || ukarDatabaseUsable(cfg, r),
			Install: func(r Runner) (string, error) {
				if cfg.SkipLocalPostgres || (cfg.DBProvider != "" && cfg.DBProvider != "local") {
					return "skipped (remote PostgreSQL)", nil
				}
				return InstallPostgres(cfg, r, pm)
			},
		},
		{
			Key:       DepNode,
			Name:      "Node.js LTS",
			Detail:    i18n.T(i18n.KeyDepNodeDetail),
			Installed: r.LookPath("node"),
			Install: func(r Runner) (string, error) {
				return installPkg(r, pm, pkgIDs{
					Brew: "node", Winget: "OpenJS.NodeJS.LTS", Choco: "nodejs-lts",
					Apt: "nodejs", Dnf: "nodejs", Pacman: "nodejs",
				})
			},
		},
		{
			Key:       DepClaudeCLI,
			Name:      "Claude Code CLI",
			Detail:    i18n.T(i18n.KeyDepClaudeCLIDetail),
			Installed: r.LookPath("claude"),
			Install:   func(r Runner) (string, error) { return npmInstallGlobal(r, "@anthropic-ai/claude-code") },
		},
		{
			Key:       DepOpencodeCLI,
			Name:      "opencode CLI",
			Detail:    i18n.T(i18n.KeyDepOpencodeCLIDetail),
			Installed: r.LookPath("opencode"),
			Install:   func(r Runner) (string, error) { return npmInstallGlobal(r, "opencode-ai") },
		},
		{
			Key:       DepOllama,
			Name:      "Ollama",
			Detail:    i18n.T(i18n.KeyDepOllamaDetail),
			Installed: r.LookPath("ollama") && ollamaResponds(time.Second),
			Install:   func(r Runner) (string, error) { return InstallOllama(r, pm) },
		},
		{
			Key:    DepModels,
			Name:   i18n.T(i18n.KeyDepModelsName),
			Detail: i18n.T(i18n.KeyDepModelsDetail),
			Installed: func() bool {
				if cfg.OllamaCloudAPIKey != "" {
					return hasAllCanonicalModelsExcluding(models, cloudSkippedModels)
				}
				return hasAllCanonicalModels(models)
			}(),
			Install: func(r Runner) (string, error) {
				if cfg.OllamaCloudAPIKey != "" {
					return PullModelsExcluding(r, cloudSkippedModels)
				}
				return PullModels(r)
			},
		},
		{
			Key:       DepJq,
			Name:      "jq",
			Detail:    i18n.T(i18n.KeyDepJqDetail),
			Installed: r.LookPath("jq"),
			Install: func(r Runner) (string, error) {
				return installPkg(r, pm, pkgIDs{
					Brew: "jq", Apt: "jq", Dnf: "jq", Pacman: "jq",
				})
			},
		},
		{
			// tlc-rs is the TLA+ model checker (no JVM). Only the samuraisatoshi Homebrew tap
			// ships it (macOS and Linux). ukar-core refuses a release older than 0.3.0.
			Key:       DepTLCRS,
			Name:      i18n.T(i18n.KeyDepTLCRSName),
			Detail:    i18n.T(i18n.KeyDepTLCRSDetail),
			Installed: r.LookPath("tlc-rs"),
			Install: func(r Runner) (string, error) {
				return installPkg(r, pm, pkgIDs{Brew: "samuraisatoshi/tap/tlc-rs"})
			},
		},
		{
			Key:       DepService,
			Name:      i18n.T(i18n.KeyDepServiceName),
			Detail:    i18n.T(i18n.KeyDepServiceDetail),
			Installed: false,
			Install:   func(r Runner) (string, error) { return InstallService(cfg, r) },
		},
	}

	// jq only matters where the statusline runs (bash script — never Windows).
	if DetectOS() == OSWindows {
		deps = removeDep(deps, DepJq)
	}

	// Low-resource-host advisory accepted "skip local Ollama"
	// (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY): don't even offer installing
	// Ollama or pulling models — every dependent feature falls back to
	// claude-cli headless when OLLAMA_URL is unset (buildEnvFile already
	// omits it for this cfg).
	normAI := strings.ToLower(strings.TrimSpace(cfg.AIProvider))
	if cfg.SkipLocalOllama || (normAI != "" && normAI != "auto" && normAI != "ollama") {
		deps = removeDep(deps, DepOllama)
		deps = removeDep(deps, DepModels)
	}

	for i := range deps {
		// Pre-select everything still missing, except purely optional extras.
		// DepService (background auto-start) is deliberately NOT optional here
		// (CD-INSTALLER-AUTOSTART-SERVICE-DEFAULT): leaving it unchecked by
		// default was the real cause behind ukar-core never running unless the
		// user manually started it every time — nobody ever noticed the
		// checkbox. Still individually deselectable for anyone who really
		// doesn't want a persistent service (CI, sandboxes).
		optional := deps[i].Key == DepTLCRS
		deps[i].Selected = !deps[i].Installed && !optional
	}
	// NOTE: the CLI-target filter (FilterByCLITarget) is applied by the caller —
	// the wizard asks which CLI the user works with AFTER the plan is built.
	return deps
}

// ValidCLITargets lists every value --cli/-Cli accepts. "both" keeps its
// original meaning (claude + opencode only — NOT claude + opencode + cursor:
// an existing install re-run with the same "both" value must never start
// writing ~/.cursor/mcp.json where it didn't before). "all" is the new value
// that includes every client, Cursor included.
var ValidCLITargets = []string{"claude", "opencode", "cursor", "both", "all"}

// IsValidCLITarget reports whether t (case/space-insensitive, "" included —
// it means the default, "claude") is one of ValidCLITargets. Callers that
// accept this as a flag value should reject anything else outright instead of
// silently falling back to "claude" (e.g. a typo like "curosr").
func IsValidCLITarget(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	if t == "" {
		return true
	}
	for _, v := range ValidCLITargets {
		if t == v {
			return true
		}
	}
	return false
}

// TargetIncludesClaude / TargetIncludesOpencode / TargetIncludesCursor
// interpret the --cli target (see ValidCLITargets; empty defaults to claude).
func TargetIncludesClaude(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	return t == "" || t == "claude" || t == "both" || t == "all"
}

func TargetIncludesOpencode(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	return t == "opencode" || t == "both" || t == "all"
}

func TargetIncludesCursor(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	return t == "cursor" || t == "all"
}

// FilterByCLITarget drops the CLI dependencies (and jq, statusline-only) that
// don't apply to the chosen CLI target.
func FilterByCLITarget(deps []Dependency, target string) []Dependency {
	if !TargetIncludesClaude(target) {
		deps = removeDep(deps, DepClaudeCLI)
		deps = removeDep(deps, DepJq)
	}
	if !TargetIncludesOpencode(target) {
		deps = removeDep(deps, DepOpencodeCLI)
	}
	return deps
}

func removeDep(deps []Dependency, key DepKey) []Dependency {
	out := deps[:0]
	for _, d := range deps {
		if d.Key != key {
			out = append(out, d)
		}
	}
	return out
}

// npmInstallGlobal installs a CLI via npm -g. On Windows a node installed
// earlier in this same run isn't on the process PATH yet, so the standard
// install location is used as fallback.
func npmInstallGlobal(r Runner, pkg string) (string, error) {
	npm := "npm"
	if !r.LookPath("npm") {
		fallback := `C:\Program Files\nodejs\npm.cmd`
		if DetectOS() == OSWindows {
			if _, err := os.Stat(fallback); err == nil {
				npm = fallback
			}
		}
		if npm == "npm" {
			return "", errors.New(i18n.T(i18n.KeyNpmUnavailable))
		}
	}
	out, err := r.Run(npm, "install", "-g", pkg)
	if err != nil {
		return out, fmt.Errorf("npm install -g %s: %w", pkg, err)
	}
	return fmt.Sprintf(i18n.T(i18n.KeyPkgInstalledTemplate), pkg), nil
}

func hasAllCanonicalModels(installed []string) bool {
	return hasAllCanonicalModelsExcluding(installed, nil)
}

// cloudSkippedModels names the canonical model(s) the low-resource-host
// advisory's Ollama Cloud choice never pulls locally — just gpt-oss:20b
// today (the heavy reasoning model; embeddinggemma/llama3.2 stay local,
// they're light and Ollama Cloud's catalog isn't guaranteed to cover them).
var cloudSkippedModels = map[string]bool{"gpt-oss:20b": true}

// hasAllCanonicalModelsExcluding is hasAllCanonicalModels but treats any
// model name in skip as satisfied without checking installed.
func hasAllCanonicalModelsExcluding(installed []string, skip map[string]bool) bool {
	for _, m := range CanonicalModels {
		if skip[m] {
			continue
		}
		if len(installed) == 0 || !HasModel(installed, m) {
			return false
		}
	}
	return true
}

// InstallService delegates to the packaged scripts/install-service.js, which
// knows how to register launchd/systemd/Task Scheduler per OS. Requires node.
func InstallService(cfg Config, r Runner) (string, error) {
	script := filepath.Join(cfg.UKARDir, "scripts", "install-service.js")
	if _, err := os.Stat(script); err != nil {
		return "", errors.New(i18n.T(i18n.KeyServiceScriptMissing))
	}
	if !r.LookPath("node") {
		return "", errors.New(i18n.T(i18n.KeyServiceNodeMissing))
	}
	out, err := r.Run("node", script, "--install")
	if err != nil {
		return out, fmt.Errorf(i18n.T(i18n.KeyServiceInstallErrTemplate), err)
	}
	return firstLine(out), nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
