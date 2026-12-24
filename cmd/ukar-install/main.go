package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer"
	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
	"github.com/samuraisatoshi/ukar/internal/installer/tui"

	tea "github.com/charmbracelet/bubbletea"
)

var version = "dev"

func main() {
	// Locale: detected from the OS first (so flag --help itself prints in the
	// right language), then overridden by --lang if the user passed one.
	// Unsupported/unparseable values fall back to en-US (i18n.ParseLocale),
	// never an error — this only ever changes which strings print.
	i18n.SetLocale(i18n.DetectLocale())

	var (
		ukarDir      = flag.String("ukar-dir", "", i18n.T(i18n.KeyFlagUKARDir))
		workspaceID = flag.String("workspace-id", "default", i18n.T(i18n.KeyFlagWorkspaceID))
		cliTarget   = flag.String("cli", "claude", i18n.T(i18n.KeyFlagCLI))
		assumeYes   = flag.Bool("yes", false, i18n.T(i18n.KeyFlagYes))
		showVersion = flag.Bool("version", false, i18n.T(i18n.KeyFlagVersion))
		lang        = flag.String("lang", "", i18n.T(i18n.KeyFlagLang))
		doctor      = flag.Bool("doctor", false, i18n.T(i18n.KeyFlagDoctor))
	)
	flag.Parse()

	if *lang != "" {
		i18n.SetLocale(i18n.ParseLocale(*lang))
	}

	// Reject an unknown --cli value outright instead of silently falling back
	// to "claude" (CD-INSTALLER-CURSOR-GOVERNANCE-PARITY) — a typo like
	// "curosr" used to install claude-only with no indication anything was
	// wrong.
	if !installer.IsValidCLITarget(*cliTarget) {
		fmt.Fprintf(os.Stderr, i18n.T(i18n.KeyErrorInvalidCLITargetTemplate), *cliTarget)
		os.Exit(1)
	}

	if *showVersion {
		fmt.Printf("ukar-install %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		os.Exit(0)
	}

	// Relocate before anything else is registered (CD-INSTALLER-RELOCATE-CANONICAL-DIR):
	// defaultUKARDir() is wherever this binary happens to be running from —
	// often an extraction of a downloaded archive (Downloads, Desktop, ...).
	// Everything the installer persists (hooks, MCP config, UKAR_CORE_REPO)
	// uses an absolute path, so anchoring it there means the whole install
	// breaks the day that folder gets cleaned up. --ukar-dir, if given,
	// overrides the destination (not just the source) — it still relocates,
	// just to wherever the user asked for instead of the default.
	sourceDir := defaultUKARDir()
	destDir := *ukarDir
	if destDir == "" {
		canonical, err := installer.CanonicalInstallDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, i18n.T(i18n.KeyErrorPrefix), err)
			os.Exit(1)
		}
		destDir = canonical
	}
	relocated, err := installer.RelocateInstall(sourceDir, destDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, i18n.T(i18n.KeyErrorPrefix), err)
		os.Exit(1)
	}
	if relocated {
		fmt.Printf(i18n.T(i18n.KeyRelocatedNoticeTemplate), sourceDir, destDir)
	}

	cfg := installer.Config{
		UKARDir:      destDir,
		WorkspaceID: *workspaceID,
		Version:     version,
		CLITarget:   *cliTarget,
	}

	runner := installer.ExecRunner{}

	if *doctor {
		if err := runDoctor(cfg, runner); err != nil {
			fmt.Fprintf(os.Stderr, i18n.T(i18n.KeyErrorPrefix), err)
			os.Exit(1)
		}
		if relocated {
			maybeOfferRemoveSource(sourceDir)
		}
		return
	}

	// Low-resource-host advisory (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY):
	// Windows + <=16GB RAM + no dedicated GPU is a poor fit for running
	// gpt-oss:20b locally via Ollama. Detection failures/non-Windows hosts
	// always report degraded=false — this never blocks or slows down a
	// healthy install.
	degraded, lowResourceReason := installer.DetectLowResourceHost(runner)
	if degraded && *assumeYes {
		// --yes can't prompt for an Ollama Cloud API key interactively.
		// Respect a credential the user already placed manually (e.g. for a
		// re-run or a provisioning script that wrote it ahead of time);
		// otherwise the safe default is to skip local Ollama entirely and
		// rely on the claude-cli headless fallback everywhere Ollama would
		// have been used.
		if existingKey, _, existingKeyErr := installer.ReadOllamaCloudCredential(destDir); existingKeyErr == nil {
			cfg.OllamaCloudAPIKey = existingKey
		} else {
			cfg.SkipLocalOllama = true
			fmt.Printf(i18n.T(i18n.KeyLowResourceYesModeWarning)+"\n", lowResourceReason, destDir)
		}
	}

	deps := installer.BuildPlan(cfg, runner)
	builder := func(selected []installer.Dependency, c installer.Config) []tui.StepDef {
		return buildSteps(c, runner, selected)
	}

	if *assumeYes {
		// Unattended mode: the CLI question is answered by --cli (default
		// claude). Honors the plan's defaults — every missing dependency BuildPlan
		// pre-selected, which includes the background service
		// (CD-INSTALLER-AUTOSTART-SERVICE-DEFAULT) but never JRE, the one
		// genuinely optional extra that still needs explicit wizard approval.
		var all []installer.Dependency
		for _, d := range installer.FilterByCLITarget(deps, cfg.CLITarget) {
			if !d.Installed && d.Selected {
				all = append(all, d)
			}
		}
		if err := runPlain(builder(all, cfg)); err != nil {
			fmt.Fprintf(os.Stderr, i18n.T(i18n.KeyErrorPrefix), err)
			os.Exit(1)
		}
		// --yes is unattended — never remove sourceDir without someone there
		// to confirm it (AC3). It just stays around; nothing breaks from
		// that, it's only extra disk space.
		return
	}

	rebuildDeps := func(c installer.Config) []installer.Dependency {
		return installer.BuildPlan(c, runner)
	}
	m := tui.New(cfg, deps, builder, lowResourceReason, rebuildDeps)
	p := tea.NewProgram(m, tea.WithAltScreen())
	final, err := p.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, i18n.T(i18n.KeyErrorPrefix), err)
		os.Exit(1)
	}
	if fm, ok := final.(tui.Model); ok {
		cfg = fm.Config()
	}

	if relocated {
		maybeOfferRemoveSource(sourceDir)
	}
}

// buildSteps assembles the full install pipeline: fixed setup steps, the
// user-approved dependency installs, CLI registration and final verification.
func buildSteps(cfg installer.Config, r installer.Runner, selected []installer.Dependency) []tui.StepDef {
	steps := []tui.StepDef{
		{
			Name: i18n.T(i18n.KeyStepCheckPrereqs),
			Action: func() (string, error) {
				summary, err := installer.CheckPrereqs()
				if err != nil {
					return "", err
				}
				var lines []string
				for _, item := range summary.Items {
					switch {
					case item.Available && item.Version != "":
						lines = append(lines, fmt.Sprintf("%s %s", item.Name, item.Version))
					case item.Available:
						lines = append(lines, fmt.Sprintf(i18n.T(i18n.KeyPrereqOKTemplate), item.Name))
					default:
						lines = append(lines, fmt.Sprintf(i18n.T(i18n.KeyPrereqMissingTemplate), item.Name, item.Hint))
					}
				}
				return strings.Join(lines, "\n"), nil
			},
		},
	}

	for _, dep := range selected {
		d := dep
		steps = append(steps, tui.StepDef{
			Name:   fmt.Sprintf(i18n.T(i18n.KeyStepInstallPrefix), d.Name),
			Action: func() (string, error) { return d.Install(r) },
		})
	}

	steps = append(steps,
		tui.StepDef{
			Name: i18n.T(i18n.KeyStepSetupEnv),
			Action: func() (string, error) {
				if err := installer.SetupEnv(cfg); err != nil {
					return "", err
				}
				return i18n.T(i18n.KeyEnvCreated), nil
			},
		},
	)

	if installer.TargetIncludesClaude(cfg.CLITarget) {
		steps = append(steps,
			tui.StepDef{
				Name:   i18n.T(i18n.KeyStepRegisterClaudeMCP),
				Action: func() (string, error) { return installer.RegisterClaudeMCP(cfg) },
			},
			tui.StepDef{
				Name:   i18n.T(i18n.KeyStepRegisterClaudeHooks),
				Action: func() (string, error) { return installer.RegisterClaudeHooks(cfg, r) },
			},
			tui.StepDef{
				Name:   i18n.T(i18n.KeyStepRegisterStatusline),
				Action: func() (string, error) { return installer.RegisterStatusline(cfg, r) },
			},
		)
	}
	if installer.TargetIncludesOpencode(cfg.CLITarget) {
		steps = append(steps,
			tui.StepDef{
				Name:   i18n.T(i18n.KeyStepRegisterOpencodeMCP),
				Action: func() (string, error) { return installer.RegisterOpencode(cfg) },
			},
			tui.StepDef{
				Name:   i18n.T(i18n.KeyStepRegisterOpencodePlugin),
				Action: func() (string, error) { return installer.RegisterOpencodePlugin(cfg, r) },
			},
		)
	}
	if installer.TargetIncludesCursor(cfg.CLITarget) {
		steps = append(steps,
			tui.StepDef{
				Name:   i18n.T(i18n.KeyStepRegisterCursorMCP),
				Action: func() (string, error) { return installer.RegisterCursorMCP(cfg) },
			},
		)
	}

	steps = append(steps, tui.StepDef{
		Name:   i18n.T(i18n.KeyStepVerify),
		Action: func() (string, error) { return installer.Verify(cfg, r) },
	})
	return steps
}

// runPlain executes steps sequentially with line output — used by --yes so
// unattended installs work without a TTY (CI, provisioning scripts, Windows
// terminals without ANSI alt-screen support).
func runPlain(steps []tui.StepDef) error {
	failures := 0
	for i, s := range steps {
		fmt.Printf(i18n.T(i18n.KeyRunPlainStepTemplate), i+1, len(steps), s.Name)
		detail, err := s.Action()
		if err != nil {
			failures++
			fmt.Printf(i18n.T(i18n.KeyRunPlainFailTemplate), err)
			continue
		}
		if detail != "" {
			for _, line := range strings.Split(detail, "\n") {
				fmt.Printf("  %s\n", line)
			}
		}
		fmt.Print(i18n.T(i18n.KeyRunPlainOK))
	}
	if failures > 0 {
		return fmt.Errorf(i18n.T(i18n.KeyRunPlainSummaryFailedTemplate), failures)
	}
	fmt.Println(i18n.T(i18n.KeyRunPlainSuccess))
	return nil
}

func defaultUKARDir() string {
	ex, err := os.Executable()
	if err != nil {
		return "."
	}
	// bin/ukar-install → parent dir is the UKAR install root
	return filepath.Dir(filepath.Dir(ex))
}
