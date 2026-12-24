package gitstate

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// State holds the git state of a directory.
type State struct {
	Branch  string
	ShortSHA string
	Subject string
}

// Read returns the git state of dir.
// Returns a zero State (no error) when dir is not a git repository.
func Read(dir string) State {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	branch := runGit(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if branch == "" || branch == "HEAD" {
		// detached HEAD — try tag or short SHA
		branch = runGit(ctx, dir, "describe", "--tags", "--exact-match")
		if branch == "" {
			branch = runGit(ctx, dir, "rev-parse", "--short=7", "HEAD")
		}
	}

	sha := runGit(ctx, dir, "rev-parse", "--short=7", "HEAD")
	subject := runGit(ctx, dir, "log", "-1", "--format=%s")

	return State{Branch: branch, ShortSHA: sha, Subject: subject}
}

// Branches returns the local and remote branches for dir.
// Returns empty slices when dir is not a git repository.
func Branches(dir string) (local, remote []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	out := runGit(ctx, dir, "branch", "-a", "--format=%(refname:short)")
	if out == "" {
		return nil, nil
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "remotes/") {
			remote = append(remote, strings.TrimPrefix(line, "remotes/"))
		} else {
			local = append(local, line)
		}
	}
	return local, remote
}

// DiffLine is one line of a unified diff with its classification.
type DiffLine struct {
	Text string
	Add  bool
	Del  bool
	Hunk bool
	Meta bool
}

// Diff returns the unified diff between two git refs for dir.
func Diff(dir, from, to string) ([]DiffLine, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", dir, "diff", from+".."+to)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var lines []DiffLine
	for _, raw := range strings.Split(string(out), "\n") {
		dl := DiffLine{Text: raw}
		switch {
		case strings.HasPrefix(raw, "+++"), strings.HasPrefix(raw, "---"),
			strings.HasPrefix(raw, "diff "), strings.HasPrefix(raw, "index "),
			strings.HasPrefix(raw, "new file"), strings.HasPrefix(raw, "deleted file"):
			dl.Meta = true
		case strings.HasPrefix(raw, "@@"):
			dl.Hunk = true
		case strings.HasPrefix(raw, "+"):
			dl.Add = true
		case strings.HasPrefix(raw, "-"):
			dl.Del = true
		}
		lines = append(lines, dl)
	}
	return lines, nil
}

func runGit(ctx context.Context, dir string, args ...string) string {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
