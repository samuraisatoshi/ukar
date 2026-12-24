package iac

// Drift represents a single detected configuration difference between the
// desired state (Want) and the observed live state (Got) for a resource field.
// All fields are plain values set by the application layer; the domain never
// computes them from the system clock or network.
type Drift struct {
	// Domain is the name of the IaC domain that owns the affected resource.
	Domain string `json:"domain"`
	// Resource is the name of the resource where the drift was detected.
	Resource string `json:"resource"`
	// Kind classifies the nature of the drift.
	Kind DriftKind `json:"kind"`
	// Field is the attribute path where the drift was detected
	// (e.g. "spec.containers[0].image").
	Field string `json:"field"`
	// Want is the value declared in the desired state (the plan).
	Want string `json:"want"`
	// Got is the value observed in the live infrastructure.
	Got string `json:"got"`
}

// DriftReport aggregates all drifts detected in a single reconciliation pass
// for one or more IaC domains.
type DriftReport struct {
	// Drifts is the ordered list of detected drift entries. A nil or empty
	// slice means no drift was found.
	Drifts []Drift `json:"drifts"`
}

// Clean reports whether the report contains no drifts. A clean report means
// the observed live infrastructure matches the desired state recorded in the
// most recent plan.
func (r DriftReport) Clean() bool {
	return len(r.Drifts) == 0
}
