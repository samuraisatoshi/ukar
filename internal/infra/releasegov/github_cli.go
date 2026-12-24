package releasegovinfra

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	releasegovapp "github.com/samuraisatoshi/ukar/internal/app/releasegov"
	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

const defaultRulesetName = "UKAR Release Protection"

var defaultRequiredChecks = []string{"public-hygiene", "go-core", "harness-and-mcp"}

// GHClient implements releasegovapp.GitHubClient using the gh CLI with argument arrays (no shell).
type GHClient struct{}

// resolveGHBinary locates gh even under minimal daemon PATH environments such as launchctl.
func resolveGHBinary() string {
	if p, err := exec.LookPath("gh"); err == nil {
		return p
	}
	for _, cand := range []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh", "/usr/bin/gh"} {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return cand
		}
	}
	return "gh"
}

func (GHClient) CreatePR(ctx context.Context, in releasegovapp.CreatePRInput) (releasegovapp.PROutput, error) {
	args := []string{"pr", "create", "--base", in.BaseBranch, "--title", in.Title, "--body", in.Body}
	if in.HeadRef != "" {
		args = append(args, "--head", in.HeadRef)
	}
	if in.Draft {
		args = append(args, "--draft")
	}
	if in.DryRun {
		return releasegovapp.PROutput{DryRun: true, Output: "dry-run: gh " + strings.Join(args, " ")}, nil
	}
	out, err := runCmd(ctx, in.RepoRoot, resolveGHBinary(), args...)
	if err != nil {
		return releasegovapp.PROutput{}, fmt.Errorf("releasegov: gh pr create: %w", err)
	}
	url := strings.TrimSpace(out)
	if lines := strings.Split(url, "\n"); len(lines) > 0 {
		url = strings.TrimSpace(lines[len(lines)-1])
	}
	return releasegovapp.PROutput{URL: url, Output: out}, nil
}

func (GHClient) MergePR(ctx context.Context, in releasegovapp.MergePRInput) (releasegovapp.MergeOutput, error) {
	args := []string{"pr", "merge", strconv.Itoa(in.Number), "--" + in.Strategy}
	if in.DeleteBranch {
		args = append(args, "--delete-branch")
	}
	if in.DryRun {
		return releasegovapp.MergeOutput{Number: in.Number, Strategy: in.Strategy, DryRun: true, Output: "dry-run: gh " + strings.Join(args, " ")}, nil
	}
	out, err := runCmd(ctx, in.RepoRoot, resolveGHBinary(), args...)
	if err != nil {
		return releasegovapp.MergeOutput{}, fmt.Errorf("releasegov: gh pr merge: %w", err)
	}
	return releasegovapp.MergeOutput{Number: in.Number, Strategy: in.Strategy, Output: out}, nil
}

func (GHClient) AuditOrHardenRepo(ctx context.Context, in releasegovapp.RepoHardenInput) (releasegov.RepoHardenResult, error) {
	res := releasegov.RepoHardenResult{
		Mode:                 in.Mode,
		RulesetStatus:        "unknown",
		SecretScanningStatus: "unknown",
		PrePushHookStatus:    "missing",
	}

	viewOut, err := runCmd(ctx, in.RepoRoot, resolveGHBinary(), "repo", "view", "--json", "nameWithOwner,isPrivate")
	if err != nil {
		res.Warnings = append(res.Warnings, "gh repo view failed: "+err.Error())
	} else {
		var rv struct {
			NameWithOwner string `json:"nameWithOwner"`
			IsPrivate     bool   `json:"isPrivate"`
		}
		if jErr := json.Unmarshal([]byte(viewOut), &rv); jErr == nil {
			res.Repo = rv.NameWithOwner
			res.IsPrivate = rv.IsPrivate
		}
	}

	if res.Repo != "" {
		if secOut, sErr := runCmd(ctx, in.RepoRoot, resolveGHBinary(), "api", "repos/"+res.Repo); sErr == nil {
			var sa struct {
				SecurityAndAnalysis struct {
					SecretScanning struct {
						Status string `json:"status"`
					} `json:"secret_scanning"`
					SecretScanningPushProtection struct {
						Status string `json:"status"`
					} `json:"secret_scanning_push_protection"`
				} `json:"security_and_analysis"`
			}
			if json.Unmarshal([]byte(secOut), &sa) == nil {
				ss := sa.SecurityAndAnalysis.SecretScanning.Status
				pp := sa.SecurityAndAnalysis.SecretScanningPushProtection.Status
				if ss != "" || pp != "" {
					res.SecretScanningStatus = fmt.Sprintf("scanning=%s,push_protection=%s", ss, pp)
				} else if res.IsPrivate {
					res.SecretScanningStatus = "plan_restricted"
				}
			}
		}
		auditOrApplyRuleset(ctx, in, &res)
	}

	inspectOrInstallHook(ctx, in, &res)
	return res, nil
}

func auditOrApplyRuleset(ctx context.Context, in releasegovapp.RepoHardenInput, res *releasegov.RepoHardenResult) {
	out, err := runCmd(ctx, in.RepoRoot, resolveGHBinary(), "api", "repos/"+res.Repo+"/rulesets")
	if err != nil {
		if strings.Contains(err.Error(), "403") || strings.Contains(strings.ToLower(err.Error()), "upgrade to github pro") {
			res.RulesetStatus = "plan_restricted"
			res.Warnings = append(res.Warnings, "GitHub rulesets require a public repository or GitHub Pro")
			return
		}
		res.RulesetStatus = "error"
		res.Warnings = append(res.Warnings, "rulesets query failed: "+err.Error())
		return
	}
	var existing []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal([]byte(out), &existing)
	var foundID int64
	for _, r := range existing {
		if r.Name == defaultRulesetName {
			foundID = r.ID
			break
		}
	}
	if foundID > 0 {
		res.RulesetStatus = "present"
	} else {
		res.RulesetStatus = "missing"
	}
	if in.Mode != "apply" {
		return
	}

	checks := in.RequiredChecks
	if len(checks) == 0 {
		checks = defaultRequiredChecks
	}
	var reqChecks []map[string]string
	for _, c := range checks {
		reqChecks = append(reqChecks, map[string]string{"context": c})
	}
	payload := map[string]any{
		"name":        defaultRulesetName,
		"target":      "branch",
		"enforcement": "active",
		"conditions": map[string]any{
			"ref_name": map[string]any{
				"include": []string{"refs/heads/main", "refs/heads/release/**"},
				"exclude": []string{},
			},
		},
		"rules": []map[string]any{
			{"type": "deletion"},
			{"type": "non_fast_forward"},
			{"type": "required_status_checks", "parameters": map[string]any{
				"strict_required_status_checks_policy": true,
				"required_status_checks":               reqChecks,
			}},
		},
	}
	body, _ := json.Marshal(payload)
	method, endpoint := "POST", "repos/"+res.Repo+"/rulesets"
	if foundID > 0 {
		method, endpoint = "PUT", fmt.Sprintf("repos/%s/rulesets/%d", res.Repo, foundID)
	}
	if _, err := runCmdStdin(ctx, in.RepoRoot, body, resolveGHBinary(), "api", "--method", method, endpoint, "--input", "-"); err != nil {
		res.Warnings = append(res.Warnings, "ruleset apply failed: "+err.Error())
		return
	}
	res.RulesetStatus = "active"
	res.RulesetApplied = true
	res.AppliedActions = append(res.AppliedActions, "applied GitHub ruleset "+defaultRulesetName)
}

func inspectOrInstallHook(ctx context.Context, in releasegovapp.RepoHardenInput, res *releasegov.RepoHardenResult) {
	hooksPath, _ := gitOutput(ctx, in.RepoRoot, "config", "--get", "core.hooksPath")
	repoHook := filepath.Join(in.RepoRoot, "scripts", "hooks", "pre-push")
	gitHook := filepath.Join(in.RepoRoot, ".git", "hooks", "pre-push")
	if hooksPath != "" {
		cand := filepath.Join(in.RepoRoot, hooksPath, "pre-push")
		if filepath.IsAbs(hooksPath) {
			cand = filepath.Join(hooksPath, "pre-push")
		}
		if _, err := os.Stat(cand); err == nil {
			res.PrePushHookStatus = "active"
			res.PrePushHookPath = cand
			return
		}
	}
	if _, err := os.Stat(gitHook); err == nil {
		res.PrePushHookStatus = "active"
		res.PrePushHookPath = gitHook
		return
	}
	if in.Mode != "apply" || !in.InstallHook {
		return
	}
	if _, err := os.Stat(repoHook); err == nil {
		if _, err := runCmd(ctx, in.RepoRoot, "git", "config", "core.hooksPath", "scripts/hooks"); err != nil {
			res.Warnings = append(res.Warnings, "git config core.hooksPath failed: "+err.Error())
			return
		}
		res.PrePushHookStatus = "active"
		res.PrePushHookPath = repoHook
		res.AppliedActions = append(res.AppliedActions, "enabled core.hooksPath=scripts/hooks")
		return
	}
	const hookScript = "#!/usr/bin/env bash\nset -euo pipefail\nukar-core preflight --dir \"$(git rev-parse --show-toplevel)\"\n"
	if err := os.MkdirAll(filepath.Dir(gitHook), 0o755); err != nil {
		res.Warnings = append(res.Warnings, "mkdir .git/hooks failed: "+err.Error())
		return
	}
	if err := os.WriteFile(gitHook, []byte(hookScript), 0o755); err != nil {
		res.Warnings = append(res.Warnings, "write pre-push hook failed: "+err.Error())
		return
	}
	res.PrePushHookStatus = "active"
	res.PrePushHookPath = gitHook
	res.AppliedActions = append(res.AppliedActions, "installed .git/hooks/pre-push")
}

func runCmd(ctx context.Context, dir, bin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		return trimmed, fmt.Errorf("%w: %s", err, trimmed)
	}
	return trimmed, nil
}

func runCmdStdin(ctx context.Context, dir string, stdin []byte, bin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		return trimmed, fmt.Errorf("%w: %s", err, trimmed)
	}
	return trimmed, nil
}
