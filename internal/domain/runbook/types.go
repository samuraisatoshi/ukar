package runbook

import (
	"fmt"
	"strings"
)

// RunbookType classifies a runbook so agents can discover the right one by
// intent. Types are a small canonical set (see CanonicalTypes); an empty type
// stays valid for backward compatibility with untyped runbooks.
type RunbookType string

const (
	// TypeWorkspaceReusable marks a runbook invoked frequently in the workspace
	// — recurring, routine operations worth registering and reusing.
	TypeWorkspaceReusable RunbookType = "workspace-reusable"
	// TypeOneShot marks a disposable, single-run (ad-hoc) runbook — a candidate
	// for cleanup via runbook.prune once it has been executed.
	TypeOneShot RunbookType = "one-shot"
	// TypeDeployment marks a compiled deployment runbook (EP-DEPLOYMENT-RUNBOOKS):
	// generated deterministically by deploy.runbook-compile from the manifest,
	// idempotent, versioned by recompile — never hand-authored.
	TypeDeployment RunbookType = "deployment"
	// TypeInfraProvision marks a compiled infra-provisioning runbook
	// (EP-ICG-EXECUTION-PLAN): generated deterministically by an
	// ICGExecutionPlan reaching status=compiled, idempotent, versioned by
	// recompile — never hand-authored. Distinct from TypeDeployment: this is
	// ICG graph-driven infra provisioning (terraform), not an app deploy from
	// a service manifest.
	TypeInfraProvision RunbookType = "infra-provision"
)

// TypeInfo describes a canonical runbook type and how it is meant to be used.
type TypeInfo struct {
	Name        RunbookType `json:"name"`
	Description string      `json:"description"`
}

// canonicalTypes is the ordered registry of canonical runbook types. Extend
// this slice to add a type; nothing else in the domain needs to change.
var canonicalTypes = []TypeInfo{
	{
		Name:        TypeWorkspaceReusable,
		Description: "Runbook chamado com frequência no workspace — operações recorrentes de rotina que valem ser registradas e reutilizadas.",
	},
	{
		Name:        TypeOneShot,
		Description: "Runbook ad-hoc, descartável, de execução única — candidato a limpeza via runbook.prune depois de executado.",
	},
	{
		Name:        TypeDeployment,
		Description: "Runbook de deployment compilado deterministicamente pelo deploy.runbook-compile a partir do manifest — idempotente, versionado por recompilação, nunca autorado à mão.",
	},
	{
		Name:        TypeInfraProvision,
		Description: "Runbook de provisionamento de infra compilado deterministicamente por um ICGExecutionPlan (grafo ICG, terraform) — idempotente, versionado por recompilação, nunca autorado à mão.",
	},
}

// CanonicalTypes returns the canonical runbook types with their usage
// descriptions. The result is a copy so callers cannot mutate the registry.
func CanonicalTypes() []TypeInfo {
	out := make([]TypeInfo, len(canonicalTypes))
	copy(out, canonicalTypes)
	return out
}

// IsCanonicalType reports whether t is one of the canonical types.
func IsCanonicalType(t RunbookType) bool {
	for _, ti := range canonicalTypes {
		if ti.Name == t {
			return true
		}
	}
	return false
}

// ChainCondition selects when a chained runbook is followed, based on the
// outcome of the runbook that declares the link.
type ChainCondition string

const (
	// OnSuccess follows the link only when the current runbook succeeded.
	OnSuccess ChainCondition = "on_success"
	// OnFailure follows the link only when the current runbook failed/aborted.
	OnFailure ChainCondition = "on_failure"
	// Always follows the link regardless of outcome.
	Always ChainCondition = "always"
)

func (c ChainCondition) valid() bool {
	switch c {
	case OnSuccess, OnFailure, Always:
		return true
	default:
		return false
	}
}

// Matches reports whether this condition fires for the given run status.
func (c ChainCondition) Matches(status RunStatus) bool {
	switch c {
	case Always:
		return true
	case OnSuccess:
		return status == RunSucceeded
	case OnFailure:
		return status == RunFailed || status == RunAborted
	default:
		return false
	}
}

// ChainLink points at another runbook to run next when When matches the
// outcome — the building block of runbook chaining (workflow-like sequencing).
type ChainLink struct {
	RunbookID string         `json:"runbook_id"`
	When      ChainCondition `json:"when"`
}

// validateChain enforces per-link invariants: each link must reference a
// runbook, use a valid condition, and never point at self (a trivial infinite
// loop). Cross-runbook existence/cycle checks live in the application layer,
// which can resolve referenced runbooks.
func validateChain(selfID string, chain []ChainLink) error {
	for i, l := range chain {
		if strings.TrimSpace(l.RunbookID) == "" {
			return fmt.Errorf("%w: chain[%d].runbook_id is required", ErrInvalidChain, i)
		}
		if !l.When.valid() {
			return fmt.Errorf("%w: chain[%d].when must be on_success|on_failure|always, got %q", ErrInvalidChain, i, l.When)
		}
		if l.RunbookID == selfID {
			return fmt.Errorf("%w: chain[%d] must not reference itself (%q)", ErrInvalidChain, i, selfID)
		}
	}
	return nil
}
