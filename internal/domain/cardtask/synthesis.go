package cardtask

// ConflictFlag names a specific disagreement or risk surfaced across N
// ValidationReports that should be reviewed before integrating.
type ConflictFlag struct {
	TaskID string `json:"task_id"`
	Reason string `json:"reason"`
}

// IntegrationBrief is the condensed fan-in artefact produced from N
// CardTask.ValidationReport strings — the reduce step mirroring the
// TaskContract map step used at dispatch time (RF-16/RF-17 symmetry).
type IntegrationBrief struct {
	CardID           string         `json:"card_id"`
	TaskCount        int            `json:"task_count"`
	Summary          string         `json:"summary"`
	Conflicts        []ConflictFlag `json:"conflicts,omitempty"`
	ReadyToIntegrate bool           `json:"ready_to_integrate"`
}
