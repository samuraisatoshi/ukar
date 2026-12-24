package releasegov

import (
	"errors"
	"fmt"
)

// ErrPreflightBlocked signals that a gated release or GitHub operation was refused by preflight.
var ErrPreflightBlocked = errors.New("releasegov: preflight blocked")

// ErrInvalidInput signals malformed arguments passed to a release governance operation.
var ErrInvalidInput = errors.New("releasegov: invalid input")

// PreflightBlockedError carries the full deterministic receipt of a blocked operation.
type PreflightBlockedError struct {
	Receipt PreflightReceipt
}

func (e *PreflightBlockedError) Error() string {
	return fmt.Sprintf("%s: %d finding(s) for commit %s", ErrPreflightBlocked, len(e.Receipt.Findings), shortSHA(e.Receipt.HeadSHA))
}

func (e *PreflightBlockedError) Unwrap() error { return ErrPreflightBlocked }

// RepoHardenResult reports the measured state and applied actions of github.repo-harden.
type RepoHardenResult struct {
	Mode                 string   `json:"mode"`
	Repo                 string   `json:"repo,omitempty"`
	IsPrivate            bool     `json:"is_private"`
	RulesetStatus        string   `json:"ruleset_status"`
	RulesetApplied       bool     `json:"ruleset_applied"`
	SecretScanningStatus string   `json:"secret_scanning_status"`
	PrePushHookStatus    string   `json:"pre_push_hook_status"`
	PrePushHookPath      string   `json:"pre_push_hook_path,omitempty"`
	Warnings             []string `json:"warnings,omitempty"`
	AppliedActions       []string `json:"applied_actions,omitempty"`
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
