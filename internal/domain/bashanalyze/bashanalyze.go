package bashanalyze

// Severity levels for findings.
type Severity string

const (
	SeverityCritical Severity = "CRITICAL"
	SeverityHigh     Severity = "HIGH"
	SeverityMedium   Severity = "MEDIUM"
	SeverityLow      Severity = "LOW"
	SeverityInfo     Severity = "INFO"
)

// CheckCategory groups related rules.
type CheckCategory string

const (
	CategorySecurity      CheckCategory = "security"
	CategoryPortability   CheckCategory = "portability"
	CategoryBestPractice  CheckCategory = "best_practice"
)

// BashAnalyzeInput is the request DTO.
type BashAnalyzeInput struct {
	ScriptPath string   // file path (optional; used for display only)
	Content    string   // raw script content (required)
	Checks     []string // categories to run; empty = all
}

// BashAnalyzeFinding is one detected issue.
type BashAnalyzeFinding struct {
	Severity    Severity      `json:"severity"`
	Category    CheckCategory `json:"category"`
	Rule        string        `json:"rule"`
	Line        int           `json:"line"`
	Column      int           `json:"column,omitempty"`
	Message     string        `json:"message"`
	FixHint     string        `json:"fix_hint,omitempty"`
	MatchedText string        `json:"matched_text,omitempty"`
}

// BashAnalyzeResult is the complete analysis output.
type BashAnalyzeResult struct {
	ScriptPath    string               `json:"script_path,omitempty"`
	Findings      []BashAnalyzeFinding `json:"findings"`
	Score         int                  `json:"score"`          // 0–100; 100 = no issues
	Summary       string               `json:"summary"`
	ShellcheckRan bool                 `json:"shellcheck_ran"` // true if shellcheck was available and used
}

// AnalyzerPort is the domain port for bash static analysis.
type AnalyzerPort interface {
	Analyze(input *BashAnalyzeInput) (*BashAnalyzeResult, error)
}
