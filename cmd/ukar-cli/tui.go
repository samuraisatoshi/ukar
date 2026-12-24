package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// TUIMode is the rendering fidelity chosen from the detected terminal.
type TUIMode string

const (
	// ModeRich renders styled, colored output (interactive TTY).
	ModeRich TUIMode = "rich"
	// ModePlain renders ASCII with no color (pipe/redirect/dumb terminal or NO_COLOR).
	ModePlain TUIMode = "plain"
)

// TUIInfo captures the detected terminal characteristics. This is the
// "verify the TUI type" step the runner performs before rendering a workflow.
type TUIInfo struct {
	Mode   TUIMode
	IsTTY  bool
	InTmux bool
	Term   string
}

// detectTUI inspects stdout and the environment to choose a rendering mode and
// report attach-capable multiplexers (tmux). Interactive prompting is only
// viable in ModeRich; ModePlain runs must not block on human input.
func detectTUI() TUIInfo {
	info := TUIInfo{
		Term:   os.Getenv("TERM"),
		InTmux: os.Getenv("TMUX") != "",
	}
	if fi, err := os.Stdout.Stat(); err == nil {
		info.IsTTY = fi.Mode()&os.ModeCharDevice != 0
	}
	noColor := os.Getenv("NO_COLOR") != ""
	if info.IsTTY && !noColor && info.Term != "dumb" {
		info.Mode = ModeRich
	} else {
		info.Mode = ModePlain
	}
	return info
}

// styler renders UI fragments, honoring the detected mode (plain = no ANSI).
type styler struct {
	rich bool

	title    lipgloss.Style
	subtle   lipgloss.Style
	ok       lipgloss.Style
	fail     lipgloss.Style
	running  lipgloss.Style
	skipped  lipgloss.Style
	badge    lipgloss.Style
	stepName lipgloss.Style
}

func newStyler(info TUIInfo) *styler {
	rich := info.Mode == ModeRich
	return &styler{
		rich:     rich,
		title:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("13")),
		subtle:   lipgloss.NewStyle().Faint(true),
		ok:       lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("10")),
		fail:     lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("9")),
		running:  lipgloss.NewStyle().Foreground(lipgloss.Color("14")),
		skipped:  lipgloss.NewStyle().Faint(true).Foreground(lipgloss.Color("8")),
		badge:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("12")).Padding(0, 1),
		stepName: lipgloss.NewStyle().Bold(true),
	}
}

func (s *styler) apply(st lipgloss.Style, text string) string {
	if !s.rich {
		return text
	}
	return st.Render(text)
}

func (s *styler) Title(t string) string    { return s.apply(s.title, t) }
func (s *styler) Subtle(t string) string   { return s.apply(s.subtle, t) }
func (s *styler) OK(t string) string       { return s.apply(s.ok, t) }
func (s *styler) Fail(t string) string     { return s.apply(s.fail, t) }
func (s *styler) Running(t string) string  { return s.apply(s.running, t) }
func (s *styler) Skipped(t string) string  { return s.apply(s.skipped, t) }
func (s *styler) Badge(t string) string    { return s.apply(s.badge, t) }
func (s *styler) StepName(t string) string { return s.apply(s.stepName, t) }

// statusGlyph returns a mode-appropriate status marker.
func (s *styler) statusGlyph(status string) string {
	if s.rich {
		switch status {
		case "succeeded":
			return s.OK("✔")
		case "failed":
			return s.Fail("✘")
		case "running":
			return s.Running("▶")
		case "skipped":
			return s.Skipped("∅")
		}
		return "•"
	}
	switch status {
	case "succeeded":
		return "[ok]"
	case "failed":
		return "[fail]"
	case "running":
		return "[run]"
	case "skipped":
		return "[skip]"
	}
	return "[-]"
}

// header prints a banner describing the run and the detected TUI type.
func (s *styler) header(title, subtitle string, info TUIInfo) string {
	var b strings.Builder
	b.WriteString(s.Title("ukar-cli") + " " + s.StepName(title) + "\n")
	if subtitle != "" {
		b.WriteString(s.Subtle(subtitle) + "\n")
	}
	tmux := ""
	if info.InTmux {
		tmux = " · tmux (attachable)"
	}
	b.WriteString(s.Subtle(fmt.Sprintf("tui=%s tty=%v term=%s%s", info.Mode, info.IsTTY, info.Term, tmux)))
	return b.String()
}
