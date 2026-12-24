package kanban

import "time"

// AutoVerifyACMet and AutoVerifyProgress are the recognised auto-verify trigger
// values. Any other value (or nil) means the gate is manually resolved.
const (
	AutoVerifyACMet    = "ac-met"
	AutoVerifyProgress = "progress"
)

// Gate is a quality checkpoint a card must satisfy for a given lifecycle phase
// before it may advance.
type Gate struct {
	// CardID is the card the gate belongs to.
	CardID string `json:"card_id"`
	// Phase is the lifecycle phase the gate guards (e.g. "review", "tested").
	Phase string `json:"phase"`
	// Name is the gate's identifier within the phase (e.g. "build", "lint").
	Name string `json:"name"`
	// Description is the human-readable gate requirement.
	Description string `json:"description"`
	// Status is the current evaluation outcome.
	Status GateStatus `json:"status"`
	// Required reports whether this gate must pass before the phase completes.
	// A required gate that is pending or failed blocks status transition.
	Required bool `json:"required"`
	// AutoVerify holds the trigger name for automatic resolution (nil = manual).
	AutoVerify *string `json:"auto_verify,omitempty"`
	// Evidence is the free-form proof supplied when the gate is resolved.
	Evidence string `json:"evidence,omitempty"`
	// ResolvedAt is when the gate reached a terminal status (zero if pending).
	ResolvedAt time.Time `json:"resolved_at,omitempty"`
	// MetAt is the timestamp when the gate was met (nil if not yet met).
	MetAt *time.Time `json:"met_at,omitempty"`
}

// NewGate constructs a pending Gate.
//
// Validation rules:
//   - cardID, phase and name must be non-empty (ErrEmptyCardID / ErrEmptyGate).
func NewGate(cardID, phase, name, description string, required bool, autoVerify *string) (Gate, error) {
	if cardID == "" {
		return Gate{}, ErrEmptyCardID
	}
	if phase == "" || name == "" {
		return Gate{}, ErrEmptyGate
	}
	return Gate{
		CardID:      cardID,
		Phase:       phase,
		Name:        name,
		Description: description,
		Status:      GatePending,
		Required:    required,
		AutoVerify:  autoVerify,
	}, nil
}

// IsResolved reports whether the gate has reached a terminal status.
func (g Gate) IsResolved() bool {
	return g.Status == GatePassed || g.Status == GateSkipped
}

// Blocks reports whether the gate, in its current state, should prevent the
// card from advancing past the guarded phase. A failed or still-pending
// required gate blocks; passed or skipped does not. Optional gates never block.
func (g Gate) Blocks() bool {
	if !g.Required {
		return false
	}
	return g.Status == GatePending || g.Status == GateFailed
}

// BuildInitialGateTasks returns a slice of pending required Gates covering each
// phase in phases for the given card. Callers supply descriptive names via the
// phases slice — each entry produces one gate named after the phase itself.
func BuildInitialGateTasks(cardID string, phases []string) []Gate {
	out := make([]Gate, 0, len(phases))
	for _, p := range phases {
		g, err := NewGate(cardID, p, p, "", true, nil)
		if err != nil {
			continue
		}
		out = append(out, g)
	}
	return out
}

// ApplyAutoVerifyGates inspects card and resolves any gates whose AutoVerify
// trigger is satisfied by current card state. It returns a new slice with
// updates applied; the original is not mutated.
func ApplyAutoVerifyGates(card Card, gates []Gate) []Gate {
	out := make([]Gate, len(gates))
	copy(out, gates)
	now := time.Now()
	for i, g := range out {
		if g.IsResolved() || g.AutoVerify == nil {
			continue
		}
		switch *g.AutoVerify {
		case AutoVerifyACMet:
			if card.AllCriteriaMet() {
				out[i].Status = GatePassed
				out[i].MetAt = &now
				out[i].ResolvedAt = now
			}
		case AutoVerifyProgress:
			if card.Status == StatusDoing {
				out[i].Status = GatePassed
				out[i].MetAt = &now
				out[i].ResolvedAt = now
			}
		}
	}
	return out
}

// AreRequiredGatesMet reports whether every Required gate for the given phase
// has been resolved (passed or skipped). Returns true when there are no
// required gates for the phase.
func AreRequiredGatesMet(gates []Gate, phase string) bool {
	for _, g := range gates {
		if g.Phase == phase && g.Required && g.Blocks() {
			return false
		}
	}
	return true
}

// GetUnmetRequiredGates returns the subset of gates for phase that are Required
// and have not yet been resolved.
func GetUnmetRequiredGates(gates []Gate, phase string) []Gate {
	var out []Gate
	for _, g := range gates {
		if g.Phase == phase && g.Required && g.Blocks() {
			out = append(out, g)
		}
	}
	return out
}
