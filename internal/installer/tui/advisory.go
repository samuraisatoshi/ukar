package tui

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer"
	"github.com/samuraisatoshi/ukar/internal/installer/i18n"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// advisoryOption is one of the two choices offered when BuildPlan's caller
// detected a low-resource host (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY).
type advisoryOption struct {
	label, detail string
}

func advisoryOptions() []advisoryOption {
	return []advisoryOption{
		{i18n.T(i18n.KeyLowResourceOptCloudLabel), i18n.T(i18n.KeyLowResourceOptCloudDetail)},
		{i18n.T(i18n.KeyLowResourceOptSkipLabel), i18n.T(i18n.KeyLowResourceOptSkipDetail)},
	}
}

// updateLowResourceAdvisory handles the choice screen shown only when the
// caller passed a non-empty lowResourceReason to New.
func (m Model) updateLowResourceAdvisory(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c", "esc":
		m.quitting = true
		return m, tea.Quit

	case "up", "k":
		if m.advisoryCursor > 0 {
			m.advisoryCursor--
		}

	case "down", "j":
		if m.advisoryCursor < len(advisoryOptions())-1 {
			m.advisoryCursor++
		}

	case "enter", " ":
		if m.advisoryCursor == 0 {
			// "Use Ollama Cloud" — needs an API key before we can proceed.
			ti := textinput.New()
			ti.Placeholder = "sk-..."
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '•'
			ti.Focus()
			ti.CharLimit = 256
			ti.Width = 60
			m.cloudKeyInput = ti
			m.phase = phaseOllamaCloudKey
			return m, textinput.Blink
		}
		// "Skip local Ollama": rebuild the dependency plan without Ollama.
		m.cfg.SkipLocalOllama = true
		m.refreshDeps()
		m.phase = phaseSelect
	}
	return m, nil
}

func (m Model) viewLowResourceAdvisory() string {
	var b strings.Builder
	b.WriteString(styleTitle.Render(i18n.T(i18n.KeyLowResourceAdvisoryTitle)) + "\n")
	b.WriteString(styleHint.Render(fmt.Sprintf(i18n.T(i18n.KeyLowResourceDetectedDetail), m.lowResourceReason)) + "\n\n")
	b.WriteString(styleSection.Render(i18n.T(i18n.KeyLowResourceAdvisoryBody)) + "\n\n")
	for i, opt := range advisoryOptions() {
		cursor, radio := "  ", "( )"
		label := stylePending.Render(opt.label)
		if i == m.advisoryCursor {
			cursor = styleSection.Render("▸ ")
			radio = styleSection.Render("(•)")
			label = opt.label
		}
		b.WriteString(fmt.Sprintf("%s%s %s\n", cursor, radio, label))
		if i == m.advisoryCursor {
			b.WriteString(styleDetail.Render(opt.detail) + "\n")
		}
	}
	b.WriteString("\n" + styleKey.Render(i18n.T(i18n.KeyTuiCLIHint)) + "\n")
	return b.String()
}

// updateOllamaCloudKey handles the API-key text input shown after choosing
// "Use Ollama Cloud" in the advisory screen.
func (m Model) updateOllamaCloudKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		// Cancel back to the advisory screen rather than quitting outright —
		// the user may just want to pick "skip" instead.
		m.phase = phaseLowResourceAdvisory
		return m, nil

	case "ctrl+c":
		m.quitting = true
		return m, tea.Quit

	case "enter":
		key := strings.TrimSpace(m.cloudKeyInput.Value())
		if key == "" {
			// Empty submit does nothing — Esc is the explicit way out.
			return m, nil
		}
		if _, err := installer.WriteOllamaCloudCredential(m.cfg.UKARDir, key); err != nil {
			m.cloudKeyErr = err.Error()
			return m, nil
		}
		m.cfg.OllamaCloudAPIKey = key
		m.refreshDeps()
		m.phase = phaseSelect
		return m, nil
	}

	var cmd tea.Cmd
	m.cloudKeyInput, cmd = m.cloudKeyInput.Update(msg)
	return m, cmd
}

func (m Model) viewOllamaCloudKey() string {
	var b strings.Builder
	b.WriteString(styleTitle.Render(i18n.T(i18n.KeyLowResourceAdvisoryTitle)) + "\n")
	b.WriteString(styleSection.Render(i18n.T(i18n.KeyLowResourceCloudKeyPrompt)) + "\n\n")
	b.WriteString(m.cloudKeyInput.View() + "\n\n")
	if m.cloudKeyErr != "" {
		b.WriteString(styleFailed.Render(m.cloudKeyErr) + "\n\n")
	}
	b.WriteString(styleKey.Render(i18n.T(i18n.KeyLowResourceCloudKeyHint)) + "\n")
	return b.String()
}
