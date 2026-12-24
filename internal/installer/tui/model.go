package tui

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer"
	"github.com/samuraisatoshi/ukar/internal/installer/i18n"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type stepState struct {
	name   string
	status installer.StepStatus
	detail string
}

type stepDoneMsg struct {
	index  int
	detail string
	err    error
}

type StepDef struct {
	Name   string
	Action func() (string, error)
}

// StepBuilder turns the approved dependency selection + the wizard's final
// Config (CLITarget plus whatever the low-resource-host advisory set on
// SkipLocalOllama/OllamaCloudAPIKey) into execution steps. Takes the full
// Config, not just CLITarget, so steps like SetupEnv see the advisory's
// choice — that choice lives in m.cfg, updated mid-run, not in whatever
// Config the caller passed to New (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY).
type StepBuilder func(selected []installer.Dependency, cfg installer.Config) []StepDef

const (
	phaseCLI = iota
	phaseLowResourceAdvisory
	phaseOllamaCloudKey
	phaseSelect
	phaseRun
)

type cliOption struct {
	target string
	label  string
	detail string
}

// cliOptions are the wizard's first question: which CLI(s) the user works
// with. A function, not a package var — it must read i18n.T() after main()
// has set the locale, not at package-init time (before SetLocale runs).
func cliOptions() []cliOption {
	return []cliOption{
		{"claude", "Claude Code", i18n.T(i18n.KeyTuiCLIOptClaudeDetail)},
		{"opencode", "opencode", i18n.T(i18n.KeyTuiCLIOptOpencodeDetail)},
		{"cursor", "Cursor", i18n.T(i18n.KeyTuiCLIOptCursorDetail)},
		{"both", i18n.T(i18n.KeyTuiCLIOptBothLabel), i18n.T(i18n.KeyTuiCLIOptBothDetail)},
		{"all", i18n.T(i18n.KeyTuiCLIOptAllLabel), i18n.T(i18n.KeyTuiCLIOptAllDetail)},
	}
}

// RebuildDepsFunc rebuilds the full dependency plan for cfg — used to refresh
// the plan after the low-resource-host advisory changes cfg.SkipLocalOllama
// or cfg.OllamaCloudAPIKey (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY), since
// that plan was already built once, before the advisory ran, with neither
// field set.
type RebuildDepsFunc func(cfg installer.Config) []installer.Dependency

type Model struct {
	cfg         installer.Config
	allDeps     []installer.Dependency
	deps        []installer.Dependency
	buildSteps  StepBuilder
	rebuildDeps RebuildDepsFunc
	phase       int
	cliCursor   int
	cliTarget   string
	cursor      int
	stepDefs    []StepDef
	steps       []stepState
	current     int
	spinner     spinner.Model
	width       int
	quitting    bool
	done        bool

	// Low-resource-host advisory (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY).
	// lowResourceReason == "" means the caller's own DetectLowResourceHost
	// check found nothing to warn about — the advisory phase is skipped
	// entirely and the wizard behaves exactly as it did before this card.
	lowResourceReason string
	advisoryCursor    int
	cloudKeyInput     textinput.Model
	cloudKeyErr       string
}

// New creates the wizard: the CLI question, then (only when lowResourceReason
// is non-empty) the low-resource-host advisory, then an approval checklist
// over deps, then the step runner over buildSteps(selection, cliTarget).
// rebuildDeps is only called if the advisory phase actually runs; pass nil
// when lowResourceReason is "".
func New(cfg installer.Config, deps []installer.Dependency, buildSteps StepBuilder, lowResourceReason string, rebuildDeps RebuildDepsFunc) Model {
	s := spinner.New()
	s.Spinner = spinner.Dot

	cursor := 0
	for i, opt := range cliOptions() {
		if opt.target == cfg.CLITarget {
			cursor = i
		}
	}

	m := Model{
		cfg:               cfg,
		allDeps:           deps,
		buildSteps:        buildSteps,
		rebuildDeps:       rebuildDeps,
		phase:             phaseCLI,
		cliCursor:         cursor,
		spinner:           s,
		width:             80,
		lowResourceReason: lowResourceReason,
	}
	return m
}

// refreshDeps rebuilds m.allDeps/m.deps from the current m.cfg via
// rebuildDeps — called after the advisory phase mutates cfg.SkipLocalOllama
// or cfg.OllamaCloudAPIKey, since the deps passed into New were built before
// that choice existed.
func (m *Model) refreshDeps() {
	if m.rebuildDeps == nil {
		return
	}
	m.allDeps = m.rebuildDeps(m.cfg)
	m.deps = installer.FilterByCLITarget(append([]installer.Dependency(nil), m.allDeps...), m.cliTarget)
}

// Config returns the wizard's current configuration, including any
// SkipLocalOllama/OllamaCloudAPIKey choice made in the low-resource-host
// advisory — callers (main.go) read this back after p.Run() returns to know
// which cfg the executed steps actually ran under.
func (m Model) Config() installer.Config { return m.cfg }

func (m Model) Init() tea.Cmd {
	return nil // the wizard always opens on the CLI question
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch m.phase {
		case phaseCLI:
			return m.updateCLI(msg)
		case phaseLowResourceAdvisory:
			return m.updateLowResourceAdvisory(msg)
		case phaseOllamaCloudKey:
			return m.updateOllamaCloudKey(msg)
		case phaseSelect:
			return m.updateSelect(msg)
		}
		switch msg.String() {
		case "q", "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case stepDoneMsg:
		if msg.err != nil {
			m.steps[msg.index].status = installer.StatusFailed
			m.steps[msg.index].detail = msg.err.Error()
		} else {
			m.steps[msg.index].status = installer.StatusDone
			m.steps[msg.index].detail = msg.detail
		}

		next := msg.index + 1
		if next < len(m.steps) {
			m.current = next
			m.steps[next].status = installer.StatusRunning
			return m, m.runStep(next)
		}
		m.done = true
		return m, tea.Quit
	}

	return m, nil
}

func (m Model) View() string {
	if m.quitting && m.phase != phaseRun {
		return styleSkipped.Render(i18n.T(i18n.KeyTuiCancelled)) + "\n"
	}
	if m.phase == phaseCLI {
		return m.viewCLI()
	}
	if m.phase == phaseLowResourceAdvisory {
		return m.viewLowResourceAdvisory()
	}
	if m.phase == phaseOllamaCloudKey {
		return m.viewOllamaCloudKey()
	}
	if m.phase == phaseSelect {
		return m.viewSelect()
	}

	var b strings.Builder

	b.WriteString(styleTitle.Render(i18n.T(i18n.KeyTuiTitle)) + "\n")
	b.WriteString(styleSection.Render(fmt.Sprintf(i18n.T(i18n.KeyTuiInstallDirTemplate), m.cfg.UKARDir)) + "\n\n")

	for i, step := range m.steps {
		var icon, line string
		switch step.status {
		case installer.StatusDone:
			icon = styleDone.Render(iconDone)
			line = styleDone.Render(step.name)
		case installer.StatusFailed:
			icon = styleFailed.Render(iconFailed)
			line = styleFailed.Render(step.name)
		case installer.StatusRunning:
			icon = m.spinner.View()
			line = styleSection.Render(step.name)
		case installer.StatusSkipped:
			icon = styleSkipped.Render(iconSkipped)
			line = styleSkipped.Render(step.name)
		default:
			icon = stylePending.Render(iconPending)
			line = stylePending.Render(step.name)
		}

		b.WriteString(fmt.Sprintf("  %s  %s\n", icon, line))

		if step.detail != "" && (step.status == installer.StatusDone || step.status == installer.StatusFailed) {
			prefix := styleDetail
			if step.status == installer.StatusFailed {
				prefix = styleFailed.PaddingLeft(4)
			}
			b.WriteString(prefix.Render(step.detail) + "\n")
		}

		if i == m.current && step.status == installer.StatusRunning {
			_ = step
		}
	}

	b.WriteString("\n")

	if m.done {
		failed := 0
		for _, s := range m.steps {
			if s.status == installer.StatusFailed {
				failed++
			}
		}
		if failed == 0 {
			b.WriteString(styleDone.Render(i18n.T(i18n.KeyTuiSuccess)) + "\n")
			b.WriteString(styleDetail.Render(i18n.T(i18n.KeyTuiSuccessHint)) + "\n")
		} else {
			b.WriteString(styleFailed.Render(fmt.Sprintf(i18n.T(i18n.KeyTuiFailedTemplate), failed)) + "\n")
			b.WriteString(styleHint.Render(i18n.T(i18n.KeyTuiFailedHint)) + "\n")
		}
	} else if m.quitting {
		b.WriteString(styleSkipped.Render(i18n.T(i18n.KeyTuiCancelled)) + "\n")
	} else {
		b.WriteString(styleKey.Render(i18n.T(i18n.KeyTuiQuitHint)) + "\n")
	}

	return b.String()
}

func (m Model) runStep(index int) tea.Cmd {
	if index >= len(m.stepDefs) {
		return nil
	}
	def := m.stepDefs[index]
	return func() tea.Msg {
		detail, err := def.Action()
		return stepDoneMsg{index: index, detail: detail, err: err}
	}
}
