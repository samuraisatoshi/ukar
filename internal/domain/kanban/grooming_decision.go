package kanban

// DecidingLayer identifies which layer of the governance stack produced a
// grooming verdict (EP-078 architecture). It makes every decision auditable:
// which layer decided, and whether a human override was involved.
type DecidingLayer string

const (
	// LayerDeterministic (L0/L2) — the deterministic backbone + policy decided.
	LayerDeterministic DecidingLayer = "L0"
	// LayerAdvisory (L1) — the LLM attached a non-blocking advisory note.
	LayerAdvisory DecidingLayer = "L1"
	// LayerOverride (L4) — a sanctioned, evidence-backed human override decided.
	LayerOverride DecidingLayer = "L4"
)

// GroomingDecisionRecord is the immutable observability record (L5) emitted for
// every grooming classification. It carries the deterministic key
// (ContentHash), the inputs, the verdict, the confidence, and the deciding
// layer — enough to measure flakiness and false-positives offline. No PII.
type GroomingDecisionRecord struct {
	CardID                        string        `json:"card_id"`
	ContentHash                   string        `json:"content_hash"`
	SddComplete                   bool          `json:"sdd_complete"`
	TlaRequired                   bool          `json:"tla_required"`
	Blocked                       bool          `json:"blocked"`
	Confidence                    float64       `json:"confidence"`
	InvariantCount                int           `json:"invariant_count"`
	HasNondeterministicStateSpace bool          `json:"has_nondeterministic_state_space"`
	DecidingLayer                 DecidingLayer `json:"deciding_layer"`
}

// FlakinessReport is the exposed metric over a set of decision records: whether
// any content hash produced divergent verdicts (flakiness — should be 0 by
// construction after W1+W2), plus the count of sanctioned L4 overrides (a
// proxy for TLA false-positives that had to be corrected).
type FlakinessReport struct {
	TotalRecords   int      `json:"total_records"`
	DistinctHashes int      `json:"distinct_hashes"`
	FlakyHashes    []string `json:"flaky_hashes,omitempty"`
	Flaky          bool     `json:"flaky"`
	OverrideCount  int      `json:"override_count"`
}

// MeasureFlakiness is a pure function (EP-078 W3): it groups records by content
// hash in first-seen order (deterministic, no map-iteration nondeterminism) and
// flags any hash whose (sdd_complete, tla_required, blocked) verdict diverges
// across records. It also counts L4 overrides. Identical input → identical report.
func MeasureFlakiness(records []GroomingDecisionRecord) FlakinessReport {
	byHash := make(map[string][]GroomingDecisionRecord)
	order := make([]string, 0)
	overrides := 0
	for _, r := range records {
		if _, seen := byHash[r.ContentHash]; !seen {
			order = append(order, r.ContentHash)
		}
		byHash[r.ContentHash] = append(byHash[r.ContentHash], r)
		if r.DecidingLayer == LayerOverride {
			overrides++
		}
	}

	var flaky []string
	for _, h := range order {
		rs := byHash[h]
		first := rs[0]
		for _, r := range rs[1:] {
			if r.SddComplete != first.SddComplete ||
				r.TlaRequired != first.TlaRequired ||
				r.Blocked != first.Blocked {
				flaky = append(flaky, h)
				break
			}
		}
	}

	return FlakinessReport{
		TotalRecords:   len(records),
		DistinctHashes: len(order),
		FlakyHashes:    flaky,
		Flaky:          len(flaky) > 0,
		OverrideCount:  overrides,
	}
}
