package releasegovapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

type spyPusher struct{ calls int }

func (s *spyPusher) Push(_ context.Context, _, remote, branch string, _, dryRun bool) (PushOutput, error) {
	s.calls++
	return PushOutput{Remote: remote, Branch: branch, DryRun: dryRun, Output: "pushed"}, nil
}

type spyGH struct {
	createCalls int
	mergeCalls  int
	hardenCalls int
	lastMode    string
}

func (s *spyGH) CreatePR(_ context.Context, in CreatePRInput) (PROutput, error) {
	s.createCalls++
	return PROutput{URL: "https://github.com/org/repo/pull/1", DryRun: in.DryRun, Output: "created"}, nil
}
func (s *spyGH) MergePR(_ context.Context, in MergePRInput) (MergeOutput, error) {
	s.mergeCalls++
	return MergeOutput{Number: in.Number, Strategy: in.Strategy, DryRun: in.DryRun, Output: "merged"}, nil
}
func (s *spyGH) AuditOrHardenRepo(_ context.Context, in RepoHardenInput) (releasegov.RepoHardenResult, error) {
	s.hardenCalls++
	s.lastMode = in.Mode
	return releasegov.RepoHardenResult{Mode: in.Mode, IsPrivate: true}, nil
}

func TestGateOpsRefuseWhenPreflightBlocks(t *testing.T) {
	pusher := &spyPusher{}
	gh := &spyGH{}
	dirtySvc, _ := NewService(Deps{
		Inspector:  fakeInspector{insp: GitInspection{Branch: "main", HeadSHA: "abc1234", CleanTree: false}},
		Parser:     fakeParser{p: releasegov.DefaultPolicy()},
		SecSurface: fakeSec{sum: SecSurfaceSummary{Clean: true}},
		Pusher:     pusher,
		GitHub:     gh,
		Now:        func() time.Time { return time.Unix(1700000000, 0) },
	})

	if _, err := dirtySvc.Push(context.Background(), PushRequest{WorkspaceID: "ukar"}); !errors.Is(err, releasegov.ErrPreflightBlocked) {
		t.Fatalf("push must block on dirty tree, got %v", err)
	}
	if _, err := dirtySvc.CreatePR(context.Background(), PRCreateRequest{WorkspaceID: "ukar", Title: "test"}); !errors.Is(err, releasegov.ErrPreflightBlocked) {
		t.Fatalf("pr-create must block on dirty tree, got %v", err)
	}
	if _, err := dirtySvc.MergePR(context.Background(), PRMergeRequest{WorkspaceID: "ukar", Number: 7}); !errors.Is(err, releasegov.ErrPreflightBlocked) {
		t.Fatalf("pr-merge must block on dirty tree, got %v", err)
	}
	if pusher.calls != 0 || gh.createCalls != 0 || gh.mergeCalls != 0 {
		t.Fatalf("blocked ops must never call pusher or github: %+v %+v", pusher, gh)
	}
}

func TestGateOpsAllowOnPassAndHardenModes(t *testing.T) {
	pusher := &spyPusher{}
	gh := &spyGH{}
	svc, _ := NewService(Deps{
		Inspector:  fakeInspector{insp: GitInspection{Branch: "main", HeadSHA: "abc1234", CleanTree: true}},
		Parser:     fakeParser{p: releasegov.DefaultPolicy()},
		SecSurface: fakeSec{sum: SecSurfaceSummary{Clean: true}},
		Pusher:     pusher,
		GitHub:     gh,
	})

	if res, err := svc.Push(context.Background(), PushRequest{WorkspaceID: "ukar", DryRun: true}); err != nil || !res.OK || res.ReceiptHash == "" {
		t.Fatalf("push failed: %+v %v", res, err)
	}
	if res, err := svc.CreatePR(context.Background(), PRCreateRequest{WorkspaceID: "ukar", Title: "Add gate", DryRun: true}); err != nil || !res.OK {
		t.Fatalf("pr-create failed: %+v %v", res, err)
	}
	if res, err := svc.MergePR(context.Background(), PRMergeRequest{WorkspaceID: "ukar", Number: 3, Strategy: "squash", DryRun: true}); err != nil || !res.OK {
		t.Fatalf("pr-merge failed: %+v %v", res, err)
	}
	if _, err := svc.HardenRepo(context.Background(), RepoHardenRequest{WorkspaceID: "ukar", Mode: "invalid"}); !errors.Is(err, releasegov.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad mode, got %v", err)
	}
	if _, err := svc.HardenRepo(context.Background(), RepoHardenRequest{WorkspaceID: "ukar", Mode: "audit"}); err != nil || gh.lastMode != "audit" {
		t.Fatalf("harden audit failed: %v mode=%s", err, gh.lastMode)
	}
	if pusher.calls != 1 || gh.createCalls != 1 || gh.mergeCalls != 1 || gh.hardenCalls != 1 {
		t.Fatalf("unexpected call counts: %+v %+v", pusher, gh)
	}
}
