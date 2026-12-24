package deploy

import "time"

// Gate represents a quality checkpoint that must be satisfied before a pipeline
// may advance past its associated stage.
//
// The ResolvedAt field is a plain struct field set by the caller; the domain
// never reads the system clock.
type Gate struct {
	// Pipeline is the ID of the pipeline this gate belongs to.
	Pipeline string `json:"pipeline"`
	// Stage is the deployment stage this gate guards.
	Stage Stage `json:"stage"`
	// Name is the unique name of the gate within its stage (e.g. "smoke-test").
	Name string `json:"name"`
	// Status is the current evaluation outcome.
	Status GateStatus `json:"status"`
	// Evidence is a human-readable justification or reference attached to the
	// gate outcome (e.g. a test report URL, a waiver note).
	Evidence string `json:"evidence"`
	// ResolvedAt is the wall-clock time the gate reached a terminal state,
	// supplied by the caller. Zero when still pending.
	ResolvedAt time.Time `json:"resolved_at"`
}

// NewGate constructs a validated Gate in the pending state.
//
// Validation rules:
//   - pipeline must be non-empty.
//   - stage must be a recognised Stage value (ErrInvalidEnv is not reused; an
//     invalid stage returns ErrManifestInvalid to avoid a proliferation of
//     sentinels without a dedicated ErrInvalidStage in the spec).
//   - name must be non-empty.
func NewGate(pipeline string, stage Stage, name string) (Gate, error) {
	if pipeline == "" {
		return Gate{}, ErrEmptyService
	}
	if !stage.Valid() {
		return Gate{}, ErrManifestInvalid
	}
	if name == "" {
		return Gate{}, ErrManifestInvalid
	}
	return Gate{
		Pipeline: pipeline,
		Stage:    stage,
		Name:     name,
		Status:   GateStatusPending,
	}, nil
}

// Blocks reports whether the gate is currently preventing the pipeline from
// advancing. A gate blocks when its status is pending or failed; passed and
// skipped gates do not block.
func (g Gate) Blocks() bool {
	return g.Status == GateStatusPending || g.Status == GateStatusFailed
}

// IsResolved reports whether the gate has reached a terminal outcome (passed,
// failed, or skipped). A pending gate is not resolved.
func (g Gate) IsResolved() bool {
	return g.Status != GateStatusPending
}
