package formalspec

// FormalSpec is the aggregate root for formal specification documents.
// It captures the behavioural contract of a system component as a set of
// invariant properties and the constraints that must hold over them.
type FormalSpec struct {
	ID          string
	Title       string
	Constraints []string
	Properties  []string
	Status      string
}

// Valid status values for a FormalSpec.
const (
	StatusDraft     = "draft"
	StatusValidated = "validated"
	StatusRejected  = "rejected"
)

// AnalyzeResult is returned by Analyze.
type AnalyzeResult struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Complete    bool     `json:"complete"`
	Missing     []string `json:"missing,omitempty"`
	Suggestions []string `json:"suggestions,omitempty"`
}

// ValidateResult is returned by Validate.
type ValidateResult struct {
	ID     string   `json:"id"`
	Valid  bool     `json:"valid"`
	Errors []string `json:"errors,omitempty"`
}

// ReportResult is returned by Report.
type ReportResult struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Status      string   `json:"status"`
	Summary     string   `json:"summary"`
	Constraints []string `json:"constraints"`
	Properties  []string `json:"properties"`
}
