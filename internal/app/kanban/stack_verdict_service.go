package kbapp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// GitPatchReader lists commits and stable patch-ids across a base..head range.
type GitPatchReader interface {
	ListCommits(ctx context.Context, repoDir, baseRef, headRef string) ([]kanban.StackCommit, error)
}

// StackVerdictService records independent patch-id verdicts and evaluates stack ceilings.
type StackVerdictService struct {
	repo   kanban.StackVerdictRepo
	reader GitPatchReader
}

// NewStackVerdictService constructs a StackVerdictService using repo and reader.
func NewStackVerdictService(repo kanban.StackVerdictRepo, reader GitPatchReader) *StackVerdictService {
	if reader == nil {
		reader = ExecGitPatchReader{}
	}
	return &StackVerdictService{repo: repo, reader: reader}
}

// RecordVerdict validates and persists an independent patch-id verdict.
func (s *StackVerdictService) RecordVerdict(ctx context.Context, input kanban.StackVerdict) (kanban.StackVerdict, error) {
	v, err := kanban.NewStackVerdict(input)
	if err != nil {
		return kanban.StackVerdict{}, err
	}
	if v.ID == "" {
		v.ID = newStackVerdictID()
	}
	if err := s.repo.Save(ctx, v); err != nil {
		return kanban.StackVerdict{}, err
	}
	return v, nil
}

// VerifyStack computes the contiguous bottom-up verified ceiling for baseRef..headRef.
func (s *StackVerdictService) VerifyStack(ctx context.Context, workspaceID, repoDir, baseRef, headRef string) (kanban.StackEvaluation, error) {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		return kanban.StackEvaluation{}, fmt.Errorf("kanban: workspace_id is required")
	}
	commits, err := s.reader.ListCommits(ctx, repoDir, baseRef, headRef)
	if err != nil {
		return kanban.StackEvaluation{}, err
	}
	patchIDs := make([]string, 0, len(commits))
	for _, c := range commits {
		patchIDs = append(patchIDs, c.PatchID)
	}
	latest, err := s.repo.LatestByPatchIDs(ctx, ws, patchIDs)
	if err != nil {
		return kanban.StackEvaluation{}, err
	}
	return kanban.EvaluateStackCeiling(baseRef, headRef, commits, latest), nil
}

// ExecGitPatchReader shells out to git without a shell interpreter to read patch-ids.
type ExecGitPatchReader struct{}

// ListCommits returns commits in baseRef..headRef ordered bottom-up with stable patch-ids.
func (ExecGitPatchReader) ListCommits(ctx context.Context, repoDir, baseRef, headRef string) ([]kanban.StackCommit, error) {
	base, err := validateGitRef(baseRef)
	if err != nil {
		return nil, fmt.Errorf("invalid base ref: %w", err)
	}
	if strings.TrimSpace(headRef) == "" {
		headRef = "HEAD"
	}
	head, err := validateGitRef(headRef)
	if err != nil {
		return nil, fmt.Errorf("invalid head ref: %w", err)
	}
	if strings.TrimSpace(repoDir) == "" {
		repoDir = "."
	}
	revOut, err := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-list", "--reverse", base+".."+head).Output()
	if err != nil {
		return nil, fmt.Errorf("git rev-list failed: %w", err)
	}
	lines := strings.Fields(string(revOut))
	commits := make([]kanban.StackCommit, 0, len(lines))
	for _, sha := range lines {
		showOut, err := exec.CommandContext(ctx, "git", "-C", repoDir, "show", "--no-ext-diff", "--no-textconv", sha).Output()
		if err != nil {
			return nil, fmt.Errorf("git show %s failed: %w", sha, err)
		}
		pidCmd := exec.CommandContext(ctx, "git", "patch-id", "--stable")
		pidCmd.Stdin = bytes.NewReader(showOut)
		pidOut, err := pidCmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git patch-id %s failed: %w", sha, err)
		}
		pidFields := strings.Fields(string(pidOut))
		pid := ""
		if len(pidFields) > 0 {
			pid = pidFields[0]
		}
		subjOut, _ := exec.CommandContext(ctx, "git", "-C", repoDir, "log", "-1", "--format=%s", sha).Output()
		commits = append(commits, kanban.StackCommit{
			SHA:     sha,
			PatchID: pid,
			Subject: strings.TrimSpace(string(subjOut)),
		})
	}
	return commits, nil
}

func validateGitRef(ref string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", fmt.Errorf("ref is required")
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", fmt.Errorf("ref must not start with '-'")
	}
	if strings.ContainsRune(trimmed, 0) || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("ref contains forbidden sequence")
	}
	return trimmed, nil
}

func newStackVerdictID() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return "sv_" + hex.EncodeToString(buf)
}
