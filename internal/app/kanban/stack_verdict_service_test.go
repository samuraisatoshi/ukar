package kbapp_test

import (
	"context"
	"errors"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type memStackVerdictRepo struct {
	rows []kanban.StackVerdict
}

func (m *memStackVerdictRepo) Save(_ context.Context, v kanban.StackVerdict) error {
	m.rows = append(m.rows, v)
	return nil
}

func (m *memStackVerdictRepo) LatestByPatchIDs(_ context.Context, ws string, patchIDs []string) (map[string]kanban.StackVerdict, error) {
	want := make(map[string]bool, len(patchIDs))
	for _, p := range patchIDs {
		want[p] = true
	}
	out := make(map[string]kanban.StackVerdict)
	for _, r := range m.rows {
		if r.WorkspaceID == ws && want[r.PatchID] {
			out[r.PatchID] = r
		}
	}
	return out, nil
}

type stubPatchReader struct {
	commits []kanban.StackCommit
}

func (s stubPatchReader) ListCommits(_ context.Context, _, _, _ string) ([]kanban.StackCommit, error) {
	return s.commits, nil
}

func TestStackVerdictServiceFlowAndWorkspaceIsolation(t *testing.T) {
	repo := &memStackVerdictRepo{}
	svc := kbapp.NewStackVerdictService(repo, stubPatchReader{
		commits: []kanban.StackCommit{
			{SHA: "aaa", PatchID: "pid-a", Subject: "first"},
			{SHA: "bbb", PatchID: "pid-b", Subject: "second"},
		},
	})
	ctx := context.Background()

	if _, err := svc.RecordVerdict(ctx, kanban.StackVerdict{
		WorkspaceID: "ukar",
		CommitSHA:   "aaa",
		PatchID:     "pid-a",
		AuthorID:    "a1",
		JudgeID:     "a1",
		Verdict:     kanban.VerdictPass,
		LiveProof:   "ok",
	}); !errors.Is(err, kanban.ErrSelfVerificationForbidden) {
		t.Fatalf("expected ErrSelfVerificationForbidden, got %v", err)
	}

	if _, err := svc.RecordVerdict(ctx, kanban.StackVerdict{
		WorkspaceID: "ukar",
		CommitSHA:   "aaa",
		PatchID:     "pid-a",
		AuthorID:    "a1",
		JudgeID:     "j1",
		Verdict:     kanban.VerdictPass,
		LiveProof:   "probe ok",
	}); err != nil {
		t.Fatalf("RecordVerdict aaa: %v", err)
	}

	// Verdict in another workspace must not leak into ukar.
	if _, err := svc.RecordVerdict(ctx, kanban.StackVerdict{
		WorkspaceID: "other",
		CommitSHA:   "bbb",
		PatchID:     "pid-b",
		AuthorID:    "a1",
		JudgeID:     "j1",
		Verdict:     kanban.VerdictPass,
		LiveProof:   "other ok",
	}); err != nil {
		t.Fatalf("RecordVerdict other: %v", err)
	}

	eval, err := svc.VerifyStack(ctx, "ukar", ".", "v1.1.0", "HEAD")
	if err != nil {
		t.Fatalf("VerifyStack: %v", err)
	}
	if eval.ReadyToLand || eval.VerifiedContiguous != 1 || eval.FirstBlockerSHA != "bbb" {
		t.Fatalf("expected workspace-isolated partial ceiling, got %+v", eval)
	}

	if _, err := svc.RecordVerdict(ctx, kanban.StackVerdict{
		WorkspaceID: "ukar",
		CommitSHA:   "bbb",
		PatchID:     "pid-b",
		AuthorID:    "a1",
		JudgeID:     "j2",
		Verdict:     kanban.VerdictPass,
		LiveProof:   "probe 2 ok",
	}); err != nil {
		t.Fatalf("RecordVerdict bbb: %v", err)
	}

	full, err := svc.VerifyStack(ctx, "ukar", ".", "v1.1.0", "HEAD")
	if err != nil {
		t.Fatalf("VerifyStack full: %v", err)
	}
	if !full.ReadyToLand || full.VerifiedContiguous != 2 || full.CeilingSHA != "bbb" {
		t.Fatalf("expected ReadyToLand=true, got %+v", full)
	}
}

func TestExecGitPatchReaderRejectsFlagInjection(t *testing.T) {
	reader := kbapp.ExecGitPatchReader{}
	if _, err := reader.ListCommits(context.Background(), ".", "--exec=id", "HEAD"); err == nil {
		t.Fatal("expected hyphen-prefixed base ref to be rejected")
	}
	if _, err := reader.ListCommits(context.Background(), ".", "v1.1.0", "--all"); err == nil {
		t.Fatal("expected hyphen-prefixed head ref to be rejected")
	}
}
