package kanban

import "strings"

// transitions is the canonical card-status finite-state machine. It maps each
// status to the set of statuses reachable in a single move. Terminal states
// (done, discarded) map to an empty set. The table is the single source of
// truth for CanMove and AllowedTransitions and is intentionally declared as an
// unexported package var so tests can assert its shape.
var transitions = map[CardStatus][]CardStatus{
	StatusBacklog:   {StatusGrooming, StatusDiscarded},
	StatusGrooming:  {StatusReady, StatusBacklog, StatusDiscarded},
	StatusReady:     {StatusDoing, StatusBacklog, StatusDiscarded},
	StatusDoing:     {StatusReview, StatusBlocked, StatusDiscarded},
	StatusReview:    {StatusTested, StatusDoing, StatusBlocked},
	StatusBlocked:   {StatusDoing, StatusReady, StatusDiscarded},
	StatusTested:    {StatusDone, StatusDoing},
	StatusDone:      {},
	StatusDiscarded: {},
}

// AllowedTransitions returns the statuses reachable from `from` in a single
// move. The returned slice is a fresh copy the caller may mutate freely. An
// unknown status yields an empty slice.
func AllowedTransitions(from CardStatus) []CardStatus {
	src := transitions[from]
	out := make([]CardStatus, len(src))
	copy(out, src)
	return out
}

// CanMove reports whether a single transition from -> to is permitted by the
// FSM. It does not evaluate pre-conditions such as WIP limits or grooming —
// those are enforced by the application layer on top of this structural check.
func CanMove(from, to CardStatus) bool {
	if !from.Valid() || !to.Valid() {
		return false
	}
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// IsTerminal reports whether a status has no outgoing transitions.
func IsTerminal(s CardStatus) bool {
	return len(transitions[s]) == 0
}

// Action describes the next recommended governance step for a card: the intent
// label, the target status to move to (empty when no move applies), and a
// human-readable description. It mirrors the legacy governance-next-step
// oracle but is computed by a pure function.
type Action struct {
	// Intent is a short verb identifying the step (e.g. "groom", "implement").
	Intent string
	// ToStatus is the status the card should move to next (empty if none).
	ToStatus CardStatus
	// Description explains what the step accomplishes.
	Description string
	// Blocked reports whether the recommended step is currently blocked by an
	// unmet pre-condition (described in Description).
	Blocked bool
	// Tool is the MCP tool name to call to execute this step (optional).
	Tool string `json:"tool,omitempty"`
	// Args are the arguments to pass to Tool (optional).
	Args map[string]string `json:"args,omitempty"`
	// Advisory carries non-blocking informational notes (e.g. name convention hints).
	Advisory string `json:"advisory,omitempty"`
	// KBHint suggests capturing knowledge to the workspace KB (CD-963).
	KBHint string `json:"kb_hint,omitempty"`
	// WorkType classifies the card's SDLC playbook type (CD-SWARM-05).
	WorkType WorkType `json:"work_type,omitempty"`
	// PlaybookSteps lists the ordered checklist for (WorkType, Status).
	PlaybookSteps []PlaybookStep `json:"playbook_steps,omitempty"`
	// Principles lists relevant atomic principle IDs to apply and cite.
	Principles []string `json:"principles,omitempty"`
	// OntologyBrief delivers proactive domain knowledge for the card when available.
	OntologyBrief string `json:"ontology_brief,omitempty"`
	// MethodologyHint reminds agents to plan, check KB/tips, and model algorithms in Spock (v1.15.1).
	MethodologyHint string `json:"methodology_hint,omitempty"`
}

var formalSpecKeywords = []string{
	"algorithm", "algoritmo", "fsm", "state machine", "concurren", "deadlock",
	"protocol", "consensus", "lock", "retry", "scheduler", "routing", "parser",
}

func needsFormalSpecHint(c Card) bool {
	hay := strings.ToLower(c.Title + " " + c.Description)
	for _, kw := range formalSpecKeywords {
		if strings.Contains(hay, kw) {
			return true
		}
	}
	return false
}

func methodologyHintFor(c Card) string {
	switch c.Status {
	case StatusGrooming, StatusReady, StatusDoing:
		base := "Think -> plan -> validate before coding. Query workspace_kb-search and workspace_tip-search."
		if needsFormalSpecHint(c) {
			return base + " Non-blocking notice: this card mentions algorithm/FSM/protocol/concurrency logic — consider validating it with a Spock formal spec (formal-spec_*) first."
		}
		return base
	default:
		return ""
	}
}

// NextStep returns the recommended governance action for a card given its
// current status and structural readiness. It is a pure function: it reads only
// the card's own fields and never performs I/O.
func NextStep(c Card) Action {
	switch c.Status {
	case StatusBacklog:
		return Action{Intent: "groom", ToStatus: StatusGrooming,
			Description: "Move to grooming to define spec and acceptance criteria."}
	case StatusGrooming:
		if !c.IsGroomed() {
			return Action{Intent: "groom", ToStatus: StatusGrooming, Blocked: true,
				Description:     "Link a scope doc and add at least 2 acceptance criteria before readying.",
				MethodologyHint: methodologyHintFor(c)}
		}
		return Action{
			Intent:          "grooming-validate",
			ToStatus:        StatusGrooming,
			Description:     "Run grooming-validate to classify complexity and check AC quality.",
			Tool:            "kanban.grooming-validate",
			Args:            map[string]string{"card_id": c.ID},
			MethodologyHint: methodologyHintFor(c),
		}
	case StatusReady:
		if ok, err := c.ReadyForDoing(); !ok {
			return Action{Intent: "prepare", ToStatus: StatusDoing, Blocked: true,
				Description:     "Cannot start: " + err.Error(),
				MethodologyHint: methodologyHintFor(c)}
		}
		return Action{Intent: "implement", ToStatus: StatusDoing,
			Description:     "Pre-conditions met — move to doing and begin work.",
			MethodologyHint: methodologyHintFor(c)}
	case StatusDoing:
		return Action{Intent: "review", ToStatus: StatusReview,
			Description:     "Submit work for review.",
			MethodologyHint: methodologyHintFor(c)}
	case StatusReview:
		return Action{Intent: "verify", ToStatus: StatusTested,
			Description: "Review passed — move to tested and run verification."}
	case StatusBlocked:
		return Action{Intent: "unblock", ToStatus: StatusDoing,
			Description: "Resolve the blocker and return to doing."}
	case StatusTested:
		if !c.AllCriteriaMet() {
			return Action{Intent: "complete", ToStatus: StatusDone, Blocked: true,
				Description: "All acceptance criteria must be met before done."}
		}
		return Action{Intent: "complete", ToStatus: StatusDone,
			Description: "All criteria met — move to done."}
	default: // done, discarded
		return Action{Intent: "none", Description: "Card is in a terminal state."}
	}
}

// NextStepWithGates extends NextStep by incorporating pending gates for the
// card's current phase. When a grooming-phase gate is blocking (pending or
// failed), the action is blocked and the caller must resolve the gate before
// the card can advance to ready.
func NextStepWithGates(c Card, gates []Gate) Action {
	base := NextStep(c)
	if c.Status != StatusGrooming {
		return base
	}
	// If grooming-validate has not been run yet (no gates), recommend it.
	if len(gates) == 0 {
		return base
	}
	// If all gates are resolved (passed/skipped), recommend ready.
	for _, g := range gates {
		if g.Blocks() {
			return Action{
				Intent:      "resolve-gates",
				ToStatus:    StatusGrooming,
				Blocked:     true,
				Description: "Grooming gate pending: " + g.Name + " — " + g.Description,
			}
		}
	}
	return Action{Intent: "ready", ToStatus: StatusReady,
		Description: "Grooming gates resolved — move to ready."}
}
