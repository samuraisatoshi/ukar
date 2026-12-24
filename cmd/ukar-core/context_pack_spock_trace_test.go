package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

func TestContextPackBudget_SpockTrace(t *testing.T) {
	spockBin, err := exec.LookPath("spock")
	if err != nil {
		spockBin = "/Users/alice/.cargo/bin/spock"
		if _, statErr := exec.Command(spockBin, "--version").Output(); statErr != nil {
			t.Skip("spock binary unavailable; skipping trace validation")
		}
	}

	tbox, err := ontology.LoadDomainTBox()
	if err != nil {
		t.Fatalf("load tbox: %v", err)
	}
	repo := newFakeOntoRepo()
	svc := ontoapp.NewService(repo, repo, tbox)
	proj := ontoapp.NewMemoryProjector(svc)
	ctx := context.Background()

	var trace bytes.Buffer
	emit := func(ev map[string]any) {
		b, merr := json.Marshal(ev)
		if merr != nil {
			t.Fatalf("marshal: %v", merr)
		}
		trace.Write(b)
		trace.WriteByte('\n')
	}
	snap := func(used1, used2 int, proj1, proj2 int, seen1, seen2, pend1, pend2, ready1, ready2 bool) map[string]any {
		return map[string]any{
			"used_tokens":         map[string]int{"w1": used1, "w2": used2},
			"leaked":              false,
			"projected_count":     map[string]int{"w1": proj1, "w2": proj2},
			"source_seen":         map[string]bool{"w1": seen1, "w2": seen2},
			"bad_action_accepted": false,
			"pack_pending":        map[string]bool{"w1": pend1, "w2": pend2},
			"pack_ready":          map[string]bool{"w1": ready1, "w2": ready2},
		}
	}

	// 1. init
	emit(map[string]any{"state": snap(0, 0, 0, 0, false, false, false, false, false, false)})

	// 2. request_pack(w1)
	emit(map[string]any{"action": "request_pack", "args": []any{"w1"}, "state": snap(0, 0, 0, 0, false, false, true, false, false, false)})

	// 3. add_pack_item(w1, 3) validated against real AssembleBudgetedPack (budget=4)
	kept, trimmed, total, _ := domrag.AssembleBudgetedPack([]domrag.PackItem{
		{ID: "OBJ-1", Category: "objective", Content: "Goal", Priority: 100, TokenCount: 3},
		{ID: "KB-1", Category: "kb_lesson", Content: "Drop", Priority: 50, TokenCount: 2},
	}, 4)
	if len(kept) != 1 || trimmed != 1 || total != 3 {
		t.Fatalf("unexpected pack result: kept=%d trimmed=%d total=%d", len(kept), trimmed, total)
	}
	emit(map[string]any{"action": "add_pack_item", "args": []any{"w1", 3}, "state": snap(3, 0, 0, 0, false, false, true, false, false, false)})

	// 4. project_memory(w1) twice -> idempotent count=1
	if err := proj.ProjectMemoryRecord(ctx, "w1", "m1", "Rule", "Summary"); err != nil {
		t.Fatalf("ProjectMemoryRecord 1: %v", err)
	}
	emit(map[string]any{"action": "project_memory", "args": []any{"w1"}, "state": snap(3, 0, 1, 0, true, false, true, false, false, false)})
	if err := proj.ProjectMemoryRecord(ctx, "w1", "m1", "Rule", "Summary"); err != nil {
		t.Fatalf("ProjectMemoryRecord 2: %v", err)
	}
	emit(map[string]any{"action": "project_memory", "args": []any{"w1"}, "state": snap(3, 0, 1, 0, true, false, true, false, false, false)})

	// 5. finalize_pack(w1)
	emit(map[string]any{"action": "finalize_pack", "args": []any{"w1"}, "state": snap(3, 0, 1, 0, true, false, false, false, true, false)})

	specPath := filepath.Join("..", "..", "spec", "context_pack_budget.spock")
	cmd := exec.Command(spockBin, "trace", specPath, "-", "--model", "trace_model")
	cmd.Stdin = bytes.NewReader(trace.Bytes())
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Fatalf("spock trace failed: %v\noutput:\n%s\ntrace:\n%s", runErr, string(out), trace.String())
	}
}
