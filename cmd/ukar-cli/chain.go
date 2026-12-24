package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// maxChainDepth caps how far a runbook chain is followed, a backstop against
// cycles or runaway sequencing (in addition to the visited set).
const maxChainDepth = 16

// runChain executes the root runbook and then follows its chain: after each run
// completes, every ChainLink whose condition Matches the outcome is enqueued.
// A visited set (dedup) plus the depth cap guarantee termination. Dry-run never
// follows the chain (nothing actually ran). Returns the process exit code.
func runChain(ctx context.Context, cli *client, sty *styler, info TUIInfo, rootID string, opts runOpts) int {
	type pending struct {
		id    string
		depth int
	}
	visited := map[string]bool{}
	queue := []pending{{id: rootID, depth: 0}}
	exit := 0

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if visited[cur.id] {
			fmt.Println(sty.Subtle(fmt.Sprintf("skip chained %q (already run this session)", cur.id)))
			continue
		}
		if cur.depth > maxChainDepth {
			fmt.Fprintln(os.Stderr, sty.Fail(fmt.Sprintf("chain depth cap (%d) reached at %q — stopping", maxChainDepth, cur.id)))
			return 1
		}
		visited[cur.id] = true

		rb, err := cli.showRunbook(ctx, cur.id)
		if err != nil {
			fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
			return 1
		}
		if cur.depth > 0 {
			fmt.Println(sty.Subtle(fmt.Sprintf("↳ chained runbook %q (depth %d)", cur.id, cur.depth)))
		}

		stepOpts := opts
		if cur.depth > 0 {
			stepOpts.fromStep = 0 // --from-step applies only to the root runbook
		}
		rec := executeOne(ctx, cli, sty, info, rb, stepOpts)
		if rec.Status != runbook.RunSucceeded {
			exit = 1
		}
		if opts.dryRun {
			continue // a dry-run produced no real outcome to branch on
		}
		for _, l := range rb.Chain {
			if l.When.Matches(rec.Status) && !visited[l.RunbookID] {
				queue = append(queue, pending{id: l.RunbookID, depth: cur.depth + 1})
			}
		}
	}
	return exit
}

// executeOne runs a single runbook end-to-end (header, steps, audit, summary)
// and returns its record. It never exits the process — the caller (runChain)
// decides how the outcome affects chaining and the exit code.
func executeOne(ctx context.Context, cli *client, sty *styler, info TUIInfo, rb runbook.Runbook, opts runOpts) runbook.RunRecord {
	fmt.Println(sty.header(rb.Title, rb.ID, info))
	fmt.Println(sty.Subtle("workspace=" + cli.workspace))
	if opts.dryRun {
		fmt.Println(sty.Badge("dry-run"))
	}
	fmt.Println()

	engine := NewEngine(map[runbook.StepTarget]stepRunner{
		runbook.TargetLocal: localRunner{},
		runbook.TargetCore:  newCoreRunner(cli),
	}, os.Stdout)
	engine.confirm = confirmer(sty, info, opts.yes)
	engine.DryRun = opts.dryRun
	engine.FromStep = opts.fromStep
	engine.Params = opts.params
	engine.onStep = func(step runbook.Step, phase string, res *runbook.StepResult) {
		switch phase {
		case "start":
			fmt.Printf("%s %s %s\n", sty.statusGlyph("running"),
				sty.StepName(fmt.Sprintf("step %d/%d", step.Index+1, len(rb.Steps))), step.Description)
		case "dry-run":
			fmt.Printf("%s %s %s\n     %s\n", sty.statusGlyph("skipped"),
				sty.StepName(fmt.Sprintf("step %d/%d", step.Index+1, len(rb.Steps))),
				step.Description, sty.Subtle(fmt.Sprintf("[%s] %s", step.Target, step.Command)))
		case "end":
			if res != nil {
				fmt.Printf("%s %s\n\n", sty.statusGlyph(res.Status), sty.Subtle(res.Detail))
			}
		}
	}

	runID := fmt.Sprintf("%s-%d", rb.ID, time.Now().UnixNano())
	if !opts.dryRun {
		if home, err := os.UserHomeDir(); err == nil {
			engine.LogDir = filepath.Join(home, ".ukar", "runbook-runs", runID)
			_ = os.MkdirAll(engine.LogDir, 0o755)
		}
	}
	rec := engine.Run(ctx, rb, runID)

	// Best-effort audit; secrets masked before persistence, never fails the run.
	if err := cli.recordRun(ctx, maskRunRecord(rec)); err != nil {
		fmt.Fprintln(os.Stderr, sty.Subtle("warning: audit record failed: "+err.Error()))
	}
	printSummary(sty, rec)
	return rec
}

