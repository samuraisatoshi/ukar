package secsurface

// gate_config.go — which repositories and target branches the PR gate covers (CD-SECSURF-FIREBASE-PR-GATE).
// The file is config/secsurf-gate.yaml of ukar-core. A repository that it does not list has no gate.

import (
	"fmt"
	"strings"
)

// GateRepo is one covered repository. Repositories holds each form ADO can give: the name and the id.
type GateRepo struct {
	Workspace    string   `yaml:"workspace" json:"workspace"`
	Project      string   `yaml:"project" json:"project"`
	Repositories []string `yaml:"repositories" json:"repositories"`
	Branches     []string `yaml:"branches" json:"branches"`
}

// GateConfig is the gate switch of ukar-core.
type GateConfig struct {
	Version int        `yaml:"version" json:"version"`
	Repos   []GateRepo `yaml:"repos" json:"repos"`
}

// Validate checks the config: version 1, every field set, no repository listed twice.
func (c GateConfig) Validate() error {
	if c.Version != GateFileVersion {
		return fmt.Errorf("%w: gate config version %d, want %d", ErrGateFile, c.Version, GateFileVersion)
	}
	seen := map[string]bool{}
	for i, r := range c.Repos {
		if strings.TrimSpace(r.Workspace) == "" || strings.TrimSpace(r.Project) == "" || len(r.Repositories) == 0 || len(r.Branches) == 0 {
			return fmt.Errorf("%w: gate repo %d needs workspace, project, repositories and branches", ErrGateFile, i)
		}
		for _, id := range r.Repositories {
			key := strings.ToLower(r.Project + "/" + id)
			if strings.TrimSpace(id) == "" || seen[key] {
				return fmt.Errorf("%w: gate repo %d: repository %q is empty or listed twice", ErrGateFile, i, id)
			}
			seen[key] = true
		}
		for _, b := range r.Branches {
			if strings.TrimSpace(b) == "" || strings.HasPrefix(b, "refs/") {
				return fmt.Errorf("%w: gate repo %d: branch %q must be a short branch name", ErrGateFile, i, b)
			}
		}
	}
	return nil
}

// Repo gives the entry of a repository. Project and repository compare with no case.
func (c GateConfig) Repo(project, repo string) (GateRepo, bool) {
	for _, r := range c.Repos {
		if !strings.EqualFold(r.Project, project) {
			continue
		}
		for _, id := range r.Repositories {
			if strings.EqualFold(id, repo) {
				return r, true
			}
		}
	}
	return GateRepo{}, false
}

// Protects is true when the branch is a protected target branch of the entry.
func (r GateRepo) Protects(branch string) bool {
	branch = strings.TrimPrefix(branch, "refs/heads/")
	for _, b := range r.Branches {
		if b == branch {
			return true
		}
	}
	return false
}
