package domainmap

// DomainView is a named, re-runnable graph query scoped to a specific
// workspace. Views allow users and tools to save frequently used queries by
// name and retrieve their results without repeating the query string on every
// invocation.
//
// The Query field is interpreted by the query engine in the infra layer; the
// domain treats it as an opaque string. Common query languages include a
// subset of Cypher, a custom DSL, or a structured filter expression.
type DomainView struct {
	// Name uniquely identifies this view within the workspace. Used as the
	// primary key for retrieval and deletion.
	Name string

	// Query is the graph-query expression that this view executes. Opaque to
	// the domain; interpreted by the query engine in internal/infra.
	Query string

	// WorkspaceID scopes this view to a specific analysis workspace.
	WorkspaceID string
}
