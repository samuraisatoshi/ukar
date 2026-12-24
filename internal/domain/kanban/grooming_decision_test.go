package kanban_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func rec(hash string, sdd, tla, blocked bool, layer kanban.DecidingLayer) kanban.GroomingDecisionRecord {
	return kanban.GroomingDecisionRecord{ContentHash: hash, SddComplete: sdd, TlaRequired: tla, Blocked: blocked, DecidingLayer: layer}
}

// TestMeasureFlakiness_DeterministicIsZero: identical verdicts for the same
// content hash are not flaky — the property W1+W2 guarantee (EP-078 W3).
func TestMeasureFlakiness_DeterministicIsZero(t *testing.T) {
	t.Parallel()
	records := []kanban.GroomingDecisionRecord{
		rec("h1", true, false, false, kanban.LayerDeterministic),
		rec("h1", true, false, false, kanban.LayerDeterministic),
		rec("h1", true, false, false, kanban.LayerDeterministic),
	}
	rep := kanban.MeasureFlakiness(records)
	if rep.Flaky {
		t.Errorf("Flaky = true, want false for identical verdicts: %+v", rep)
	}
	if rep.DistinctHashes != 1 || rep.TotalRecords != 3 {
		t.Errorf("DistinctHashes=%d TotalRecords=%d, want 1/3", rep.DistinctHashes, rep.TotalRecords)
	}
}

// TestMeasureFlakiness_DivergentVerdictIsFlaky: same hash, different verdict → flaky.
func TestMeasureFlakiness_DivergentVerdictIsFlaky(t *testing.T) {
	t.Parallel()
	records := []kanban.GroomingDecisionRecord{
		rec("h1", true, false, false, kanban.LayerDeterministic),
		rec("h1", true, true, true, kanban.LayerDeterministic), // tla flipped → flaky
		rec("h2", true, false, false, kanban.LayerDeterministic),
	}
	rep := kanban.MeasureFlakiness(records)
	if !rep.Flaky {
		t.Fatal("Flaky = false, want true for divergent verdict on h1")
	}
	if len(rep.FlakyHashes) != 1 || rep.FlakyHashes[0] != "h1" {
		t.Errorf("FlakyHashes = %v, want [h1]", rep.FlakyHashes)
	}
}

// TestMeasureFlakiness_OverrideCount counts L4 audited overrides (TLA
// false-positive proxy).
func TestMeasureFlakiness_OverrideCount(t *testing.T) {
	t.Parallel()
	records := []kanban.GroomingDecisionRecord{
		rec("h1", true, true, true, kanban.LayerDeterministic),
		rec("h1", true, true, false, kanban.LayerOverride), // sanctioned override
		rec("h2", true, false, false, kanban.LayerDeterministic),
	}
	rep := kanban.MeasureFlakiness(records)
	if rep.OverrideCount != 1 {
		t.Errorf("OverrideCount = %d, want 1", rep.OverrideCount)
	}
}

// TestMeasureFlakiness_Empty is stable on empty input.
func TestMeasureFlakiness_Empty(t *testing.T) {
	t.Parallel()
	rep := kanban.MeasureFlakiness(nil)
	if rep.Flaky || rep.TotalRecords != 0 || rep.DistinctHashes != 0 || rep.OverrideCount != 0 {
		t.Errorf("empty report not zero-valued: %+v", rep)
	}
}
