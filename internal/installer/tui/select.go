package tui

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer"
	"github.com/samuraisatoshi/ukar/internal/installer/i18n"

	tea "github.com/charmbracelet/bubbletea"
)

// updateCLI handles the first wizard question: which CLI(s) the user works
// with (Claude Code, opencode, or both). The choice filters the dependency
// plan and drives the registration steps.
func (m Model) updateCLI(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c", "esc":
		m.quitting = true
		return m, tea.Quit

	case "up", "k":
		if m.cliCursor > 0 {
			m.cliCursor--
		}

	case "down", "j":
		if m.cliCursor < len(cliOptions())-1 {
			m.cliCursor++
		}

	case "enter", " ":
		m.cliTarget = cliOptions()[m.cliCursor].target
		m.cfg.CLITarget = m.cliTarget
		m.deps = installer.FilterByCLITarget(append([]installer.Dependency(nil), m.allDeps...), m.cliTarget)
		if m.promptAIProvider || m.lowResourceReason != "" {
			m.phase = phaseAIProvider
		} else {
			m.phase = phaseSelect
		}
	}
	return m, nil
}

// viewCLI renders the CLI question.
func (m Model) viewCLI() string {
	var b strings.Builder
	b.WriteString(styleTitle.Render(i18n.T(i18n.KeyTuiTitle)) + "\n")
	b.WriteString(styleSection.Render(i18n.T(i18n.KeyTuiCLIQuestion)) + "\n\n")
	for i, opt := range cliOptions() {
		cursor, radio := "  ", "( )"
		label := stylePending.Render(opt.label)
		if i == m.cliCursor {
			cursor = styleSection.Render("▸ ")
			radio = styleSection.Render("(•)")
			label = opt.label
		}
		b.WriteString(fmt.Sprintf("%s%s %s\n", cursor, radio, label))
		if i == m.cliCursor {
			b.WriteString(styleDetail.Render(opt.detail) + "\n")
		}
	}
	b.WriteString("\n" + styleKey.Render(i18n.T(i18n.KeyTuiCLIHint)) + "\n")
	return b.String()
}

// updateSelect handles key events for the dependency-approval screen.
func (m Model) updateSelect(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c", "esc":
		m.quitting = true
		return m, tea.Quit

	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}

	case "down", "j":
		if m.cursor < len(m.deps)-1 {
			m.cursor++
		}

	case " ":
		if !m.deps[m.cursor].Installed {
			m.deps[m.cursor].Selected = !m.deps[m.cursor].Selected
		}

	case "a":
		all := true
		for _, d := range m.deps {
			if !d.Installed && !d.Selected {
				all = false
				break
			}
		}
		for i := range m.deps {
			if !m.deps[i].Installed {
				m.deps[i].Selected = !all
			}
		}

	case "enter":
		return m.startRun()
	}
	return m, nil
}

// startRun freezes the selection, builds the execution steps and switches to
// the progress phase.
func (m Model) startRun() (tea.Model, tea.Cmd) {
	var selected []installer.Dependency
	for _, d := range m.deps {
		if d.Selected && !d.Installed {
			selected = append(selected, d)
		}
	}
	m.stepDefs = m.buildSteps(selected, m.cfg)
	m.steps = make([]stepState, len(m.stepDefs))
	for i, d := range m.stepDefs {
		m.steps[i] = stepState{name: d.Name, status: installer.StatusPending}
	}
	m.phase = phaseRun
	if len(m.stepDefs) == 0 {
		m.done = true
		return m, tea.Quit
	}
	m.steps[0].status = installer.StatusRunning
	return m, tea.Batch(m.spinner.Tick, m.runStep(0))
}

// viewSelect renders the approval checklist.
func (m Model) viewSelect() string {
	var b strings.Builder

	b.WriteString(styleTitle.Render(i18n.T(i18n.KeyTuiDepsTitle)) + "\n")
	b.WriteString(styleSection.Render(i18n.T(i18n.KeyTuiDepsApprove)) + "\n\n")

	for i, d := range m.deps {
		cursor := "  "
		if i == m.cursor {
			cursor = styleSection.Render("▸ ")
		}
		var box, name string
		switch {
		case d.Installed:
			box = styleDone.Render("[✓]")
			name = styleDone.Render(d.Name)
			if d.Version != "" {
				name += styleDetail.Render(" " + d.Version)
			} else {
				name += stylePending.Render(i18n.T(i18n.KeyTuiAlreadyInstalled))
			}
		case d.Selected:
			box = styleSection.Render("[x]")
			name = d.Name
		default:
			box = stylePending.Render("[ ]")
			name = stylePending.Render(d.Name)
		}
		b.WriteString(fmt.Sprintf("%s%s %s\n", cursor, box, name))
		if i == m.cursor && d.Detail != "" {
			b.WriteString(styleDetail.Render(d.Detail) + "\n")
		}
	}

	count := 0
	for _, d := range m.deps {
		if d.Selected && !d.Installed {
			count++
		}
	}
	b.WriteString("\n")
	b.WriteString(styleKey.Render(fmt.Sprintf(i18n.T(i18n.KeyTuiDepsHintTemplate), count)) + "\n")
	return b.String()
}
