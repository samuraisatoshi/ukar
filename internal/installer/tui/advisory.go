package tui

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer"
	"github.com/samuraisatoshi/ukar/internal/installer/i18n"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

func aiProviderCategoryLabel(cat string) string {
	switch cat {
	case "local":
		return "Local"
	case "cli":
		return "Harness CLI"
	case "api":
		return "API Key (native protocol)"
	default:
		return cat
	}
}

// updateAIProvider handles the unified provider picker shown when neither local
// Ollama nor Magnitude is detected, or when the host is flagged as low-resource.
func (m Model) updateAIProvider(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	opts := installer.AIProviderOptions()
	switch msg.String() {
	case "q", "ctrl+c", "esc":
		m.quitting = true
		return m, tea.Quit

	case "up", "k":
		if m.advisoryCursor > 0 {
			m.advisoryCursor--
		}

	case "down", "j":
		if m.advisoryCursor < len(opts)-1 {
			m.advisoryCursor++
		}

	case "enter", " ":
		opt := opts[m.advisoryCursor]
		m.selectedAI = opt
		m.cfg.AIProvider = opt.ID
		m.cfg.SkipLocalOllama = opt.ID != "ollama"
		m.refreshDeps()
		if opt.APIKeyEnv != "" {
			ti := textinput.New()
			ti.Placeholder = opt.APIKeyEnv + "..."
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '•'
			ti.Focus()
			ti.CharLimit = 256
			ti.Width = 60
			m.cloudKeyInput = ti
			m.cloudKeyErr = ""
			m.phase = phaseProviderAPIKey
			return m, textinput.Blink
		}
		m.phase = phaseSelect
	}
	return m, nil
}

func (m Model) viewAIProvider() string {
	opts := installer.AIProviderOptions()
	var b strings.Builder
	b.WriteString(styleTitle.Render(i18n.T(i18n.KeyTuiAIProviderTitle)) + "\n")
	if m.lowResourceReason != "" {
		b.WriteString(styleHint.Render(fmt.Sprintf(i18n.T(i18n.KeyLowResourceDetectedDetail), m.lowResourceReason)) + "\n")
	}
	b.WriteString("\n" + styleSection.Render(i18n.T(i18n.KeyTuiAIProviderBody)) + "\n\n")
	lastCat := ""
	for i, opt := range opts {
		if opt.Category != lastCat {
			lastCat = opt.Category
			b.WriteString(styleHint.Render("  "+aiProviderCategoryLabel(opt.Category)) + "\n")
		}
		cursor, radio := "  ", "( )"
		label := stylePending.Render(opt.Label)
		if i == m.advisoryCursor {
			cursor = styleSection.Render("▸ ")
			radio = styleSection.Render("(•)")
			label = opt.Label
		}
		b.WriteString(fmt.Sprintf("%s%s %s\n", cursor, radio, label))
		if i == m.advisoryCursor {
			b.WriteString(styleDetail.Render(opt.Detail) + "\n")
		}
	}
	b.WriteString("\n" + styleKey.Render(i18n.T(i18n.KeyTuiCLIHint)) + "\n")
	return b.String()
}

// updateProviderAPIKey handles optional masked API key input for any API-key provider.
// The key is kept in m.cfg.AIAPIKey and written only to ~/.ukar/env (0600) — never YAML.
func (m Model) updateProviderAPIKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.phase = phaseAIProvider
		return m, nil

	case "ctrl+c":
		m.quitting = true
		return m, tea.Quit

	case "enter":
		key := strings.TrimSpace(m.cloudKeyInput.Value())
		if key != "" {
			m.cfg.AIAPIKey = key
			if m.selectedAI.ID == "ollama-cloud" {
				if _, err := installer.WriteOllamaCloudCredential(m.cfg.UKARDir, key); err != nil {
					m.cloudKeyErr = err.Error()
					return m, nil
				}
			}
		}
		m.phase = phaseSelect
		return m, nil
	}

	var cmd tea.Cmd
	m.cloudKeyInput, cmd = m.cloudKeyInput.Update(msg)
	return m, cmd
}

func (m Model) viewProviderAPIKey() string {
	var b strings.Builder
	b.WriteString(styleTitle.Render(i18n.T(i18n.KeyTuiAIProviderTitle)) + "\n")
	b.WriteString(styleSection.Render(fmt.Sprintf(i18n.T(i18n.KeyTuiAIProviderKeyPromptFmt), m.selectedAI.Label, m.selectedAI.APIKeyEnv)) + "\n\n")
	b.WriteString(m.cloudKeyInput.View() + "\n\n")
	if m.cloudKeyErr != "" {
		b.WriteString(styleFailed.Render(m.cloudKeyErr) + "\n\n")
	}
	b.WriteString(styleKey.Render(i18n.T(i18n.KeyTuiAIProviderKeyHint)) + "\n")
	return b.String()
}
