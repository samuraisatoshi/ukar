package domainmap

// call_coverage.go — the call coverage fact of one analyzed scope (CD-DOMAINMAP-SECURITY-ROLES).

import (
	"context"
	"strings"
)

// ScopeRoleCoverage is the coverage of the last role step of a scope (table dm_scope_role_coverage).
type ScopeRoleCoverage struct {
	UnplacedMatches  int
	NoSpanEntities   int
	LargeFiles       int
	OutsideRootFiles int
	UnreadableFiles  int
	RulesHash        string
}

// CallCoverageFact says how complete the call graph of one scope is.
// Measured false means the contract suite has no claim for the language: treat the call graph as unknown.
// Roles nil means the scope has no role step on record.
type CallCoverageFact struct {
	ScopeKey    string
	Root        string
	Language    string
	Mode        ExtractMode
	Measured    bool
	Gaps        []CallKind
	NoCallEdges bool
	Roles       *ScopeRoleCoverage
}

// RoleCoverageReader reads the role coverage rows of a workspace, keyed by scope key.
type RoleCoverageReader interface {
	ScopeRoleCoverage(ctx context.Context, workspaceID string) (map[string]ScopeRoleCoverage, error)
}

// CallCoverageOf builds the fact of a scope from its key (root|language|mode, see ComputeScopeKey).
// An empty language is a mixed scope: it is not measured.
func CallCoverageOf(scopeKey string) CallCoverageFact {
	f := CallCoverageFact{ScopeKey: scopeKey}
	rest := scopeKey
	if i := strings.LastIndex(rest, "|"); i >= 0 {
		f.Mode, rest = ExtractMode(rest[i+1:]), rest[:i]
	}
	if i := strings.LastIndex(rest, "|"); i >= 0 {
		f.Language, f.Root = rest[i+1:], rest[:i]
	} else {
		f.Root = rest
	}
	if f.Language == "" || f.Mode == "" {
		return f
	}
	c, ok := CallCapabilityFor(f.Language, f.Mode)
	f.Measured = ok
	if ok {
		f.Gaps, f.NoCallEdges = c.Gaps(), c.NoCallEdges
	}
	return f
}
