// Package workspacehealth defines the domain model for workspace health
// monitoring: dependency graphs, probe engines, circuit breakers, and
// degradation history. All types are stdlib-only; ports are declared here and
// implemented in internal/infra and internal/app.
package workspacehealth

import "errors"

var (
	// ErrCyclicDependency is returned when adding a dependency edge would
	// create a cycle in the workspace dependency graph.
	ErrCyclicDependency = errors.New("workspacehealth: cyclic dependency detected")

	// ErrWorkspaceNotFound is returned when a workspace_id does not exist in
	// the dependency graph or workspace registry.
	ErrWorkspaceNotFound = errors.New("workspacehealth: workspace not found")

	// ErrSelfDependency is returned when a workspace attempts to depend on itself.
	ErrSelfDependency = errors.New("workspacehealth: workspace cannot depend on itself")
)
