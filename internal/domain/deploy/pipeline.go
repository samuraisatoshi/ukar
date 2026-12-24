package deploy

import "time"

// PipelineEvent records a single status transition in the pipeline's history.
// The At timestamp is a plain field set by the caller; the domain never reads
// the system clock.
type PipelineEvent struct {
	// Status is the status the pipeline moved to at this event.
	Status PipelineStatus `json:"status"`
	// Stage is the execution stage at the time of the event.
	Stage Stage `json:"stage"`
	// At is the wall-clock time the event occurred, supplied by the caller.
	At time.Time `json:"at"`
	// Note is an optional human-readable annotation for the event.
	Note string `json:"note"`
}

// Pipeline is the aggregate root for a single deployment pipeline run. It
// tracks the lifecycle of a deployment from creation through promotion or
// failure.
//
// The struct carries no behaviour that depends on wall-clock time; timestamps
// are assigned by the application layer via the Clock port.
type Pipeline struct {
	// ID is the stable unique identifier for this pipeline run.
	ID string `json:"id"`
	// Service is the logical service name being deployed.
	Service string `json:"service"`
	// Env is the target deployment environment.
	Env Env `json:"env"`
	// Status is the current lifecycle status.
	Status PipelineStatus `json:"status"`
	// Stage is the current execution stage.
	Stage Stage `json:"stage"`
	// Version is the semantic version or image tag being deployed.
	Version string `json:"version"`
	// History is the ordered sequence of status transition events.
	History []PipelineEvent `json:"history"`
}

// NewPipeline constructs a validated Pipeline in the pending state.
//
// Validation rules:
//   - id must be non-empty (ErrEmptyService is reused for the id check; a
//     dedicated sentinel is not defined for pipeline ID to avoid proliferation).
//   - service must be non-empty (ErrEmptyService).
//   - env must be a recognised value (ErrInvalidEnv).
//
// The history slice is always initialised as an empty (non-nil) slice.
func NewPipeline(id, service, version string, env Env) (Pipeline, error) {
	if id == "" {
		return Pipeline{}, ErrEmptyService
	}
	if service == "" {
		return Pipeline{}, ErrEmptyService
	}
	if !env.Valid() {
		return Pipeline{}, ErrInvalidEnv
	}

	return Pipeline{
		ID:      id,
		Service: service,
		Env:     env,
		Status:  PipelineStatusPending,
		Stage:   StagePreflight,
		Version: version,
		History: []PipelineEvent{},
	}, nil
}

// ApplyEvent appends a PipelineEvent to the pipeline's history and updates the
// current Status and Stage to match the event. It validates the FSM transition
// before applying.
//
// The event's At field must be set by the caller before calling ApplyEvent;
// this method does not modify it.
func (p *Pipeline) ApplyEvent(ev PipelineEvent) error {
	if !CanTransition(p.Status, ev.Status) {
		return ErrInvalidTransition
	}
	p.Status = ev.Status
	p.Stage = ev.Stage
	p.History = append(p.History, ev)
	return nil
}
