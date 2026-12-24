package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
	"github.com/creack/pty"
)

// localRunner executes steps in the user's shell — inheriting env/ADC/creds.
type localRunner struct{}

func (localRunner) run(ctx context.Context, step runbook.Step, out io.Writer) runbook.StepResult {
	if step.Interactive {
		return runLocalInteractive(ctx, step, out)
	}
	cmd := exec.CommandContext(ctx, "bash", "-lc", step.Command)
	cmd.Stdout = out
	cmd.Stderr = out
	err := cmd.Run()
	return resultFromErr(step, err)
}

// runLocalInteractive drives a command through a pty, matching expected prompts
// and injecting responses instead of doing a blocking stdin read. The ctx
// deadline (guaranteed by the engine) bounds the whole interaction.
func runLocalInteractive(ctx context.Context, step runbook.Step, out io.Writer) runbook.StepResult {
	cmd := exec.CommandContext(ctx, "bash", "-lc", step.Command)
	ptmx, err := pty.Start(cmd)
	if err != nil {
		return runbook.StepResult{Status: "failed", ExitCode: -1, Detail: "pty start: " + err.Error()}
	}
	defer func() { _ = ptmx.Close() }()

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		var acc []byte
		for {
			n, rerr := ptmx.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				_, _ = out.Write(chunk)
				acc = append(acc, chunk...)
				acc = matchAndInject(ptmx, step.Prompts, acc)
			}
			if rerr != nil {
				return
			}
		}
	}()

	select {
	case <-ctx.Done():
		// exec.CommandContext already signals kill; ensure the process is gone.
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
		_ = cmd.Wait()
		return runbook.StepResult{Status: "failed", ExitCode: -1, Detail: "interactive step timed out"}
	case <-done:
		return resultFromErr(step, cmd.Wait())
	}
}

// matchAndInject scans accumulated pty output for any expected prompt and injects
// its response. Returns the (possibly trimmed) accumulator to avoid re-matching.
func matchAndInject(w io.Writer, prompts []runbook.Prompt, acc []byte) []byte {
	for _, p := range prompts {
		if p.Match == "" || !bytes.Contains(acc, []byte(p.Match)) {
			continue
		}
		if p.Respond != "" {
			_, _ = io.WriteString(w, p.Respond+"\n")
		}
		return acc[:0] // reset window after handling a prompt
	}
	return acc
}

// coreRunner dispatches steps to ukar-core (headless) via bash-async and polls.
type coreRunner struct {
	cli      *client
	pollTick time.Duration
}

func newCoreRunner(cli *client) *coreRunner {
	return &coreRunner{cli: cli, pollTick: 500 * time.Millisecond}
}

func (r *coreRunner) run(ctx context.Context, step runbook.Step, out io.Writer) runbook.StepResult {
	jobID, err := r.cli.bashSubmit(ctx, step.Command)
	if err != nil {
		return runbook.StepResult{Status: "failed", ExitCode: -1, Detail: "core submit: " + err.Error()}
	}
	ticker := time.NewTicker(r.pollTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return runbook.StepResult{Status: "failed", ExitCode: -1, Detail: "core step timed out"}
		case <-ticker.C:
			st, err := r.cli.bashStatus(ctx, jobID)
			if err != nil {
				return runbook.StepResult{Status: "failed", ExitCode: -1, Detail: "core status: " + err.Error()}
			}
			if st.Status == "running" || st.Status == "queued" || st.Status == "pending" || st.Status == "" {
				continue
			}
			if lines, oerr := r.cli.bashOutput(ctx, jobID); oerr == nil {
				for _, ln := range lines {
					_, _ = fmt.Fprintln(out, ln)
				}
			}
			// Terminal states from the async bash service: done | failed | cancelled.
			if st.Status == "done" && st.ExitCode == 0 {
				return runbook.StepResult{Status: "succeeded", ExitCode: 0}
			}
			return runbook.StepResult{Status: "failed", ExitCode: st.ExitCode,
				Detail: fmt.Sprintf("core job %s (exit %d)", st.Status, st.ExitCode)}
		}
	}
}

// resultFromErr maps an exec error to a StepResult.
func resultFromErr(step runbook.Step, err error) runbook.StepResult {
	if err == nil {
		return runbook.StepResult{Status: "succeeded", ExitCode: 0}
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return runbook.StepResult{Status: "failed", ExitCode: exitErr.ExitCode(), Detail: err.Error()}
	}
	return runbook.StepResult{Status: "failed", ExitCode: -1, Detail: err.Error()}
}
