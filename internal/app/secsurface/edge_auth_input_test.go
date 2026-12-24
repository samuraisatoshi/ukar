package secsurfaceapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// edgeGraph: two handlers behind the edge (one with an open path, one with no path), one excluded handler, one outside.
func edgeGraph() fakeCodeGraph {
	return fakeCodeGraph{
		roles: []domainmap.EntityRole{
			role("m/api.H.open", domainmap.SecRoleHTTPHandler), role("m/api/sub.H.quiet", domainmap.SecRoleHTTPHandler),
			role("m/api.H.graphUI", domainmap.SecRoleHTTPHandler), role("m/ui.H.dash", domainmap.SecRoleHTTPHandler),
			role("m/store.Save", domainmap.SecRoleDBAccess),
		},
		calls: []domainmap.Relation{
			call("m/api.H.open", "m/store.Save"), call("m/api.H.graphUI", "m/store.Save"), call("m/ui.H.dash", "m/store.Save"),
			call("m/app.NewServer", "m/api.RequireToken"),
		},
		files: map[string]string{"m/api.H.open": "/r/app/a.go", "m/api/sub.H.quiet": "/r/app/b.go", "m/api.H.graphUI": "/r/app/c.go",
			"m/ui.H.dash": "/r/app/d.go", "m/api.RequireToken": "/r/app/auth.go", "m/app.NewServer": "/r/app/server.go"},
	}
}

func edgeIn() edgeAuthInput {
	return edgeAuthInput{Present: true, Digest: "d1", Commit: "target", Auth: secsurface.EdgeAuth{Version: 1, Wrappers: []secsurface.EdgeWrapper{{
		FQN: "m/api.RequireToken", AppliedIn: "m/app.NewServer", Covers: []string{"m/api"},
		ExcludeHandlers: []string{"m/api.H.graphUI"}, Reason: "token on each route"}}}}
}

func outcomeOf(res secsurface.DetectorResult, subject string) *secsurface.Outcome {
	for i := range res.Outcomes {
		if res.Outcomes[i].Subject == subject {
			return &res.Outcomes[i]
		}
	}
	return nil
}

func TestEdgeAuthClosesCoveredHandlers(t *testing.T) {
	res := (&codePathDetector{graph: edgeGraph(), coverage: fakeCoverage{fullScope}, edge: edgeIn()}).Detect(context.Background(), secsurface.Target{}, codeCheck())
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if o := outcomeOf(res, "m/api.H.open"); o != nil {
		t.Errorf("a covered handler must be closed: %+v", o)
	}
	for _, s := range []string{"m/api.H.graphUI", "m/ui.H.dash"} { // excluded handler, package outside covers
		if o := outcomeOf(res, s); o == nil || o.Verdict != secsurface.VerdictFail {
			t.Errorf("%s keeps the normal check: %+v", s, o)
		}
	}
	w := outcomeOf(res, "edge-auth:m/api.RequireToken")
	if w == nil || w.Verdict != secsurface.VerdictPass {
		t.Fatalf("wrapper outcome: %+v", w)
	}
	ev := strings.Join(w.Evidence, "\n")
	for _, want := range []string{"closed: edge auth m/api.RequireToken applied in m/app.NewServer", "at target", "covered handlers: 2", "m/api.H.open -> m/store.Save"} {
		if !strings.Contains(ev, want) {
			t.Errorf("evidence lacks %q:\n%s", want, ev)
		}
	}
}

func TestEdgeAuthUnverifiedClosesNothing(t *testing.T) {
	for name, mut := range map[string]func(*fakeCodeGraph){
		"no wrapper entity": func(g *fakeCodeGraph) { delete(g.files, "m/api.RequireToken") },
		"no applied_in":     func(g *fakeCodeGraph) { delete(g.files, "m/app.NewServer") },
		"no call edge":      func(g *fakeCodeGraph) { g.calls = g.calls[:3] },
	} {
		g := edgeGraph()
		g.files = map[string]string{}
		for k, v := range edgeGraph().files {
			g.files[k] = v
		}
		mut(&g)
		res := (&codePathDetector{graph: g, coverage: fakeCoverage{fullScope}, edge: edgeIn()}).Detect(context.Background(), secsurface.Target{}, codeCheck())
		if o := outcomeOf(res, "edge-auth:m/api.RequireToken"); o == nil || o.Verdict != secsurface.VerdictNeedsEvidence {
			t.Errorf("%s: wrapper must be needs_evidence: %+v", name, o)
		}
		if o := outcomeOf(res, "m/api.H.open"); o == nil || o.Verdict != secsurface.VerdictFail {
			t.Errorf("%s: the handler keeps its fail: %+v", name, o)
		}
	}
}

func TestEdgeAuthFileErrorFailsTheDetector(t *testing.T) {
	in := edgeAuthInput{Present: true, Err: errors.New("bad edge auth")}
	res := (&codePathDetector{graph: edgeGraph(), coverage: fakeCoverage{fullScope}, edge: in}).Detect(context.Background(), secsurface.Target{}, codeCheck())
	if res.Err == nil || !strings.Contains(res.Err.Error(), "bad edge auth") {
		t.Errorf("a bad file is a detector error: %+v", res)
	}
}

func TestEdgeAuthDigestCoversTheFile(t *testing.T) {
	det := func(in edgeAuthInput) string {
		return (&codePathDetector{graph: edgeGraph(), coverage: fakeCoverage{fullScope}, edge: in}).Detect(context.Background(), secsurface.Target{}, codeCheck()).Digest
	}
	other := edgeIn()
	other.Digest = "d2"
	if det(edgeIn()) == det(other) {
		t.Error("a different file must change the digest")
	}
}

type edgeMemTree map[string][]byte

func (m edgeMemTree) ResolveCommit(_ context.Context, rev string) (string, error) { return rev, nil }
func (m edgeMemTree) ListFiles(context.Context, string) (secsurface.TreeListing, error) {
	return secsurface.TreeListing{}, nil
}
func (m edgeMemTree) ReadFile(_ context.Context, f secsurface.TreeFile) ([]byte, error) {
	return m[f.OID], nil
}

func TestLoadEdgeAuth(t *testing.T) {
	listing := secsurface.TreeListing{Files: []secsurface.TreeFile{{Path: secsurface.EdgeAuthPath, OID: "o1", Size: 4}}}
	tree := edgeMemTree{"o1": []byte("good")}
	ok := func([]byte) (secsurface.EdgeAuth, error) { return secsurface.EdgeAuth{Version: 1}, nil }
	bad := func([]byte) (secsurface.EdgeAuth, error) { return secsurface.EdgeAuth{}, errors.New("unknown key") }
	if in := loadEdgeAuth(context.Background(), tree, secsurface.TreeListing{}, "c", ok); in.Present || in.Err != nil {
		t.Errorf("no file: %+v", in)
	}
	if in := loadEdgeAuth(context.Background(), tree, listing, "c", ok); !in.Present || in.Err != nil || in.Digest == "" || in.Commit != "c" {
		t.Errorf("good file: %+v", in)
	}
	for name, p := range map[string]EdgeAuthParser{"bad file": bad, "no parser": nil} {
		if in := loadEdgeAuth(context.Background(), tree, listing, "c", p); !in.Present || in.Err == nil {
			t.Errorf("%s must be an error: %+v", name, in)
		}
	}
}

// commitTree lists the edge auth file only at the commit "target".
type commitTree struct{ edgeMemTree }

func (c commitTree) ListFiles(_ context.Context, commit string) (secsurface.TreeListing, error) {
	if commit != "target" {
		return secsurface.TreeListing{}, nil
	}
	return secsurface.TreeListing{Files: []secsurface.TreeFile{{Path: secsurface.EdgeAuthPath, OID: "o1", Size: 4}}}, nil
}

func TestCheckServiceReadsEdgeAuthFromThePolicyCommit(t *testing.T) {
	s := &CheckService{d: CheckDeps{ParseEdgeAuth: func([]byte) (secsurface.EdgeAuth, error) { return secsurface.EdgeAuth{Version: 1}, nil }}}
	tree := commitTree{edgeMemTree{"o1": []byte("good")}}
	in, err := s.edgeAuth(context.Background(), tree, "source", secsurface.TreeListing{}, "target")
	if err != nil || !in.Present || in.Commit != "target" {
		t.Errorf("policy commit target: %+v %v", in, err)
	}
	in, err = s.edgeAuth(context.Background(), tree, "source", secsurface.TreeListing{}, "")
	if err != nil || in.Present || in.Commit != "source" {
		t.Errorf("no policy commit reads the checked commit: %+v %v", in, err)
	}
}
