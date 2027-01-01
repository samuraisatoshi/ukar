package formalspec

import (
	"context"
	"errors"
	"time"
)

// SuccessLine is the line a model checker prints when it checks the whole state space with no error.
const SuccessLine = "Model checking completed. No error has been found."

// ResultClass labels one exit code of the model checker. Spec CD-TLC-RS-NATIVE.
type ResultClass string

// Result classes of a model checker run.
const (
	ClassOK          ResultClass = "ok"
	ClassAssumeFalse ResultClass = "assume_false"
	ClassDeadlock    ResultClass = "deadlock"
	ClassInvariant   ResultClass = "invariant"
	ClassTemporal    ResultClass = "temporal"
	ClassAssert      ResultClass = "assert"
	ClassEvalError   ResultClass = "eval_error"
	ClassSpecError   ResultClass = "spec_error"
	ClassCfgError    ResultClass = "cfg_error"
	ClassUsageError  ResultClass = "usage_error"
	ClassRefused     ResultClass = "refused"
	ClassDefect      ResultClass = "defect"
	ClassLimit         ResultClass = "limit"
	ClassQualityWeak   ResultClass = "quality_weak"
	ClassOntologyGap   ResultClass = "ontology_gap"
	ClassInductiveFail ResultClass = "inductive_fail"
	ClassOther         ResultClass = "other"
)

// ClassifyExit maps an exit code of the model checker to a result class.
func ClassifyExit(code int) ResultClass {
	switch code {
	case 0:
		return ClassOK
	case 1:
		return ClassUsageError
	case 2:
		return ClassRefused
	case 3:
		return ClassDefect
	case 4:
		return ClassLimit
	case 5:
		return ClassQualityWeak
	case 6:
		return ClassOntologyGap
	case 7:
		return ClassInductiveFail
	case 10:
		return ClassAssumeFalse
	case 11:
		return ClassDeadlock
	case 12:
		return ClassInvariant
	case 13:
		return ClassTemporal
	case 14:
		return ClassAssert
	case 75, 76, 77:
		return ClassEvalError
	case 150:
		return ClassSpecError
	case 151:
		return ClassCfgError
	default:
		return ClassOther
	}
}

// EngineInfo names the engine binary that gave a result.
type EngineInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// CheckRequest asks the engine to check one spec. The paths are absolute.
type CheckRequest struct {
	SpecPath           string
	ConfigPath         string
	Timeout            time.Duration
	AuditStrict        bool
	CheckVacuityStrict bool
	TraceJSONPath      string
}

// CheckResult is the verdict of one run.
type CheckResult struct {
	Class    ResultClass
	Valid    bool
	TimedOut bool
	ExitCode int
	Output   string
	Engine   EngineInfo
	Duration time.Duration
}

// ParseResult is the verdict of a parse and semantic check of one spec text.
type ParseResult struct {
	Valid    bool
	Class    ResultClass
	ExitCode int
	Errors   []string
	Engine   EngineInfo
}

// ErrEngineUnavailable marks an engine that is missing, not pinned or broken.
var ErrEngineUnavailable = errors.New("model checker engine is not available")

// ModelChecker is the port to a TLA+ model checker engine.
type ModelChecker interface {
	// Engine fails with ErrEngineUnavailable when the engine is missing or its version is not pinned.
	Engine() (EngineInfo, error)
	// Check runs the engine. A bad verdict is a result. An error means the engine did not finish.
	Check(ctx context.Context, req CheckRequest) (CheckResult, error)
	// Parse checks the syntax and the semantics of a spec text. A bad spec is a result.
	Parse(ctx context.Context, spec string) (ParseResult, error)
}
