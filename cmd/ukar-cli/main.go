// Command ukar-cli is the human-facing terminal client for UKAR runbooks (EP-116):
// list, inspect, and execute registered command sequences under the user's own
// authority — including steps the agent's governance forbids it from running.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	switch args[0] {
	case "runbook", "rb":
		os.Exit(cmdRunbook(args[1:]))
	case "plugin":
		os.Exit(cmdPlugin(args[1:]))
	case "provider":
		os.Exit(cmdProvider(args[1:]))
	case "ai":
		os.Exit(cmdAI(args[1:]))
	case "db":
		os.Exit(cmdDB(args[1:]))
	case "workspace", "ws":
		os.Exit(cmdWorkspace(args[1:]))
	case "tool":
		os.Exit(cmdTool(args[1:]))
	case "-h", "--help":
		usage()
	case "help":
		if len(args) > 1 {
			os.Exit(cmdHelp(args[1:]))
		}
		usage()
	case "-v", "--version", "version":
		fmt.Println("ukar-cli (EP-116) — UKAR runbook client")
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", args[0])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Print(`ukar-cli — UKAR runbook client

Usage:
  ukar-cli runbook list
  ukar-cli runbook --tui                 # TUI interativa (navegar + rodar/editar/desabilitar/deletar)
  ukar-cli runbook show <id>
  ukar-cli runbook run <id> [--yes] [--dry-run] [--from-step N] [--param k=v ...]
  ukar-cli runbook show-log <run-id> [--step N]   # log bruto dos steps (mascarado)
  ukar-cli plugin <list|status|doctor|sync> ...   # external plugin contract bridge
  ukar-cli provider <list|configure|test|revoke>  # worker factories and keyring keys
  ukar-cli ai <providers|status|configure|set-role|set-provider|set-key|validate>
  ukar-cli db <presets|status|configure|bind-workspace|validate>  # BYO remote PostgreSQL
  ukar-cli workspace <export|import> ...          # export/import workspace via Tipiti + NFSv3
  ukar-cli tool <name> [--json '{...}']
  ukar-cli help "texto"                  # consulta o oracle guide (rag.oracle-search)

Env:
  UKAR_ADDR           ukar-core address (default 127.0.0.1:6583)
  UKAR_API_TOKEN      bearer token (optional)
  UKAR_WORKSPACE_ID   workspace scope (X-Ukar-Workspace)
`)
}

func cmdRunbook(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}
	ctx := context.Background()
	cli := newClient()
	if ws := flagStr(args, "--workspace", ""); ws != "" {
		cli.workspace = ws // explicit override, highest precedence
	}
	info := detectTUI()
	sty := newStyler(info)

	// show-log reads on-disk step logs by run-id — workspace-agnostic (no resolve).
	if args[0] == "show-log" {
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: ukar-cli runbook show-log <run-id> [--step N]")
			return 2
		}
		return runShowLog(sty, args[1], flagInt(args[2:], "--step", -1))
	}

	// All runbook operations are workspace-scoped: resolve explicitly (flag/env)
	// or from cwd; never silently use the core's boot-default workspace.
	if err := cli.ensureWorkspace(ctx); err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		return 2
	}

	if hasFlag(args, "--tui") || args[0] == "tui" {
		return runTUI(ctx, cli, sty, info)
	}

	switch args[0] {
	case "list":
		return runList(ctx, cli, sty)
	case "show":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: ukar-cli runbook show <id>")
			return 2
		}
		return runShow(ctx, cli, sty, args[1])
	case "run":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: ukar-cli runbook run <id> [--yes] [--dry-run] [--from-step N]")
			return 2
		}
		rest := args[2:]
		opts := runOpts{
			yes:      hasFlag(rest, "--yes"),
			dryRun:   hasFlag(rest, "--dry-run"),
			fromStep: flagInt(rest, "--from-step", 0),
			params:   flagKV(rest, "--param"),
		}
		return runRun(ctx, cli, sty, info, args[1], opts)
	case "export":
		return runExport(ctx, cli, sty, args[1:])
	case "import":
		return runImport(ctx, cli, sty, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown runbook subcommand: %s\n", args[0])
		return 2
	}
}

func runList(ctx context.Context, cli *client, sty *styler) int {
	rbs, err := cli.listRunbooks(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		return 1
	}
	if len(rbs) == 0 {
		fmt.Println(sty.Subtle("no runbooks registered"))
		return 0
	}
	fmt.Println(sty.Title("Runbooks"))
	for _, rb := range rbs {
		fmt.Printf("  %s  %s %s\n", sty.StepName(rb.ID), rb.Title,
			sty.Subtle(fmt.Sprintf("(v%d, %d steps)", rb.Version, len(rb.Steps))))
	}
	return 0
}

func runShow(ctx context.Context, cli *client, sty *styler, id string) int {
	rb, err := cli.showRunbook(ctx, id)
	if err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		return 1
	}
	fmt.Printf("%s %s\n", sty.Title(rb.ID), sty.StepName(rb.Title))
	if rb.Description != "" {
		fmt.Println(sty.Subtle(rb.Description))
	}
	if rb.Type != "" {
		fmt.Println(sty.Badge(string(rb.Type)))
	}
	if len(rb.Chain) > 0 {
		fmt.Println(sty.Subtle(fmt.Sprintf("chain: %d follow-up(s) by outcome", len(rb.Chain))))
	}
	fmt.Println()
	for _, s := range rb.Steps {
		tags := "target=" + string(s.Target)
		if s.Interactive {
			tags += " interactive"
		}
		if s.Confirm {
			tags += " confirm"
		}
		if s.TimeoutSec > 0 {
			tags += fmt.Sprintf(" timeout=%ds", s.TimeoutSec)
		}
		fmt.Printf("  %d. %s\n     %s\n     %s\n", s.Index+1, sty.StepName(s.Description),
			s.Command, sty.Subtle(tags))
	}
	return 0
}

type runOpts struct {
	yes      bool
	dryRun   bool
	fromStep int
	params   map[string]string
}

func runRun(ctx context.Context, cli *client, sty *styler, info TUIInfo, id string, opts runOpts) int {
	// Execution — and any outcome-conditioned chaining declared on the runbook —
	// is handled by runChain (see chain.go).
	return runChain(ctx, cli, sty, info, id, opts)
}

func printSummary(sty *styler, rec runbook.RunRecord) {
	ok, failed, skipped := 0, 0, 0
	for _, s := range rec.Steps {
		switch s.Status {
		case "succeeded":
			ok++
		case "failed":
			failed++
		case "skipped":
			skipped++
		}
	}
	line := fmt.Sprintf("%s — %d ok, %d failed, %d skipped", strings.ToUpper(string(rec.Status)), ok, failed, skipped)
	if rec.Status == runbook.RunSucceeded {
		fmt.Println(sty.OK(line))
	} else {
		fmt.Println(sty.Fail(line))
	}
}

// confirmer returns the gate used for Confirm=true steps. In rich (TTY) mode it
// prompts the human; with --yes it auto-approves; in plain mode without --yes it
// declines (returns false) rather than blocking — honoring the no-hang invariant.
func confirmer(sty *styler, info TUIInfo, yes bool) func(runbook.Step) bool {
	if yes {
		return func(runbook.Step) bool { return true }
	}
	if info.Mode != ModeRich {
		return func(s runbook.Step) bool {
			fmt.Fprintln(os.Stderr, sty.Subtle(fmt.Sprintf("declining confirm step %d in non-interactive mode (use --yes)", s.Index+1)))
			return false
		}
	}
	reader := bufio.NewReader(os.Stdin)
	return func(s runbook.Step) bool {
		fmt.Printf("%s %s [y/N] ", sty.Badge("confirm"), s.Description)
		line, _ := reader.ReadString('\n')
		line = strings.ToLower(strings.TrimSpace(line))
		return line == "y" || line == "yes"
	}
}

// cmdTool is the generic passthrough: `ukar-cli tool <name> [--json '{...}']`.
func cmdTool(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: ukar-cli tool <name> [--json '{...}']")
		return 2
	}
	ctx := context.Background()
	cli := newClient()
	if ws := flagStr(args, "--workspace", ""); ws != "" {
		cli.workspace = ws
	}
	_ = cli.ensureWorkspace(ctx) // best-effort for passthrough; tool errors if it needs scoping
	sty := newStyler(detectTUI())
	tool := args[0]
	body := []byte(flagStr(args[1:], "--json", "{}"))

	raw, err := cli.callRaw(ctx, tool, body)
	if err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		if len(raw) > 0 {
			fmt.Fprintln(os.Stderr, string(raw))
		}
		return 1
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") == nil {
		fmt.Println(pretty.String())
	} else {
		fmt.Println(string(raw))
	}
	return 0
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

// flagStr returns the value following flag, or def if absent.
func flagStr(args []string, flag, def string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return def
}

// flagKV collects repeated `flag k=v` pairs into a map (e.g. --param project=x).
func flagKV(args []string, flag string) map[string]string {
	out := map[string]string{}
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			if k, v, ok := strings.Cut(args[i+1], "="); ok {
				out[k] = v
			}
		}
	}
	return out
}

// flagInt returns the integer value following flag, or def if absent/invalid.
func flagInt(args []string, flag string, def int) int {
	s := flagStr(args, flag, "")
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}
