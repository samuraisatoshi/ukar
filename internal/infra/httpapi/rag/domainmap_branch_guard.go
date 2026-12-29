package raghttp

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

// BranchGuardResult reports whether indexing a target directory on a remote DB risks clobbering another branch.
type BranchGuardResult struct {
	Branch  string `json:"branch,omitempty"`
	Warning string `json:"warning,omitempty"`
	Blocked bool   `json:"blocked,omitempty"`
}

// CheckRemoteDomainMapBranchGuard warns (default) or blocks (UKAR_REMOTE_DM_BRANCH_GUARD=enforce)
// when analyzing a non-default git branch against a unified remote PostgreSQL database (not Split DB).
func CheckRemoteDomainMapBranchGuard(ctx context.Context, root string, force bool) BranchGuardResult {
	return checkRemoteDomainMapBranchGuardWithBranch(
		os.Getenv("UKAR_PG_DSN"),
		os.Getenv("UKAR_INDEX_PG_DSN"),
		os.Getenv("UKAR_REMOTE_DM_BRANCH_GUARD"),
		force,
		func() string { return detectGitBranch(ctx, root) },
	)
}

func isRemotePGDSN(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "postgres" && scheme != "postgresql" {
		return false
	}
	host := strings.ToLower(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "]"), "["))
	if host == "" || host == "localhost" || host == "host.docker.internal" || strings.HasPrefix(host, "/") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return !ip.IsLoopback()
	}
	return true
}

func checkRemoteDomainMapBranchGuardWithBranch(dsn, indexDSN, mode string, force bool, branchFn func() string) BranchGuardResult {
	if strings.TrimSpace(indexDSN) != "" {
		// Split DB uses a local index pool — safe on any branch.
		return BranchGuardResult{}
	}
	if !isRemotePGDSN(dsn) {
		return BranchGuardResult{}
	}
	branch := strings.TrimSpace(branchFn())
	if branch == "" || branch == "main" || branch == "master" || branch == "HEAD" {
		return BranchGuardResult{Branch: branch}
	}
	msg := fmt.Sprintf(
		"remote unified DB detected on branch %q: domainmap.analyze may overwrite the shared default-branch AST index (use Split DB via UKAR_INDEX_PG_DSN or pass force=true)",
		branch,
	)
	if strings.EqualFold(strings.TrimSpace(mode), "enforce") && !force {
		return BranchGuardResult{Branch: branch, Warning: msg, Blocked: true}
	}
	return BranchGuardResult{Branch: branch, Warning: msg}
}

func detectGitBranch(ctx context.Context, root string) string {
	if strings.TrimSpace(root) == "" {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
