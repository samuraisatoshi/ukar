package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

const defaultStepTimeout = 10 * time.Minute

// stepRunner executes one step and returns its audited result. Implementations
// must honor ctx cancellation/timeout so the engine can never hang (no-hang
// invariant); a step that would block on input relies on the ctx deadline.
type stepRunner interface {
	run(ctx context.Context, step runbook.Step, out io.Writer) runbook.StepResult
}

// Engine orchestrates a runbook's steps, selecting a runner per step target.
type Engine struct {
	runners map[runbook.StepTarget]stepRunner
	out     io.Writer
	// confirm gates steps with Confirm=true; nil means auto-approve.
	confirm func(step runbook.Step) bool
	// onStep is an optional progress hook invoked before/after each step.
	onStep func(step runbook.Step, phase string, res *runbook.StepResult)
	clock  func() time.Time
	// DryRun prints each step without executing it.
	DryRun bool
	// FromStep skips steps whose index is below it (resume).
	FromStep int
	// Params substitutes {{key}} placeholders in each step's command.
	Params map[string]string
	// LogDir, when set, captures each step's combined output to a file
	// (step-<index>.log) and records its absolute path in the StepResult.
	LogDir string
}

// NewEngine builds an engine over the given per-target runners.
func NewEngine(runners map[runbook.StepTarget]stepRunner, out io.Writer) *Engine {
	return &Engine{runners: runners, out: out, clock: time.Now}
}

func (e *Engine) now() time.Time {
	if e.clock != nil {
		return e.clock()
	}
	return time.Now()
}

// Run executes the runbook sequentially and returns the audit record. On the
// first failed step, remaining steps are marked skipped and the run stops.
func (e *Engine) Run(ctx context.Context, rb runbook.Runbook, runID string) runbook.RunRecord {
	rec := runbook.RunRecord{
		ID:          runID,
		WorkspaceID: rb.WorkspaceID,
		RunbookID:   rb.ID,
		Status:      runbook.RunSucceeded,
		StartedAt:   e.now(),
	}

	failed := false
	for _, step := range rb.Steps {
		step.Command = e.substituteParams(step.Command)
		if failed {
			rec.Steps = append(rec.Steps, skipResult(step, "prior step failed"))
			continue
		}
		if step.Index < e.FromStep {
			rec.Steps = append(rec.Steps, skipResult(step, "before --from-step"))
			continue
		}
		if e.DryRun {
			if e.onStep != nil {
				e.onStep(step, "dry-run", nil)
			}
			rec.Steps = append(rec.Steps, skipResult(step, "dry-run"))
			continue
		}
		if step.Confirm && e.confirm != nil && !e.confirm(step) {
			rec.Steps = append(rec.Steps, skipResult(step, "declined by user"))
			rec.Status = runbook.RunAborted
			failed = true
			continue
		}

		res := e.runStep(ctx, step)
		rec.Steps = append(rec.Steps, res)
		if res.Status == "failed" {
			rec.Status = runbook.RunFailed
			failed = true
		}
	}

	rec.FinishedAt = e.now()
	return rec
}

func (e *Engine) runStep(ctx context.Context, step runbook.Step) runbook.StepResult {
	if e.onStep != nil {
		e.onStep(step, "start", nil)
	}
	runner, ok := e.runners[step.Target]
	if !ok {
		res := runbook.StepResult{Index: step.Index, Target: step.Target, Status: "failed",
			ExitCode: -1, Detail: fmt.Sprintf("no runner for target %q", step.Target)}
		if e.onStep != nil {
			e.onStep(step, "end", &res)
		}
		return res
	}

	timeout := defaultStepTimeout
	if step.TimeoutSec > 0 {
		timeout = time.Duration(step.TimeoutSec) * time.Second
	}
	stepCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Capture the step's combined output to a per-run log file (tee to stdout).
	out := e.out
	var logPath string
	if e.LogDir != "" {
		logPath = filepath.Join(e.LogDir, fmt.Sprintf("step-%d.log", step.Index))
		if f, err := os.Create(logPath); err == nil {
			defer f.Close()
			out = io.MultiWriter(e.out, f)
		} else {
			logPath = ""
		}
	}

	start := e.now()
	res := runner.run(stepCtx, step, out)
	res.Index = step.Index
	res.Target = step.Target
	res.LogPath = logPath
	res.DurationMs = e.now().Sub(start).Milliseconds()

	// No-hang enforcement: a deadline exceeded is always a failure with a clear detail.
	if stepCtx.Err() == context.DeadlineExceeded {
		res.Status = "failed"
		if res.Detail == "" {
			res.Detail = fmt.Sprintf("step timed out after %s", timeout)
		}
	}
	if e.onStep != nil {
		e.onStep(step, "end", &res)
	}
	return res
}

// substituteParams replaces {{key}} placeholders using the engine's params.
func (e *Engine) substituteParams(cmd string) string {
	if len(e.Params) == 0 {
		return cmd
	}
	for k, v := range e.Params {
		cmd = strings.ReplaceAll(cmd, "{{"+k+"}}", v)
	}
	return cmd
}

func skipResult(step runbook.Step, detail string) runbook.StepResult {
	return runbook.StepResult{Index: step.Index, Target: step.Target, Status: "skipped", Detail: detail}
}
