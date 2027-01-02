package releasegovapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

type fakeInspector struct {
	insp   GitInspection
	policy []byte
	found  bool
}

func (f fakeInspector) ResolveWorkspaceRoot(_ context.Context, _ string) (string, error) {
	return "/tmp/repo", nil
}
func (f fakeInspector) Inspect(_ context.Context, _, _, _ string) (GitInspection, error) {
	return f.insp, nil
}
func (f fakeInspector) ReadPolicyFile(_ context.Context, _ string) ([]byte, bool, error) {
	return f.policy, f.found, nil
}

type fakeParser struct{ p releasegov.Policy; err error }

func (f fakeParser) ParsePolicy(_ []byte) (releasegov.Policy, error) { return f.p, f.err }

type fakeSec struct{ sum SecSurfaceSummary; err error }

func (f fakeSec) CheckCommit(_ context.Context, _, _ string) (SecSurfaceSummary, error) {
	return f.sum, f.err
}

type fakeStack struct{ sum StackVerifySummary; err error }

func (f fakeStack) Verify(_ context.Context, _, _, _, _ string) (StackVerifySummary, error) {
	return f.sum, f.err
}

type fakeLander struct{ sum LanderSummary; err error }

func (f fakeLander) CheckBranchLanding(_ context.Context, _, _ string) (LanderSummary, error) {
	return f.sum, f.err
}

func TestServicePreflight_RequireLander(t *testing.T) {
	cleanInsp := GitInspection{Branch: "main", HeadSHA: "deadbeef1234", CleanTree: true}
	pol := releasegov.DefaultPolicy()
	pol.RequireLander = true

	// nil LanderVerifier fails closed.
	svcNil, _ := NewService(Deps{
		Inspector:  fakeInspector{insp: cleanInsp, found: true},
		Parser:     fakeParser{p: pol},
		SecSurface: fakeSec{sum: SecSurfaceSummary{Clean: true}},
	})
	if r, err := svcNil.Preflight(context.Background(), PreflightRequest{WorkspaceID: "ukar"}); err != nil || r.Verdict != releasegov.VerdictBlocked || r.LanderStatus != "error" {
		t.Fatalf("nil lander must fail closed, got %+v err=%v", r, err)
	}

	// Unverified branch blocks.
	svcNo, _ := NewService(Deps{
		Inspector:  fakeInspector{insp: cleanInsp, found: true},
		Parser:     fakeParser{p: pol},
		SecSurface: fakeSec{sum: SecSurfaceSummary{Clean: true}},
		Lander:     fakeLander{sum: LanderSummary{Verified: false}},
	})
	if r, err := svcNo.Preflight(context.Background(), PreflightRequest{WorkspaceID: "ukar"}); err != nil || r.Verdict != releasegov.VerdictBlocked || r.LanderStatus != "fail" {
		t.Fatalf("unverified lander must block, got %+v err=%v", r, err)
	}

	// Verified branch passes.
	svcOK, _ := NewService(Deps{
		Inspector:  fakeInspector{insp: cleanInsp, found: true},
		Parser:     fakeParser{p: pol},
		SecSurface: fakeSec{sum: SecSurfaceSummary{Clean: true}},
		Lander:     fakeLander{sum: LanderSummary{Verified: true, LanderID: "lander-1", LandingID: "LND-1"}},
	})
	if r, err := svcOK.Preflight(context.Background(), PreflightRequest{WorkspaceID: "ukar"}); err != nil || r.Verdict != releasegov.VerdictPass || r.LanderStatus != "pass" || r.LanderID != "lander-1" {
		t.Fatalf("verified lander must pass, got %+v err=%v", r, err)
	}
}

type memReceipts struct{ saved int }

func (m *memReceipts) Save(_ releasegov.PreflightReceipt) { m.saved++ }
func (m *memReceipts) Get(_, _, _ string) (releasegov.PreflightReceipt, bool) {
	return releasegov.PreflightReceipt{}, false
}

func TestServicePreflightOutcomes(t *testing.T) {
	cleanInsp := GitInspection{Branch: "main", HeadSHA: "deadbeef1234", CleanTree: true}
	mr := &memReceipts{}
	svc, err := NewService(Deps{
		Inspector:  fakeInspector{insp: cleanInsp},
		Parser:     fakeParser{p: releasegov.DefaultPolicy()},
		SecSurface: fakeSec{sum: SecSurfaceSummary{Clean: true, Ref: "ref:sec:1"}},
		Stack:      fakeStack{sum: StackVerifySummary{AllVerified: true, CeilingSHA: "deadbeef1234"}},
		Receipts:   mr,
		Now:        func() time.Time { return time.Unix(1700000000, 0) },
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := svc.Preflight(context.Background(), PreflightRequest{WorkspaceID: "ukar"})
	if err != nil || r.Verdict != releasegov.VerdictPass || mr.saved != 1 {
		t.Fatalf("want PASS saved=1, got %+v err=%v saved=%d", r, err, mr.saved)
	}

	fakeSecret := "ghp_" + "abcdefghijklmnopqrst1234"
	svcLeak, _ := NewService(Deps{
		Inspector: fakeInspector{insp: GitInspection{
			Branch: "main", HeadSHA: "deadbeef1234", CleanTree: true,
			Commits: []CommitDiff{{SHA: "deadbeef1234", Diff: "+++ b/a.go\n@@ -0,0 +1,1 @@\n+t := \"" + fakeSecret + "\"\n"}},
		}},
		Parser:     fakeParser{p: releasegov.DefaultPolicy()},
		SecSurface: fakeSec{sum: SecSurfaceSummary{Clean: true}},
		Receipts:   mr,
	})
	blocked, err := svcLeak.Preflight(context.Background(), PreflightRequest{WorkspaceID: "ukar"})
	if err != nil || blocked.Verdict != releasegov.VerdictBlocked || mr.saved != 1 {
		t.Fatalf("want BLOCKED without saving receipt, got %+v err=%v saved=%d", blocked, err, mr.saved)
	}

	badSvc, _ := NewService(Deps{
		Inspector: fakeInspector{policy: []byte("bad"), found: true},
		Parser:    fakeParser{err: errors.New("parse boom")},
	})
	pc, err := badSvc.PolicyCheck(context.Background(), "ukar")
	if err != nil || pc.Valid || pc.Error == "" {
		t.Fatalf("expected invalid policy result, got %+v err=%v", pc, err)
	}
}
