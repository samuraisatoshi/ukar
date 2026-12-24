// Package deploy defines the domain model for the deploy bounded context:
// manifests, pipelines, gates, RBAC policies, and the pure pipeline
// finite-state machine that governs deployment lifecycle transitions.
//
// Layering rule: this package is stdlib-only and MUST NOT import
// internal/app or internal/infra. Ports (interfaces) are declared here;
// implementations live in the infra/app layers and are wired at the
// composition root. The domain never reads the system clock — timestamps are
// supplied by the application layer through the Clock port.
package deploy

import "github.com/samuraisatoshi/ukar/internal/domain/shared"

// PipelineStatus is the lifecycle state of a deployment pipeline run.
type PipelineStatus string

const (
	// PipelineStatusPending means the pipeline has been created but not yet started.
	PipelineStatusPending PipelineStatus = "pending"
	// PipelineStatusRunning means the pipeline is actively executing.
	PipelineStatusRunning PipelineStatus = "running"
	// PipelineStatusPromoted means the deployment succeeded and is live.
	PipelineStatusPromoted PipelineStatus = "promoted"
	// PipelineStatusRolledBack means a previous promotion was rolled back.
	PipelineStatusRolledBack PipelineStatus = "rolled_back"
	// PipelineStatusFailed means the pipeline encountered an unrecoverable error.
	PipelineStatusFailed PipelineStatus = "failed"
	// PipelineStatusCancelled means the pipeline was cancelled before completion.
	PipelineStatusCancelled PipelineStatus = "cancelled"
)

// Valid reports whether s is one of the recognised pipeline statuses.
func (s PipelineStatus) Valid() bool {
	switch s {
	case PipelineStatusPending, PipelineStatusRunning, PipelineStatusPromoted,
		PipelineStatusRolledBack, PipelineStatusFailed, PipelineStatusCancelled:
		return true
	default:
		return false
	}
}

// Stage is the current execution stage within a running pipeline.
type Stage string

const (
	// StagePreflight is the pre-deployment validation stage.
	StagePreflight Stage = "preflight"
	// StageDeploy is the active deployment stage.
	StageDeploy Stage = "deploy"
	// StageVerify is the post-deployment verification stage.
	StageVerify Stage = "verify"
	// StageDone means all stages have completed.
	StageDone Stage = "done"
)

// Valid reports whether s is one of the recognised stages.
func (s Stage) Valid() bool {
	switch s {
	case StagePreflight, StageDeploy, StageVerify, StageDone:
		return true
	default:
		return false
	}
}

// GateStatus is the outcome of a deployment gate evaluation.
type GateStatus string

const (
	// GateStatusPending means the gate has not yet been evaluated.
	GateStatusPending GateStatus = "pending"
	// GateStatusPassed means the gate's evidence was accepted.
	GateStatusPassed GateStatus = "passed"
	// GateStatusFailed means the gate's evidence was rejected.
	GateStatusFailed GateStatus = "failed"
	// GateStatusSkipped means the gate was explicitly waived with justification.
	GateStatusSkipped GateStatus = "skipped"
)

// Valid reports whether g is one of the recognised gate statuses.
func (g GateStatus) Valid() bool {
	switch g {
	case GateStatusPending, GateStatusPassed, GateStatusFailed, GateStatusSkipped:
		return true
	default:
		return false
	}
}

// Env is an alias for shared.Env — the canonical deployment environment type.
type Env = shared.Env

const (
	EnvDev     = shared.EnvDev
	EnvQA      = shared.EnvQA
	EnvHml     = shared.EnvHml
	EnvStaging = shared.EnvStaging
	EnvProd    = shared.EnvProd
)
