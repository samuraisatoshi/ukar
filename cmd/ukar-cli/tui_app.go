package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// tuiAction is what the TUI asks the controller to do after leaving the screen.
type tuiAction struct {
	kind string // "" | "run" | "edit" | "quit"
	id   string
}

type rbLoadedMsg struct {
	rbs []runbook.Runbook
	err error
}
type actionDoneMsg struct {
	msg string
	err error
}

type tuiModel struct {
	cli      *client
	sty      *styler
	runbooks []runbook.Runbook
	cursor   int
	confirm  bool
	status   string
	action   tuiAction
	loading  bool
}

func newTUIModel(cli *client, sty *styler) tuiModel {
	return tuiModel{cli: cli, sty: sty, loading: true, status: "carregando…"}
}

func (m tuiModel) Init() tea.Cmd { return m.loadCmd() }

func (m tuiModel) loadCmd() tea.Cmd {
	return func() tea.Msg {
		rbs, err := m.cli.listAllRunbooks(context.Background())
		return rbLoadedMsg{rbs: rbs, err: err}
	}
}

func (m tuiModel) deactivateCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := m.cli.deactivateRunbook(context.Background(), id); err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{msg: "desabilitado: " + id}
	}
}

func (m tuiModel) deleteCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := m.cli.deleteRunbook(context.Background(), id); err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{msg: "deletado: " + id}
	}
}

func (m tuiModel) selected() (runbook.Runbook, bool) {
	if m.cursor >= 0 && m.cursor < len(m.runbooks) {
		return m.runbooks[m.cursor], true
	}
	return runbook.Runbook{}, false
}

func (m tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case rbLoadedMsg:
		m.loading = false
		if msg.err != nil {
			m.status = "erro: " + msg.err.Error()
			return m, nil
		}
		m.runbooks = msg.rbs
		if m.cursor >= len(m.runbooks) {
			m.cursor = max(0, len(m.runbooks)-1)
		}
		m.status = fmt.Sprintf("%d runbook(s)", len(m.runbooks))
		return m, nil
	case actionDoneMsg:
		if msg.err != nil {
			m.status = "erro: " + msg.err.Error()
			return m, nil
		}
		m.status = msg.msg
		m.loading = true
		return m, m.loadCmd()
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m tuiModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.confirm {
		if s := msg.String(); s == "y" || s == "Y" {
			m.confirm = false
			if rb, ok := m.selected(); ok {
				return m, m.deleteCmd(rb.ID)
			}
		} else {
			m.confirm = false
			m.status = "delete cancelado"
		}
		return m, nil
	}
	switch msg.String() {
	case "q", "esc", "ctrl+c":
		m.action = tuiAction{kind: "quit"}
		return m, tea.Quit
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.runbooks)-1 {
			m.cursor++
		}
	case "r":
		if rb, ok := m.selected(); ok {
			m.action = tuiAction{kind: "run", id: rb.ID}
			return m, tea.Quit
		}
	case "e":
		if rb, ok := m.selected(); ok {
			m.action = tuiAction{kind: "edit", id: rb.ID}
			return m, tea.Quit
		}
	case "d":
		if rb, ok := m.selected(); ok {
			return m, m.deactivateCmd(rb.ID)
		}
	case "x":
		if _, ok := m.selected(); ok {
			m.confirm = true
		}
	}
	return m, nil
}

func (m tuiModel) View() string {
	sty := m.sty
	var b strings.Builder
	b.WriteString(sty.Title("UKAR Runbooks") + "  " + sty.Subtle("workspace="+m.cli.workspace) + "\n\n")
	if m.loading && len(m.runbooks) == 0 {
		return b.String() + sty.Subtle("carregando…") + "\n"
	}
	if len(m.runbooks) == 0 {
		b.WriteString(sty.Subtle("nenhum runbook registrado") + "\n")
	}
	for i, rb := range m.runbooks {
		cursor, name := "  ", rb.ID
		if i == m.cursor {
			cursor, name = sty.StepName("▸ "), sty.StepName(rb.ID)
		}
		tags := fmt.Sprintf("v%d, %d steps", rb.Version, len(rb.Steps))
		if rb.Type != "" {
			tags = string(rb.Type) + ", " + tags
		}
		if !rb.Active {
			tags += ", inativo"
		}
		b.WriteString(fmt.Sprintf("%s%s  %s  %s\n", cursor, name, rb.Title, sty.Subtle("("+tags+")")))
	}
	b.WriteString("\n")
	if rb, ok := m.selected(); ok {
		b.WriteString(m.detail(rb))
	}
	b.WriteString("\n")
	switch {
	case m.confirm:
		if rb, ok := m.selected(); ok {
			b.WriteString(sty.Fail(fmt.Sprintf("deletar %q de vez? (y/N)", rb.ID)) + "\n")
		}
	case m.status != "":
		b.WriteString(sty.Subtle(m.status) + "\n")
	}
	b.WriteString(sty.Subtle("↑↓/j k navegar · r rodar · e editar · d desabilitar · x deletar · q sair") + "\n")
	return b.String()
}

func (m tuiModel) detail(rb runbook.Runbook) string {
	sty := m.sty
	var b strings.Builder
	b.WriteString(sty.StepName("── "+rb.ID+" ──") + "\n")
	if rb.Description != "" {
		b.WriteString(sty.Subtle(rb.Description) + "\n")
	}
	meta := "type=" + orDash(string(rb.Type))
	if len(rb.Chain) > 0 {
		meta += fmt.Sprintf(" · chain=%d", len(rb.Chain))
	}
	b.WriteString(sty.Subtle(meta) + "\n")
	for _, s := range rb.Steps {
		flags := "target=" + string(s.Target)
		if s.Interactive {
			flags += " interactive"
		}
		if s.Confirm {
			flags += " confirm"
		}
		b.WriteString(fmt.Sprintf("  %d. %s  %s\n", s.Index+1, s.Command, sty.Subtle(flags)))
	}
	return b.String()
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// runTUI is the controller loop: it opens the bubbletea screen, and when the TUI
// asks to run or edit a runbook it does so on the normal terminal, then re-opens.
func runTUI(ctx context.Context, cli *client, sty *styler, info TUIInfo) int {
	if info.Mode != ModeRich {
		fmt.Fprintln(os.Stderr, sty.Fail("--tui requer um terminal interativo (TTY)"))
		return 2
	}
	for {
		res, err := tea.NewProgram(newTUIModel(cli, sty), tea.WithAltScreen()).Run()
		if err != nil {
			fmt.Fprintln(os.Stderr, sty.Fail("tui: ")+err.Error())
			return 1
		}
		fm, _ := res.(tuiModel)
		switch fm.action.kind {
		case "run":
			runChain(ctx, cli, sty, info, fm.action.id, runOpts{})
			waitEnter(sty)
		case "edit":
			if err := editRunbook(ctx, cli, sty, fm.action.id); err != nil {
				fmt.Fprintln(os.Stderr, sty.Fail("edit: ")+err.Error())
			}
			waitEnter(sty)
		default:
			return 0
		}
	}
}

func waitEnter(sty *styler) {
	fmt.Println(sty.Subtle("\n[enter] voltar à TUI…"))
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

// editRunbook opens the runbook JSON in $EDITOR and re-registers it on save.
func editRunbook(ctx context.Context, cli *client, sty *styler, id string) error {
	rb, err := cli.showRunbook(ctx, id)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(rb, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp("", "ukar-runbook-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	_ = tmp.Close()

	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vi"
	}
	cmd := exec.CommandContext(ctx, editor, tmp.Name())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	edited, err := os.ReadFile(tmp.Name())
	if err != nil {
		return err
	}
	var chk map[string]any
	if err := json.Unmarshal(edited, &chk); err != nil {
		return fmt.Errorf("invalid JSON, edit discarded: %w", err)
	}
	if err := cli.registerRunbookRaw(ctx, edited); err != nil {
		return err
	}
	fmt.Println(sty.OK("runbook atualizado: " + id))
	return nil
}
