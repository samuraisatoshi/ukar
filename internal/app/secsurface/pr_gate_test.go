package secsurfaceapp

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	secsurfaceinfra "github.com/samuraisatoshi/ukar/internal/infra/secsurface"
)

type fakeRunner struct {
	rep   secsurface.Report
	err   error
	calls []string
}

func (f *fakeRunner) RunReport(_ context.Context, ws, rev, policy string) (secsurface.Report, error) {
	f.calls = append(f.calls, ws+"@"+rev+"|policy="+policy)
	return f.rep, f.err
}

type dirTrees struct{ dir string }

func (d dirTrees) Open(context.Context, string) (TreeReader, error) {
	return secsurfaceinfra.NewGitTreeReader(d.dir), nil
}

var gateCfg = secsurface.GateConfig{Version: 1, Repos: []secsurface.GateRepo{{Workspace: "WS", Project: "P", Repositories: []string{"repo", "0000-guid"}, Branches: []string{"dev"}}}}

func openFirestoreReport() secsurface.Report {
	return secsurface.Report{Key: "WS@s#k", Commit: "s", Results: []secsurface.CheckResult{{CheckID: "firestore-no-test-mode", Severity: secsurface.SeverityCritical,
		Verdict: secsurface.VerdictFail, Fix: "Remove the test-mode rule.", Outcomes: []secsurface.Outcome{{Subject: "firestore.rules", Verdict: secsurface.VerdictFail, Evidence: []string{"firestore.rules:5"}}}}}}
}

const (
	emptyBaseline = "version: 1\nentries: []\n"
	knownBaseline = "version: 1\nentries:\n  - {check: firestore-no-test-mode, path: firestore.rules}\n"
)

func waiverFile(expires string) string {
	return "version: 1\nwaivers:\n  - {check: firestore-no-test-mode, path: firestore.rules, reason: migration, expires: " + expires + ", approver: owner}\n"
}

// gateRepo makes a target commit with the given files, then a source commit that adds sourceWaiver when it is set.
func gateRepo(t *testing.T, target map[string]string, sourceWaiver string) (dir, targetSHA, sourceSHA string) {
	t.Helper()
	target["firestore.rules"] = "rules_version = '2';\n"
	dir, targetSHA = fixtureRepo(t, target)
	writeFile(t, filepath.Join(dir, "firestore.rules"), "rules_version = '2';\n// changed\n")
	if sourceWaiver != "" {
		writeFile(t, filepath.Join(dir, secsurfaceinfra.WaiversPath), sourceWaiver)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "source")
	return dir, targetSHA, strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
}

func newTestGate(t *testing.T, dir string, r ReportRunner) *PRGate {
	t.Helper()
	g, err := NewPRGate(GateDeps{Config: gateCfg, Runner: r, Trees: dirTrees{dir: dir},
		BaselinePath: secsurfaceinfra.BaselinePath, WaiversPath: secsurfaceinfra.WaiversPath,
		ParseBaseline: secsurfaceinfra.ParseBaseline, ParseWaivers: secsurfaceinfra.ParseWaivers,
		Now: func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatalf("gate: %v", err)
	}
	return g
}

func TestPRGateDecisions(t *testing.T) {
	cases := []struct {
		name         string
		target       map[string]string
		sourceWaiver string
		want         string // "" allows; else a text of the refusal
	}{
		{"refused", map[string]string{secsurfaceinfra.BaselinePath: emptyBaseline}, "", "Fix: Remove the test-mode rule."},
		{"allowed by the baseline", map[string]string{secsurfaceinfra.BaselinePath: knownBaseline}, "", ""},
		{"allowed by a waiver", map[string]string{secsurfaceinfra.BaselinePath: emptyBaseline, secsurfaceinfra.WaiversPath: waiverFile("2099-12-31")}, "", ""},
		{"refused by an expired waiver", map[string]string{secsurfaceinfra.BaselinePath: emptyBaseline, secsurfaceinfra.WaiversPath: waiverFile("2020-01-01")}, "", "the waiver expired on 2020-01-01"},
		{"a waiver in the head does not pass", map[string]string{secsurfaceinfra.BaselinePath: emptyBaseline}, waiverFile("2099-12-31"), "firestore-no-test-mode"},
		{"no baseline on the target", map[string]string{"README.md": "x"}, "", "generate the baseline before the gate is on"},
		{"a bad baseline", map[string]string{secsurfaceinfra.BaselinePath: "version: 1\nentries: []\nextra: 1\n"}, "", "baseline.yaml"},
	}
	for _, tc := range cases {
		dir, tSHA, sSHA := gateRepo(t, tc.target, tc.sourceWaiver)
		runner := &fakeRunner{rep: openFirestoreReport()}
		err := newTestGate(t, dir, runner).Check(context.Background(), adopr.GateRequest{ProjectID: "p", RepositoryID: "REPO",
			TargetBranch: "dev", SourceCommit: sSHA, TargetCommit: tSHA})
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: want allowed, got %v", tc.name, err)
		case tc.want != "" && (!errors.Is(err, adopr.ErrSecurityGate) || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: want a refusal with %q, got %v", tc.name, tc.want, err)
		}
		if len(runner.calls) != 1 || runner.calls[0] != "WS@"+sSHA+"|policy="+tSHA {
			t.Errorf("%s: the check must run on the source commit, with the edge auth file of the target commit: %v", tc.name, runner.calls)
		}
	}
}

func TestPRGateCoverAndErrors(t *testing.T) {
	dir, tSHA, sSHA := gateRepo(t, map[string]string{secsurfaceinfra.BaselinePath: emptyBaseline}, "")
	runner := &fakeRunner{err: errors.New(`commit "x" is not in the local repository`)}
	g := newTestGate(t, dir, runner)
	if !g.Covers("P", "0000-GUID", "dev") || g.Covers("P", "repo", "main") || g.CoversRepo("Q", "repo") {
		t.Error("cover must match the project, any repository form and the branch, with no case")
	}
	if err := g.Check(context.Background(), adopr.GateRequest{ProjectID: "P", RepositoryID: "repo", TargetBranch: "main", SourceCommit: sSHA, TargetCommit: tSHA}); err != nil || len(runner.calls) != 0 {
		t.Errorf("an unprotected branch is allowed with no check: %v %v", err, runner.calls)
	}
	err := g.Check(context.Background(), adopr.GateRequest{ProjectID: "P", RepositoryID: "repo", TargetBranch: "dev", SourceCommit: sSHA, TargetCommit: tSHA})
	if !errors.Is(err, adopr.ErrSecurityGate) || !strings.Contains(err.Error(), "git fetch") {
		t.Errorf("a check error is a refusal with a hint: %v", err)
	}
	good := &fakeRunner{rep: secsurface.Report{Key: "k", Commit: sSHA}}
	err = newTestGate(t, dir, good).Check(context.Background(), adopr.GateRequest{ProjectID: "P", RepositoryID: "repo", TargetBranch: "dev", SourceCommit: sSHA, TargetCommit: strings.Repeat("e", 40)})
	if !errors.Is(err, adopr.ErrSecurityGate) || !strings.Contains(err.Error(), "git fetch") {
		t.Errorf("a target commit that is not local is a refusal: %v", err)
	}
}

// An empty commit would make the PR source the policy commit, so the gate refuses before the check runs.
func TestPRGateRefusesAnEmptyCommit(t *testing.T) {
	for _, req := range []adopr.GateRequest{
		{ProjectID: "P", RepositoryID: "repo", TargetBranch: "dev", SourceCommit: "s1"},
		{ProjectID: "P", RepositoryID: "repo", TargetBranch: "dev", TargetCommit: "t1"},
	} {
		runner := &fakeRunner{rep: secsurface.Report{Key: "k", Commit: "s1"}}
		g := newTestGate(t, t.TempDir(), runner)
		if err := g.Check(context.Background(), req); !errors.Is(err, adopr.ErrSecurityGate) || len(runner.calls) != 0 {
			t.Errorf("%+v: want a refusal with no check, got %v %v", req, err, runner.calls)
		}
	}
}
