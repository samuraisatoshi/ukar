package dmapp

// analyze_roles.go — the security role step of analyze (CD-DOMAINMAP-SECURITY-ROLES).

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// persistRoles tags the entities of this run and replaces their roles. It runs after Persist, because the role
// rows need the entity rows. An error fails the analyze, so the caller never reads stale roles as current.
func (s *AnalyzeService) persistRoles(ctx context.Context, opts domainmap.ExtractOptions, scopeKey string, entities []domainmap.CodeEntity) ([]domainmap.EntityRole, error) {
	if s.roleTagger == nil && s.roleStore == nil {
		return nil, nil
	}
	if s.roleTagger == nil || s.roleStore == nil {
		return nil, fmt.Errorf("analyze: roles: the role tagger and the role store must be set together")
	}
	res, err := s.roleTagger.TagScope(ctx, opts.Root, entities)
	if err != nil {
		return nil, fmt.Errorf("analyze: roles: tag scope %q: %w", scopeKey, err)
	}
	fqns := make([]string, 0, len(entities))
	for _, e := range entities {
		fqns = append(fqns, e.FQN)
	}
	if err := s.roleStore.ReplaceScopeRoles(ctx, opts.WorkspaceID, scopeKey, fqns, res); err != nil {
		return nil, fmt.Errorf("analyze: roles: store scope %q: %w", scopeKey, err)
	}
	return res.Roles, nil
}
