package releasegov

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

// Visibility controls how strict leak checks are for a repository.
type Visibility string

const (
	VisibilityPublic  Visibility = "public"
	VisibilityPrivate Visibility = "private"
)

// ErrPolicyInvalid wraps validation errors for .ukar/release-policy.yaml.
var ErrPolicyInvalid = errors.New("releasegov: policy invalid")

var nonIgnorableSecChecks = map[string]bool{
	"no-hardcoded-secrets":        true,
	"no-tailscale-host-or-ip-leak": true,
	"no-local-user-path-leak":     true,
}

// Policy defines deterministic release, branch, and leak-prevention rules.
type Policy struct {
	Version             int        `yaml:"version" json:"version"`
	Visibility          Visibility `yaml:"visibility" json:"visibility"`
	ProtectedBranches   []string   `yaml:"protected_branches" json:"protected_branches"`
	AllowForcePush      bool       `yaml:"allow_force_push" json:"allow_force_push"`
	RequireCleanTree    bool       `yaml:"require_clean_tree" json:"require_clean_tree"`
	RequireStackVerify  bool       `yaml:"require_stack_verify" json:"require_stack_verify"`
	RequireLander       bool       `yaml:"require_lander" json:"require_lander"`
	RequireSecSurface      bool       `yaml:"require_secsurface" json:"require_secsurface"`
	SecSurfaceIgnoreChecks []string   `yaml:"secsurface_ignore_checks" json:"secsurface_ignore_checks,omitempty"`
	ReleaseBranchWindow    int        `yaml:"release_branch_window" json:"release_branch_window"`
	ForbiddenPaths      []string   `yaml:"forbidden_paths" json:"forbidden_paths"`
	AllowlistPaths      []string   `yaml:"allowlist_paths" json:"allowlist_paths"`
	AllowedTSNetHosts   []string   `yaml:"allowed_ts_net_hosts" json:"allowed_ts_net_hosts"`
	AllowedLocalUsers   []string   `yaml:"allowed_local_users" json:"allowed_local_users"`
}

// DefaultPolicy returns fail-closed defaults when a workspace has no policy file.
func DefaultPolicy() Policy {
	return Policy{
		Version:             1,
		Visibility:          VisibilityPublic,
		ProtectedBranches:   []string{"main", "release/*"},
		AllowForcePush:      false,
		RequireCleanTree:    true,
		RequireStackVerify:  false,
		RequireSecSurface:   true,
		ReleaseBranchWindow: 2,
		ForbiddenPaths:      []string{".env", ".mcp.json"},
	}
}

// Validate checks policy invariants and rejects unsafe or malformed definitions.
func (p Policy) Validate() error {
	if p.Version != 1 {
		return fmt.Errorf("%w: version must be 1, got %d", ErrPolicyInvalid, p.Version)
	}
	if p.Visibility != VisibilityPublic && p.Visibility != VisibilityPrivate {
		return fmt.Errorf("%w: visibility must be public or private, got %q", ErrPolicyInvalid, p.Visibility)
	}
	if p.ReleaseBranchWindow < 0 {
		return fmt.Errorf("%w: release_branch_window must be >= 0, got %d", ErrPolicyInvalid, p.ReleaseBranchWindow)
	}
	for _, pat := range p.ProtectedBranches {
		if strings.TrimSpace(pat) == "" {
			return fmt.Errorf("%w: protected_branches contains an empty pattern", ErrPolicyInvalid)
		}
		if _, err := path.Match(pat, "main"); err != nil {
			return fmt.Errorf("%w: invalid protected branch pattern %q: %v", ErrPolicyInvalid, pat, err)
		}
	}
	for _, pat := range p.AllowlistPaths {
		if strings.TrimSpace(pat) == "" {
			return fmt.Errorf("%w: allowlist_paths contains an empty pattern", ErrPolicyInvalid)
		}
	}
	for _, pat := range p.ForbiddenPaths {
		if strings.TrimSpace(pat) == "" {
			return fmt.Errorf("%w: forbidden_paths contains an empty pattern", ErrPolicyInvalid)
		}
	}
	for _, chk := range p.SecSurfaceIgnoreChecks {
		id := strings.TrimSpace(chk)
		if id == "" {
			return fmt.Errorf("%w: secsurface_ignore_checks contains an empty check id", ErrPolicyInvalid)
		}
		if nonIgnorableSecChecks[id] {
			return fmt.Errorf("%w: cannot ignore leak-and-privacy check %q", ErrPolicyInvalid, id)
		}
	}
	return nil
}

// CountBlockingSecSurfaceFails counts critical/high failing entries not listed in SecSurfaceIgnoreChecks.
// Leak-and-privacy checks can never be ignored even if passed in memory.
func (p Policy) CountBlockingSecSurfaceFails(failing []string) int {
	ignored := make(map[string]bool, len(p.SecSurfaceIgnoreChecks))
	for _, id := range p.SecSurfaceIgnoreChecks {
		trim := strings.TrimSpace(id)
		if trim != "" && !nonIgnorableSecChecks[trim] {
			ignored[trim] = true
		}
	}
	count := 0
	for _, entry := range failing {
		sev, checkID, ok := strings.Cut(strings.TrimSpace(entry), " ")
		if !ok || (sev != SeverityCritical && sev != SeverityHigh) {
			continue
		}
		if ignored[strings.TrimSpace(checkID)] {
			continue
		}
		count++
	}
	return count
}

// Hash returns the SHA-256 hex digest of the canonical JSON policy.
func (p Policy) Hash() string {
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// IsProtectedBranch reports whether branch matches any protected branch glob.
func (p Policy) IsProtectedBranch(branch string) bool {
	b := strings.TrimPrefix(strings.TrimSpace(branch), "refs/heads/")
	for _, pat := range p.ProtectedBranches {
		if ok, err := path.Match(pat, b); err == nil && ok {
			return true
		}
	}
	return false
}

// IsValidBranchName rejects empty names, flag-like names, refspec force/delete chars, spaces, and traversal tokens.
func IsValidBranchName(branch string) bool {
	b := strings.TrimSpace(branch)
	if b == "" || strings.HasPrefix(b, "-") || strings.HasPrefix(b, "+") ||
		strings.ContainsAny(b, " \t\r\n:") || strings.Contains(b, "..") {
		return false
	}
	return true
}

// CheckReleaseBranchWindow enforces the Linux-kernel N/N-1 sliding window on release/vX.Y branches.
func CheckReleaseBranchWindow(branches []string, maxWindow int) []Finding {
	if maxWindow <= 0 {
		return nil
	}
	type relBranch struct {
		name  string
		major int
		minor int
	}
	var parsed []relBranch
	for _, b := range branches {
		name := strings.TrimPrefix(strings.TrimSpace(b), "refs/heads/")
		ver, ok := strings.CutPrefix(name, "release/v")
		if !ok {
			continue
		}
		parts := strings.Split(ver, ".")
		if len(parts) < 2 {
			continue
		}
		maj, err1 := strconv.Atoi(parts[0])
		min, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil {
			continue
		}
		parsed = append(parsed, relBranch{name: name, major: maj, minor: min})
	}
	byMajor := map[int][]relBranch{}
	for _, rb := range parsed {
		byMajor[rb.major] = append(byMajor[rb.major], rb)
	}
	var findings []Finding
	for _, list := range byMajor {
		if len(list) <= maxWindow {
			continue
		}
		sort.Slice(list, func(i, j int) bool { return list[i].minor > list[j].minor })
		for _, stale := range list[maxWindow:] {
			findings = append(findings, Finding{
				Check:    "release_branch_window",
				Severity: SeverityMedium,
				Path:     stale.name,
				Rule:     "window_exceeded",
				Message:  fmt.Sprintf("release branch %s exceeds the active window of %d minor branches", stale.name, maxWindow),
			})
		}
	}
	return findings
}
