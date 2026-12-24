package reflexion

import "context"

// ReviewVerdict is the outcome of a reviewer cycle.
type ReviewVerdict string

const (
	VerdictAccept ReviewVerdict = "ACCEPT"
	VerdictReject ReviewVerdict = "REJECT"
	VerdictRevise ReviewVerdict = "REVISE"
)

// ThinkInput is the request DTO for a reflexion session.
type ThinkInput struct {
	Question  string            // required
	Context   map[string]string // optional enrichment passed to producer prompt
	Model     string            // Ollama model name; empty → use default
	MaxCycles int               // 1–5; 0 → default (3)
}

// ThinkResult is the producer's structured analysis for one cycle.
type ThinkResult struct {
	Analysis        string   `json:"analysis"`
	Pros            []string `json:"pros"`
	Cons            []string `json:"cons"`
	Recommendation  string   `json:"recommendation"`
	ConfidenceScore float64  `json:"confidence_score"`
}

// ReviewResult is the reviewer's structured critique for one cycle.
type ReviewResult struct {
	Verdict           ReviewVerdict `json:"verdict"`
	Issues            []string      `json:"issues"`
	RevisedConfidence float64       `json:"revised_confidence"`
	CritiqueSummary   string        `json:"critique_summary"`
}

// ThinkSession is the final output of a completed reflexion session.
type ThinkSession struct {
	Analysis        string        `json:"analysis"`
	Pros            []string      `json:"pros"`
	Cons            []string      `json:"cons"`
	Recommendation  string        `json:"recommendation"`
	ConfidenceScore float64       `json:"confidence_score"`
	CyclesRun       int           `json:"cycles_run"`
	FinalVerdict    ReviewVerdict `json:"final_verdict"`
}

// ProducerPort generates a structured analysis for a given question and context.
type ProducerPort interface {
	Produce(ctx context.Context, question string, context map[string]string, model string) (*ThinkResult, error)
}

// ReviewerPort critiques a ThinkResult and returns a structured verdict.
type ReviewerPort interface {
	Review(ctx context.Context, result *ThinkResult, model string) (*ReviewResult, error)
}
