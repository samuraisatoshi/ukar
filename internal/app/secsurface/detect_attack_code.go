package secsurfaceapp

// detect_attack_code.go — attack paths in the call graph: http_handler to db_access with no auth_middleware (CD-SECSURF-ATTACK-PATHS).
// A missing call edge is not proof of safety: a handler in a scope with call gaps gives needs_evidence, never pass.

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// CodeGraphReader reads the role tags, the call edges and the entity files of a workspace.
type CodeGraphReader interface {
	Roles(ctx context.Context, workspaceID string) ([]domainmap.EntityRole, error)
	Calls(ctx context.Context, workspaceID string) ([]domainmap.Relation, error)
	EntityFiles(ctx context.Context, workspaceID string, fqns []string) (map[string]string, error)
}

// CallCoverageReader gives the call coverage fact of each analyzed scope.
type CallCoverageReader interface {
	CallCoverage(ctx context.Context, workspaceID string) ([]domainmap.CallCoverageFact, error)
}

type codePathDetector struct {
	graph    CodeGraphReader
	coverage CallCoverageReader
	edge     edgeAuthInput
}

func (d *codePathDetector) Detect(ctx context.Context, t secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	fail := func(err error) secsurface.DetectorResult {
		return secsurface.DetectorResult{Err: fmt.Errorf("attack_path %s (code): %w", c.ID, err)}
	}
	_, maxDepth, err := secsurface.AttackPathParams(c.Detector.Params)
	if err != nil {
		return fail(err)
	}
	if d.graph == nil || d.coverage == nil {
		return fail(fmt.Errorf("the code graph and call coverage readers are required"))
	}
	if d.edge.Err != nil {
		return fail(d.edge.Err)
	}
	facts, err := d.coverage.CallCoverage(ctx, t.Workspace)
	if err != nil {
		return fail(err)
	}
	roles, err := d.graph.Roles(ctx, t.Workspace)
	if err != nil {
		return fail(err)
	}
	calls, err := d.graph.Calls(ctx, t.Workspace)
	if err != nil {
		return fail(err)
	}
	g, handlers, lines := codeGraph(roles, calls)
	files, err := d.graph.EntityFiles(ctx, t.Workspace, append(append([]string{}, handlers...), wrapperFQNs(d.edge)...))
	if err != nil {
		return fail(err)
	}
	lines = append(lines, coverageLines(facts)...)
	for _, h := range handlers {
		lines = append(lines, "file|"+h+"|"+files[h])
	}
	searches, err := secsurface.FindAttackPaths(g, maxDepth)
	if err != nil {
		return fail(err)
	}
	guards := verifyEdge(d.edge, files, calls)
	out := untaggedScopes(facts)
	self := func(s string) string { return s }
	for _, s := range searches {
		if g.Nodes[s.Entry].Auth { // the handler checks auth itself
			continue
		}
		ev := pathEvidence(c, s, self)
		if g := guardOf(guards, s.Entry); g != nil {
			g.closed++
			if len(s.Paths) > 0 {
				g.paths = append(g.paths, ev...)
			}
			continue
		}
		switch gaps := scopeGaps(files[s.Entry], facts); {
		case len(s.Paths) > 0:
			out = append(out, secsurface.Outcome{Subject: s.Entry, Verdict: secsurface.VerdictFail, Evidence: ev})
		case s.Truncated || gaps != "":
			if gaps != "" {
				ev = append(ev, "not_evaluated: "+gaps)
			}
			out = append(out, secsurface.Outcome{Subject: s.Entry, Verdict: secsurface.VerdictNeedsEvidence, Evidence: ev})
		}
	}
	if d.edge.Present {
		eo, el := edgeOutcomes(d.edge, guards)
		out = append(out, eo...)
		lines = append(lines, el...)
	}
	switch {
	case len(facts) == 0:
		out = noDataOutcome("not_evaluated: the workspace has no analyzed scope; run domainmap analyze")
	case len(out) == 0:
		out = noEntryOutcome("no http_handler reaches db_access in the call graph")
	}
	return secsurface.DetectorResult{Outcomes: out, Digest: digestOf(lines)}
}

// codeGraph builds the call graph with the role of each entity. It gives the handlers, sorted.
func codeGraph(roles []domainmap.EntityRole, calls []domainmap.Relation) (secsurface.PathGraph, []string, []string) {
	g := secsurface.PathGraph{Nodes: map[string]secsurface.PathNode{}, Edges: map[string][]string{}}
	var lines, handlers []string
	for _, r := range roles {
		n := g.Nodes[r.FQN]
		switch r.Role {
		case domainmap.SecRoleHTTPHandler:
			if !n.Entry {
				handlers = append(handlers, r.FQN)
			}
			n.Entry = true
		case domainmap.SecRoleDBAccess:
			n.Sink = true
		case domainmap.SecRoleAuthMiddleware:
			n.Auth = true
		}
		g.Nodes[r.FQN] = n
		lines = append(lines, fmt.Sprintf("role|%s|%s", r.FQN, r.Role))
	}
	for _, rel := range calls {
		g.Edges[rel.From] = append(g.Edges[rel.From], rel.To)
		lines = append(lines, "call|"+rel.From+"|"+rel.To)
	}
	sort.Strings(handlers)
	sort.Strings(lines)
	return g, handlers, lines
}

func coverageLines(facts []domainmap.CallCoverageFact) []string {
	out := make([]string, 0, len(facts))
	for _, f := range facts {
		out = append(out, fmt.Sprintf("coverage|%s|%v|%v|%v|%v", f.ScopeKey, f.Measured, f.Gaps, f.NoCallEdges, f.Roles != nil))
	}
	return out
}

// untaggedScopes gives one needs_evidence outcome for each scope that the role step did not tag.
func untaggedScopes(facts []domainmap.CallCoverageFact) []secsurface.Outcome {
	var out []secsurface.Outcome
	for _, f := range facts {
		if f.Roles == nil {
			out = append(out, secsurface.Outcome{Subject: "scope:" + f.ScopeKey, Verdict: secsurface.VerdictNeedsEvidence,
				Evidence: []string{"not_evaluated: the security roles of this scope are not tagged; run domainmap analyze"}})
		}
	}
	return out
}

// scopeGaps names the scopes that hold the file and do not measure every call. A file with no known scope is a gap.
func scopeGaps(file string, facts []domainmap.CallCoverageFact) string {
	if !filepath.IsAbs(file) {
		return fmt.Sprintf("file %q has no absolute path, so its scope is unknown", file)
	}
	var gaps []string
	found := false
	for _, f := range facts {
		if f.Root == "" || (file != f.Root && !strings.HasPrefix(file, strings.TrimSuffix(f.Root, "/")+"/")) {
			continue
		}
		found = true
		if !f.Measured || len(f.Gaps) > 0 || f.NoCallEdges {
			gaps = append(gaps, fmt.Sprintf("scope %s: measured=%v gaps=%v no_call_edges=%v", f.ScopeKey, f.Measured, f.Gaps, f.NoCallEdges))
		}
	}
	if !found {
		return fmt.Sprintf("file %s is in no analyzed scope", file)
	}
	return strings.Join(gaps, "; ")
}
