package agentrules

// EagerTotal is the name that an Overrun carries for the total of the eager layers.
const EagerTotal = "loaded at start"

// Budget limits the tokens of the layers. Layers maps a layer name to its limit.
// Eager limits the total of the eager layers. A limit of 0 means no limit for the total.
type Budget struct {
	Layers map[string]int
	Eager  int
}

// Overrun is a layer, or the total of the eager layers, that is over its limit.
type Overrun struct {
	Layer  string
	Tokens int
	Max    int
}

// DefaultBudget holds the limits of card CD-AGENT-RULES-SINGLE-SOURCE.
// Kernel and global file 600 tokens, a pointer file 400, the total 4,000, the memory index 2,400 (the owner raised it from 2,000).
func DefaultBudget() Budget {
	return Budget{
		Layers: map[string]int{"guardrails.md": 600, "AGENTS.md": 400, "CLAUDE.md": 400, "~/AGENTS.md (global)": 600, "MEMORY.md": 2400},
		Eager:  4000,
	}
}

// FindOverruns returns the layers that are over their limit, in the order of the layers.
// The total of the eager layers comes last, when it is over its limit.
func FindOverruns(layers []Layer, b Budget) []Overrun {
	var out []Overrun
	eager := 0
	for _, l := range layers {
		if l.Eager() {
			eager += l.Tokens()
		}
		if limit, ok := b.Layers[l.Name()]; ok && l.Tokens() > limit {
			out = append(out, Overrun{Layer: l.Name(), Tokens: l.Tokens(), Max: limit})
		}
	}
	if b.Eager > 0 && eager > b.Eager {
		out = append(out, Overrun{Layer: EagerTotal, Tokens: eager, Max: b.Eager})
	}
	return out
}
