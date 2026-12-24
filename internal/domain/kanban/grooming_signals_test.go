package kanban_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// TestEvaluateGroomingSignals_TruthTable is the test-first truth table for the
// L0 deterministic backbone (CD-772 / EP-078 W2). It pins input → veredito for
// both signals with zero LLM involvement:
//   - sdd_complete = HasScopeDoc AND CriteriaCount >= MinCriteriaFloor AND TaskContractComplete
//   - tla_required = InvariantCount >= TlaInvariantThreshold AND HasNondeterministicStateSpace
func TestEvaluateGroomingSignals_TruthTable(t *testing.T) {
	t.Parallel()
	const floor = kanban.MinCriteriaFloor   // 2
	const thr = kanban.TlaInvariantThreshold // 2

	cases := []struct {
		name    string
		in      kanban.GroomingSignalInput
		wantSdd bool
		wantTla bool
	}{
		{
			name:    "all_present_no_tla",
			in:      kanban.GroomingSignalInput{HasScopeDoc: true, CriteriaCount: floor, TaskContractComplete: true},
			wantSdd: true, wantTla: false,
		},
		{
			name:    "missing_scope_doc_fails_sdd",
			in:      kanban.GroomingSignalInput{HasScopeDoc: false, CriteriaCount: floor, TaskContractComplete: true},
			wantSdd: false, wantTla: false,
		},
		{
			name:    "ac_below_floor_fails_sdd",
			in:      kanban.GroomingSignalInput{HasScopeDoc: true, CriteriaCount: floor - 1, TaskContractComplete: true},
			wantSdd: false, wantTla: false,
		},
		{
			name:    "no_task_contract_fails_sdd",
			in:      kanban.GroomingSignalInput{HasScopeDoc: true, CriteriaCount: floor, TaskContractComplete: false},
			wantSdd: false, wantTla: false,
		},
		{
			name:    "invariants_and_nondeterministic_requires_tla",
			in:      kanban.GroomingSignalInput{HasScopeDoc: true, CriteriaCount: floor, TaskContractComplete: true, InvariantCount: thr, HasNondeterministicStateSpace: true},
			wantSdd: true, wantTla: true,
		},
		{
			name:    "invariants_but_deterministic_no_tla",
			in:      kanban.GroomingSignalInput{HasScopeDoc: true, CriteriaCount: floor, TaskContractComplete: true, InvariantCount: thr + 5, HasNondeterministicStateSpace: false},
			wantSdd: true, wantTla: false,
		},
		{
			name:    "nondeterministic_but_few_invariants_no_tla",
			in:      kanban.GroomingSignalInput{HasScopeDoc: true, CriteriaCount: floor, TaskContractComplete: true, InvariantCount: thr - 1, HasNondeterministicStateSpace: true},
			wantSdd: true, wantTla: false,
		},
		{
			name:    "cd768_falsepositive_dissolved",
			in:      kanban.GroomingSignalInput{HasScopeDoc: true, CriteriaCount: 5, TaskContractComplete: true, InvariantCount: 4, HasNondeterministicStateSpace: false},
			wantSdd: true, wantTla: false,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := kanban.EvaluateGroomingSignals(tc.in)
			if got.SddComplete != tc.wantSdd {
				t.Errorf("SddComplete = %v, want %v (in=%+v)", got.SddComplete, tc.wantSdd, tc.in)
			}
			if got.TlaRequired != tc.wantTla {
				t.Errorf("TlaRequired = %v, want %v (in=%+v)", got.TlaRequired, tc.wantTla, tc.in)
			}
		})
	}
}

// TestEvaluateGroomingSignals_Deterministic asserts the backbone is a pure
// function: identical input yields identical signals across repeated calls.
func TestEvaluateGroomingSignals_Deterministic(t *testing.T) {
	t.Parallel()
	in := kanban.GroomingSignalInput{HasScopeDoc: true, CriteriaCount: 3, TaskContractComplete: true, InvariantCount: 2, HasNondeterministicStateSpace: true}
	first := kanban.EvaluateGroomingSignals(in)
	for i := 0; i < 5; i++ {
		if got := kanban.EvaluateGroomingSignals(in); got.SddComplete != first.SddComplete || got.TlaRequired != first.TlaRequired {
			t.Fatalf("non-deterministic: run %d = %+v, first = %+v", i, got, first)
		}
	}
}
