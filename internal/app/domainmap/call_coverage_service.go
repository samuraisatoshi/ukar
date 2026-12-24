package dmapp

// call_coverage_service.go — the call_coverage fact of each analyzed scope (CD-DOMAINMAP-SECURITY-ROLES).

import (
	"context"
	"fmt"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// CallCoverageService gives one call coverage fact for each analyzed scope of a workspace.
type CallCoverageService struct {
	states domainmap.ScopeStateRepo
	roles  domainmap.RoleCoverageReader
}

// NewCallCoverageService returns a service. Both arguments are required.
func NewCallCoverageService(states domainmap.ScopeStateRepo, roles domainmap.RoleCoverageReader) *CallCoverageService {
	return &CallCoverageService{states: states, roles: roles}
}

// CallCoverage gives the facts sorted by scope key. A read error is returned with context, never hidden.
func (s *CallCoverageService) CallCoverage(ctx context.Context, workspaceID string) ([]domainmap.CallCoverageFact, error) {
	states, err := s.states.GetAll(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("call coverage: scope states of %q: %w", workspaceID, err)
	}
	roles, err := s.roles.ScopeRoleCoverage(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("call coverage: role coverage of %q: %w", workspaceID, err)
	}
	out := make([]domainmap.CallCoverageFact, 0, len(states))
	for _, st := range states {
		f := domainmap.CallCoverageOf(st.ScopeKey)
		if rc, ok := roles[st.ScopeKey]; ok {
			rc := rc
			f.Roles = &rc
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ScopeKey < out[j].ScopeKey })
	return out, nil
}
