package domainmap

// sec_role_ports.go — ports of the security role step of analyze (CD-DOMAINMAP-SECURITY-ROLES).

import "context"

// SecRoleScopeResult is the roles of one scope run and the matches that no entity span holds.
type SecRoleScopeResult struct {
	Roles          []EntityRole
	Unplaced       int
	NoSpanEntities int
	// Files that were not scanned. Each count says that a missing tag there is not "no role".
	LargeFiles       int
	OutsideRootFiles int
	UnreadableFiles  int
	RulesHash        string
}

// SecRoleTagger reads the source files of a scope run and tags its entities. It never changes the entities.
type SecRoleTagger interface {
	TagScope(ctx context.Context, root string, entities []CodeEntity) (SecRoleScopeResult, error)
}

// EntityRoleStore replaces the roles of the entities of one scope run and records its coverage counts.
type EntityRoleStore interface {
	ReplaceScopeRoles(ctx context.Context, workspaceID, scopeKey string, fqns []string, res SecRoleScopeResult) error
}
