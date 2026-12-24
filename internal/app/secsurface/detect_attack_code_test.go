package secsurfaceapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

type fakeCodeGraph struct {
	roles []domainmap.EntityRole
	calls []domainmap.Relation
	files map[string]string
	err   error
}

func (f fakeCodeGraph) Roles(context.Context, string) ([]domainmap.EntityRole, error) {
	return f.roles, f.err
}
func (f fakeCodeGraph) Calls(context.Context, string) ([]domainmap.Relation, error) {
	return f.calls, nil
}
func (f fakeCodeGraph) EntityFiles(context.Context, string, []string) (map[string]string, error) {
	return f.files, nil
}

type fakeCoverage []domainmap.CallCoverageFact

func (f fakeCoverage) CallCoverage(context.Context, string) ([]domainmap.CallCoverageFact, error) {
	return f, nil
}

func role(fqn string, r domainmap.SecRole) domainmap.EntityRole {
	return domainmap.EntityRole{FQN: fqn, Role: r}
}
func call(from, to string) domainmap.Relation { return domainmap.Relation{From: from, To: to} }

func codeCheck() secsurface.Check {
	return secsurface.Check{ID: "code-attack-path", Severity: secsurface.SeverityCritical, Refs: []string{"cwe/CWE-862"},
		Detector: secsurface.Detector{Kind: secsurface.DetectorAttackPath, Params: map[string]string{"graph": "code", "max_depth": "8"}}}
}

var fullScope = domainmap.CallCoverageFact{ScopeKey: "/r/app|go|full", Root: "/r/app", Measured: true, Roles: &domainmap.ScopeRoleCoverage{}}

func TestCodeAttackPaths(t *testing.T) {
	gaps := domainmap.CallCoverageFact{ScopeKey: "/r/web|typescript|fast", Root: "/r/web", Measured: true,
		Gaps: []domainmap.CallKind{"dynamic"}, Roles: &domainmap.ScopeRoleCoverage{}}
	g := fakeCodeGraph{
		roles: []domainmap.EntityRole{
			role("app.Open", domainmap.SecRoleHTTPHandler), role("app.Closed", domainmap.SecRoleHTTPHandler),
			role("app.RequireAuth", domainmap.SecRoleAuthMiddleware), role("app.SaveRow", domainmap.SecRoleDBAccess),
			role("app.NoDB", domainmap.SecRoleHTTPHandler), role("web.Handler", domainmap.SecRoleHTTPHandler),
			role("app.Guarded", domainmap.SecRoleHTTPHandler), role("app.Guarded", domainmap.SecRoleAuthMiddleware),
		},
		calls: []domainmap.Relation{
			call("app.Open", "app.repo"), call("app.repo", "app.SaveRow"), call("app.repo", "app.Open"), // a cycle
			call("app.Closed", "app.RequireAuth"), call("app.RequireAuth", "app.SaveRow"),
			call("app.Guarded", "app.SaveRow"),
		},
		files: map[string]string{"app.Open": "/r/app/a.go", "app.Closed": "/r/app/a.go", "app.NoDB": "/r/app/b.go",
			"web.Handler": "/r/web/h.ts", "app.Guarded": "/r/app/c.go"},
	}
	d := &codePathDetector{graph: g, coverage: fakeCoverage{fullScope, gaps}}
	res := d.Detect(context.Background(), secsurface.Target{Workspace: "W"}, codeCheck())
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	got := map[string]secsurface.Outcome{}
	for _, o := range res.Outcomes {
		got[o.Subject] = o
	}
	if len(got) != 2 || got["app.Open"].Verdict != secsurface.VerdictFail || got["web.Handler"].Verdict != secsurface.VerdictNeedsEvidence {
		t.Fatalf("only the open handler fails; a handler in a gap scope is not_evaluated: %+v", res.Outcomes)
	}
	if ev := strings.Join(got["app.Open"].Evidence, "\n"); !strings.Contains(ev, "path (CWE-862): app.Open -> app.repo -> app.SaveRow") {
		t.Errorf("the fail must hold the full path and the CWE id: %s", ev)
	}
	if ev := strings.Join(got["web.Handler"].Evidence, "\n"); !strings.Contains(ev, "not_evaluated: scope /r/web|typescript|fast") {
		t.Errorf("the gap scope must be named: %s", ev)
	}
}

func TestCodeAttackPathsMissingData(t *testing.T) {
	untagged := domainmap.CallCoverageFact{ScopeKey: "/r/app|go|full", Root: "/r/app", Measured: true}
	d := &codePathDetector{graph: fakeCodeGraph{}, coverage: fakeCoverage{untagged}}
	res := d.Detect(context.Background(), secsurface.Target{Workspace: "W"}, codeCheck())
	if res.Err != nil || len(res.Outcomes) != 1 || res.Outcomes[0].Verdict != secsurface.VerdictNeedsEvidence {
		t.Errorf("a scope with no role tags is not_evaluated, never pass: %+v", res)
	}
	d = &codePathDetector{graph: fakeCodeGraph{}, coverage: fakeCoverage{fullScope}}
	if res := d.Detect(context.Background(), secsurface.Target{Workspace: "W"}, codeCheck()); res.Outcomes[0].Subject != secsurface.SubjectCommit ||
		res.Outcomes[0].Verdict != secsurface.VerdictPass {
		t.Errorf("tagged scopes with no handler path is a pass on the commit: %+v", res)
	}
	d = &codePathDetector{graph: fakeCodeGraph{roles: []domainmap.EntityRole{role("x.H", domainmap.SecRoleHTTPHandler)}, files: map[string]string{"x.H": "rel/h.go"}},
		coverage: fakeCoverage{fullScope}}
	if res := d.Detect(context.Background(), secsurface.Target{Workspace: "W"}, codeCheck()); res.Outcomes[0].Verdict != secsurface.VerdictNeedsEvidence {
		t.Errorf("a handler with an unknown scope is not_evaluated: %+v", res)
	}
	d = &codePathDetector{graph: fakeCodeGraph{err: errors.New("relation dm_entity_roles does not exist")}, coverage: fakeCoverage{fullScope}}
	if res := d.Detect(context.Background(), secsurface.Target{Workspace: "W"}, codeCheck()); res.Err == nil {
		t.Error("a read error is an error, never an empty graph")
	}
}

// No analyzed scope or no ICG entity is missing data: needs_evidence on the commit, never pass.
func TestAttackPathsWithNoDataAreNotEvaluated(t *testing.T) {
	d := &codePathDetector{graph: fakeCodeGraph{}, coverage: fakeCoverage{}}
	res := d.Detect(context.Background(), secsurface.Target{Workspace: "W"}, codeCheck())
	if res.Err != nil || len(res.Outcomes) != 1 || res.Outcomes[0].Verdict != secsurface.VerdictNeedsEvidence || res.Outcomes[0].Subject != secsurface.SubjectCommit {
		t.Errorf("no analyzed scope: %+v", res)
	}
	tb, _ := DefaultTBox()
	inf := &infraPathDetector{entities: fakeICGEntities{}, edges: fakeICGEdges{}, auth: fakeAuthModes{}, tbox: tb}
	res = inf.Detect(context.Background(), secsurface.Target{Workspace: "W"}, infraCheck())
	if res.Err != nil || len(res.Outcomes) != 1 || res.Outcomes[0].Verdict != secsurface.VerdictNeedsEvidence {
		t.Errorf("no ICG entity: %+v", res)
	}
}

// The digest covers the handler files, because a file decides the scope and so the verdict.
func TestCodeDigestCoversHandlerFiles(t *testing.T) {
	g := fakeCodeGraph{roles: []domainmap.EntityRole{role("app.H", domainmap.SecRoleHTTPHandler)}, files: map[string]string{"app.H": "/r/app/a.go"}}
	a := (&codePathDetector{graph: g, coverage: fakeCoverage{fullScope}}).Detect(context.Background(), secsurface.Target{}, codeCheck())
	g.files = map[string]string{"app.H": "/elsewhere/a.go"}
	b := (&codePathDetector{graph: g, coverage: fakeCoverage{fullScope}}).Detect(context.Background(), secsurface.Target{}, codeCheck())
	if a.Digest == b.Digest {
		t.Error("a moved handler file must change the digest")
	}
}
