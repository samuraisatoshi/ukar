package releasegovinfra

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	releasegovapp "github.com/samuraisatoshi/ukar/internal/app/releasegov"
	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

// GitPusher executes safe, non-force git push commands.
type GitPusher struct{}

// Push runs git push without --force. Remote and branch names are validated before execution.
func (GitPusher) Push(ctx context.Context, repoRoot, remote, branch string, tags, dryRun bool) (releasegovapp.PushOutput, error) {
	if !releasegov.IsValidBranchName(remote) {
		return releasegovapp.PushOutput{}, fmt.Errorf("%w: invalid remote %q", releasegov.ErrInvalidInput, remote)
	}
	if branch != "" && !releasegov.IsValidBranchName(branch) {
		return releasegovapp.PushOutput{}, fmt.Errorf("%w: invalid branch %q", releasegov.ErrInvalidInput, branch)
	}
	args := []string{"push"}
	if dryRun {
		args = append(args, "--dry-run")
	}
	if tags {
		args = append(args, "--follow-tags")
	}
	args = append(args, "--", remote)
	if branch != "" {
		args = append(args, branch)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		return releasegovapp.PushOutput{}, fmt.Errorf("releasegov: git push failed: %w: %s", err, trimmed)
	}
	return releasegovapp.PushOutput{
		Remote: remote,
		Branch: branch,
		DryRun: dryRun,
		Output: trimmed,
	}, nil
}
