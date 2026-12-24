package icg

import "time"

// PlanStatus is the lifecycle status of an ICGExecutionPlan — the "execução"
// bounded concept from EP-ICG-EXECUTION-PLAN. Config registration (Entity/Edge)
// and validation/governance (Policy/Gate) already exist; this is the missing
// third area, given the same FSM rigor as kanban Card/CardTask.
type PlanStatus string

const (
	PlanDraft     PlanStatus = "draft"
	PlanValidated PlanStatus = "validated"
	PlanApproved  PlanStatus = "approved"
	PlanCompiled  PlanStatus = "compiled"
	PlanExecuted  PlanStatus = "executed"
	PlanVerified  PlanStatus = "verified"
	PlanStale     PlanStatus = "stale"
)

// planTransitions is the canonical ICGExecutionPlan finite-state machine. It
// maps each status to the set of statuses reachable in a single move. The
// table is the single source of truth for CanTransitionPlan and
// AllowedPlanTransitions — same pattern as internal/domain/kanban/governance.go
// and internal/domain/deploy/pipeline_fsm.go, independently replicated (not a
// shared dependency: divergence between the three FSMs over time is expected
// and safe).
//
// Transition rules:
//   - draft → validated
//   - validated → approved | stale
//   - approved → compiled | stale
//   - compiled → executed | stale
//   - executed → verified
//   - verified → (terminal)
//   - stale → draft (only way out — forces re-validation; stale never
//     re-enters validated/approved/compiled directly)
var planTransitions = map[PlanStatus][]PlanStatus{
	PlanDraft:     {PlanValidated},
	PlanValidated: {PlanApproved, PlanStale},
	PlanApproved:  {PlanCompiled, PlanStale},
	PlanCompiled:  {PlanExecuted, PlanStale},
	PlanExecuted:  {PlanVerified},
	PlanVerified:  {},
	PlanStale:     {PlanDraft},
}

// Valid reports whether s is a recognized PlanStatus.
func (s PlanStatus) Valid() bool {
	_, ok := planTransitions[s]
	return ok
}

// AllowedPlanTransitions returns the statuses reachable from `from` in a
// single move. The returned slice is a fresh copy the caller may mutate
// freely. An unknown status yields an empty slice.
func AllowedPlanTransitions(from PlanStatus) []PlanStatus {
	src := planTransitions[from]
	out := make([]PlanStatus, len(src))
	copy(out, src)
	return out
}

// CanTransitionPlan reports whether a single transition from → to is
// permitted by the FSM. It does not evaluate pre-conditions such as gate or
// compliance checks — those are enforced by the application layer
// (ICGExecutionPlanService.Move) on top of this structural check.
func CanTransitionPlan(from, to PlanStatus) bool {
	if !from.Valid() || !to.Valid() {
		return false
	}
	for _, s := range planTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// IsPlanTerminal reports whether a status has no outgoing transitions.
func IsPlanTerminal(s PlanStatus) bool {
	return len(planTransitions[s]) == 0
}

// ExecutionPlanID returns the deterministic id for a plan covering scope in
// env — analogous to deploy-<service>-<env> in internal/app/deploy. scope
// identifies the stable set of entities/relations the plan covers; it is the
// caller's responsibility to keep it stable across recompilations of the
// same intent.
func ExecutionPlanID(scope, env string) string {
	return "icg-plan-" + scope + "-" + env
}

// ExecutionPlan is the persisted aggregate for the ICG execution area: a
// formal, versioned, human-executed plan derived from a snapshot of
// referenced entities/relations/policies. Status is always read from
// storage, never recomputed — the property that makes it "rígido" like
// kanban Card/CardTask, unlike the stateless icg.lifecycle-next recommendation.
// Version is bumped on every persisted change and used for optimistic
// concurrency control (CAS) by the store — see ExecutionPlanStore.
type ExecutionPlan struct {
	ID           string
	WorkspaceID  string
	Scope        string
	Env          string
	Status       PlanStatus
	Version      int
	EntityRefs   []string
	RelationRefs []string
	PolicyRefs   []string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
