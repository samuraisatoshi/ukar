package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"

	domevals "github.com/samuraisatoshi/ukar/internal/domain/evals"
)

func TestEvalAndRegistrar_SpockTrace(t *testing.T) {
	spockBin, err := exec.LookPath("spock")
	if err != nil {
		spockBin = "/Users/alice/.cargo/bin/spock"
		if _, statErr := exec.Command(spockBin, "--version").Output(); statErr != nil {
			t.Skip("spock binary unavailable; skipping trace validation")
		}
	}

	var trace bytes.Buffer
	emit := func(ev map[string]any) {
		b, merr := json.Marshal(ev)
		if merr != nil {
			t.Fatalf("marshal: %v", merr)
		}
		trace.Write(b)
		trace.WriteByte('\n')
	}
	snap := func(recallOK, otherOK, gatePassed, foreignPresent, ukarReg, globalPin bool) map[string]any {
		return map[string]any{
			"recall_ok":        recallOK,
			"other_ok":         otherOK,
			"gate_passed":      gatePassed,
			"foreign_present":  foreignPresent,
			"ukar_registered":   ukarReg,
			"global_ws_pinned": globalPin,
		}
	}

	emit(map[string]any{"state": snap(false, true, false, true, false, false)})

	// Validate real EvaluateReport rejects low recall before passing with high recall.
	th := domevals.DefaultThresholds()
	low := domevals.EvaluateReport([]domevals.CaseResult{
		{ID: "c1", RecallAt5: 0.2, MRR: 1.0, GroundingRate: 1.0, TokenEfficiency: 0.9, ToolAccurate: true},
	}, th)
	if low.Passed {
		t.Fatalf("expected low-recall report to fail gate")
	}

	high := domevals.EvaluateReport([]domevals.CaseResult{
		{ID: "c1", RecallAt5: 1.0, MRR: 1.0, GroundingRate: 1.0, TokenEfficiency: 0.9, ToolAccurate: true},
	}, th)
	if !high.Passed {
		t.Fatalf("expected high-recall report to pass gate: %+v", high)
	}

	emit(map[string]any{"action": "set_recall", "args": []any{true}, "state": snap(true, true, false, true, false, false)})
	emit(map[string]any{"action": "evaluate_gate", "args": []any{}, "state": snap(true, true, true, true, false, false)})
	emit(map[string]any{"action": "register_harnesses", "args": []any{}, "state": snap(true, true, true, true, true, false)})

	specPath := filepath.Join("..", "..", "spec", "eval_and_registrar.spock")
	cmd := exec.Command(spockBin, "trace", specPath, "-", "--model", "trace_model")
	cmd.Stdin = bytes.NewReader(trace.Bytes())
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Fatalf("spock trace failed: %v\noutput:\n%s\ntrace:\n%s", runErr, string(out), trace.String())
	}
}
