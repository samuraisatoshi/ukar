package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// fakeRunner records which steps it received and returns a canned result.
type fakeRunner struct {
	got    []runbook.Step
	result runbook.StepResult
	block  bool // when true, waits for ctx cancellation before returning
}

func (f *fakeRunner) run(ctx context.Context, step runbook.Step, _ io.Writer) runbook.StepResult {
	f.got = append(f.got, step)
	if f.block {
		<-ctx.Done()
	}
	return f.result
}

func step(cmd string, target runbook.StepTarget) runbook.Step {
	return runbook.Step{Command: cmd, Target: target}
}

func newEngineWith(local, core stepRunner) *Engine {
	return NewEngine(map[runbook.StepTarget]stepRunner{
		runbook.TargetLocal: local,
		runbook.TargetCore:  core,
	}, io.Discard)
}

func TestEngine_HybridDispatch(t *testing.T) {
	local := &fakeRunner{result: runbook.StepResult{Status: "succeeded"}}
	core := &fakeRunner{result: runbook.StepResult{Status: "succeeded"}}
	eng := newEngineWith(local, core)

	rb := runbook.Runbook{ID: "rb", WorkspaceID: "WS", Steps: []runbook.Step{
		{Index: 0, Command: "build", Target: runbook.TargetLocal},
		{Index: 1, Command: "deploy", Target: runbook.TargetCore},
	}}
	rec := eng.Run(context.Background(), rb, "run-1")

	if rec.Status != runbook.RunSucceeded {
		t.Fatalf("status = %s, want succeeded", rec.Status)
	}
	if len(local.got) != 1 || local.got[0].Command != "build" {
		t.Errorf("local runner should get the build step, got %+v", local.got)
	}
	if len(core.got) != 1 || core.got[0].Command != "deploy" {
		t.Errorf("core runner should get the deploy step, got %+v", core.got)
	}
	if len(rec.Steps) != 2 {
		t.Errorf("want 2 step results, got %d", len(rec.Steps))
	}
}

func TestEngine_StopsOnFailure(t *testing.T) {
	local := &fakeRunner{result: runbook.StepResult{Status: "failed", ExitCode: 1}}
	core := &fakeRunner{result: runbook.StepResult{Status: "succeeded"}}
	eng := newEngineWith(local, core)

	rb := runbook.Runbook{ID: "rb", Steps: []runbook.Step{
		{Index: 0, Command: "boom", Target: runbook.TargetLocal},
		{Index: 1, Command: "never", Target: runbook.TargetCore},
	}}
	rec := eng.Run(context.Background(), rb, "run-2")

	if rec.Status != runbook.RunFailed {
		t.Fatalf("status = %s, want failed", rec.Status)
	}
	if len(core.got) != 0 {
		t.Errorf("core step should not run after failure, got %+v", core.got)
	}
	if rec.Steps[1].Status != "skipped" {
		t.Errorf("second step should be skipped, got %s", rec.Steps[1].Status)
	}
}

func TestEngine_ConfirmDeclined(t *testing.T) {
	local := &fakeRunner{result: runbook.StepResult{Status: "succeeded"}}
	eng := newEngineWith(local, local)
	eng.confirm = func(runbook.Step) bool { return false }

	rb := runbook.Runbook{ID: "rb", Steps: []runbook.Step{
		{Index: 0, Command: "danger", Target: runbook.TargetLocal, Confirm: true},
	}}
	rec := eng.Run(context.Background(), rb, "run-3")

	if rec.Status != runbook.RunAborted {
		t.Fatalf("status = %s, want aborted", rec.Status)
	}
	if len(local.got) != 0 {
		t.Errorf("declined step must not execute, got %+v", local.got)
	}
}

func TestEngine_DryRun_DoesNotExecute(t *testing.T) {
	local := &fakeRunner{result: runbook.StepResult{Status: "succeeded"}}
	eng := newEngineWith(local, local)
	eng.DryRun = true

	rb := runbook.Runbook{ID: "rb", Steps: []runbook.Step{
		{Index: 0, Command: "build", Target: runbook.TargetLocal},
		{Index: 1, Command: "deploy", Target: runbook.TargetLocal},
	}}
	rec := eng.Run(context.Background(), rb, "run-dry")

	if len(local.got) != 0 {
		t.Errorf("dry-run must not execute any step, got %+v", local.got)
	}
	if rec.Status != runbook.RunSucceeded {
		t.Errorf("dry-run status = %s, want succeeded", rec.Status)
	}
	for _, s := range rec.Steps {
		if s.Status != "skipped" {
			t.Errorf("dry-run step %d status = %s, want skipped", s.Index, s.Status)
		}
	}
}

func TestEngine_FromStep_SkipsEarlier(t *testing.T) {
	local := &fakeRunner{result: runbook.StepResult{Status: "succeeded"}}
	eng := newEngineWith(local, local)
	eng.FromStep = 1

	rb := runbook.Runbook{ID: "rb", Steps: []runbook.Step{
		{Index: 0, Command: "skipme", Target: runbook.TargetLocal},
		{Index: 1, Command: "runme", Target: runbook.TargetLocal},
	}}
	rec := eng.Run(context.Background(), rb, "run-from")

	if len(local.got) != 1 || local.got[0].Command != "runme" {
		t.Errorf("--from-step should run only step 1, got %+v", local.got)
	}
	if rec.Steps[0].Status != "skipped" {
		t.Errorf("step 0 should be skipped, got %s", rec.Steps[0].Status)
	}
}

func TestEngine_Params_Substitution(t *testing.T) {
	local := &fakeRunner{result: runbook.StepResult{Status: "succeeded"}}
	eng := newEngineWith(local, local)
	eng.Params = map[string]string{"project": "my-proj", "env": "qa"}

	rb := runbook.Runbook{ID: "rb", Steps: []runbook.Step{
		{Index: 0, Command: "gcloud config set project {{project}} --env {{env}}", Target: runbook.TargetLocal},
	}}
	eng.Run(context.Background(), rb, "run-params")

	if len(local.got) != 1 || local.got[0].Command != "gcloud config set project my-proj --env qa" {
		t.Errorf("params not substituted, got %q", local.got[0].Command)
	}
}

// TestEngine_TimeoutIsFailure proves the no-hang invariant: a runner that blocks
// is bounded by the step timeout and reported as failed, never hanging.
func TestEngine_TimeoutIsFailure(t *testing.T) {
	local := &fakeRunner{block: true, result: runbook.StepResult{Status: "succeeded"}}
	eng := newEngineWith(local, local)

	rb := runbook.Runbook{ID: "rb", Steps: []runbook.Step{
		{Index: 0, Command: "hangs", Target: runbook.TargetLocal, TimeoutSec: 1},
	}}
	start := time.Now()
	rec := eng.Run(context.Background(), rb, "run-4")
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("engine hung for %s — no-hang invariant violated", elapsed)
	}
	if rec.Status != runbook.RunFailed {
		t.Fatalf("status = %s, want failed (timeout)", rec.Status)
	}
	if rec.Steps[0].Status != "failed" {
		t.Errorf("timed-out step should be failed, got %s", rec.Steps[0].Status)
	}
}
