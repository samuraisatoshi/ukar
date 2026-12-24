// Command agent-rules-audit reads the instruction files of the agents and reports repeated rules and conflicting values.
// It only reads. Exit 0: clean. Exit 1: a duplicate or a conflict. Exit 2: an error.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	app "github.com/samuraisatoshi/ukar/internal/app/agentrules"
	ds "github.com/samuraisatoshi/ukar/internal/domain/agentrules"
	infra "github.com/samuraisatoshi/ukar/internal/infra/agentrules"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// repoLayers are the instruction files of the repo, relative to its root.
// The eager ones load at each session start. UKAR.md and the canonical rule files load on demand.
var repoLayers = []infra.Spec{
	{Name: "AGENTS.md", Path: "AGENTS.md", Eager: true},
	{Name: "CLAUDE.md", Path: "CLAUDE.md", Eager: true},
	{Name: "UKAR.md", Path: "UKAR.md"},
	{Name: "guardrails.md", Path: "scripts/hooks/context/guardrails.md", Eager: true},
	{Name: "topology.md", Path: "scripts/hooks/context/topology.md", Eager: true},
	{Name: "agent-rules/communication.md", Path: "docs/agent-rules/communication.md"},
	{Name: "agent-rules/tools-routing.md", Path: "docs/agent-rules/tools-routing.md"},
	{Name: "agent-rules/kanban-lifecycle.md", Path: "docs/agent-rules/kanban-lifecycle.md"},
	{Name: "agent-rules/design.md", Path: "docs/agent-rules/design.md"},
	{Name: "agent-rules/git.md", Path: "docs/agent-rules/git.md"},
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agent-rules-audit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", ".", "root of the repo")
	global := fs.String("global", "", "path of the global AGENTS.md; leave empty to skip it")
	memory := fs.String("memory", "", "path of the MEMORY.md index; leave empty to skip it")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	specs := make([]infra.Spec, 0, len(repoLayers)+2)
	for _, s := range repoLayers {
		specs = append(specs, infra.Spec{Name: s.Name, Path: filepath.Join(*repo, filepath.FromSlash(s.Path)), Eager: s.Eager})
	}
	if *global != "" {
		specs = append(specs, infra.Spec{Name: "~/AGENTS.md (global)", Path: *global, Eager: true})
	}
	if *memory != "" {
		specs = append(specs, infra.Spec{Name: "MEMORY.md", Path: *memory, Eager: true})
	}

	auditor, err := app.NewAuditor(infra.NewFileSource(specs...), ds.DefaultValueRules(), ds.DefaultBudget())
	if err != nil {
		fmt.Fprintln(stderr, "agent-rules-audit:", err)
		return 2
	}
	rep, err := auditor.Run(context.Background())
	if err != nil {
		fmt.Fprintln(stderr, "agent-rules-audit:", err)
		return 2
	}
	write := infra.WriteTable
	if *asJSON {
		write = infra.WriteJSON
	}
	if err := write(stdout, rep); err != nil {
		fmt.Fprintln(stderr, "agent-rules-audit:", err)
		return 2
	}
	if !rep.Clean() {
		return 1
	}
	return 0
}
