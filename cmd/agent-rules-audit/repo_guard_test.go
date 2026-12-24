package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The audit runs in the test suite on the files of the repo only (CD-AGENT-RULES-SINGLE-SOURCE, task T06).
// A repeated rule, a conflicting value or a layer over its budget fails the build.

func repoRootDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test folder")
		}
		dir = parent
	}
}

type guardReport struct {
	Clean  bool `json:"clean"`
	Layers []struct {
		Name   string `json:"name"`
		Tokens int    `json:"tokens"`
		Eager  bool   `json:"eager"`
	} `json:"layers"`
	EagerTokens int `json:"eager_tokens"`
}

func realReport(t *testing.T) guardReport {
	t.Helper()
	code, out, errOut := exec("-repo", repoRootDir(t), "-json")
	if errOut != "" || (code != 0 && code != 1) {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	var rep guardReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	return rep
}

func TestRepoFilesHaveNoRepeatedRuleNoConflictAndStayInBudget(t *testing.T) {
	code, out, errOut := exec("-repo", repoRootDir(t))
	if code != 0 {
		t.Fatalf("the instruction files of the repo are not clean (exit %d, stderr %q). Fix the files, or the decided value. Run scripts/agent-rules-audit.sh.\n%s", code, errOut, out)
	}
}

func TestRepoAuditReadsNoFileOutsideTheRepo(t *testing.T) {
	for _, l := range realReport(t).Layers {
		if l.Name == "~/AGENTS.md (global)" || l.Name == "MEMORY.md" {
			t.Fatalf("the layer %q is a file of the home folder: the suite must not read it", l.Name)
		}
	}
}

func TestRepoKernelAndAdaptersAreInsideTheirBudget(t *testing.T) {
	limits := map[string]int{"guardrails.md": 600, "AGENTS.md": 400, "CLAUDE.md": 400}
	seen := map[string]bool{}
	for _, l := range realReport(t).Layers {
		if max, ok := limits[l.Name]; ok {
			seen[l.Name] = true
			if l.Tokens > max {
				t.Errorf("%s has %d tokens, the limit is %d", l.Name, l.Tokens, max)
			}
		}
	}
	for name := range limits {
		if !seen[name] {
			t.Errorf("the audit has no layer %s", name)
		}
	}
}

func TestRepoLayersThatLoadAtStartAreMarked(t *testing.T) {
	eager := map[string]bool{}
	for _, l := range realReport(t).Layers {
		if l.Eager {
			eager[l.Name] = true
		}
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md", "guardrails.md", "topology.md"} {
		if !eager[name] {
			t.Errorf("%s must load at start", name)
		}
	}
}

func TestSeededKernelOverBudgetFailsTheAudit(t *testing.T) {
	root := repoFixture(t)
	kernel := filepath.Join(root, "scripts/hooks/context/guardrails.md")
	if err := os.WriteFile(kernel, []byte(strings.Repeat("x", 2401)), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := exec("-repo", root)
	if code != 1 || !strings.Contains(out, "guardrails.md: 601 tokens, the limit is 600") {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
}

func TestSeededKernelAtTheLimitPasses(t *testing.T) {
	root := repoFixture(t)
	kernel := filepath.Join(root, "scripts/hooks/context/guardrails.md")
	if err := os.WriteFile(kernel, []byte(strings.Repeat("x", 2400)), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := exec("-repo", root); code != 0 {
		t.Fatalf("600 tokens are inside the limit: exit %d, stdout:\n%s", code, out)
	}
}

func TestSeededAdapterOverBudgetFailsTheAudit(t *testing.T) {
	root := repoFixture(t)
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte(strings.Repeat("x", 1601)), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := exec("-repo", root)
	if code != 1 || !strings.Contains(out, "CLAUDE.md: 401 tokens, the limit is 400") {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
}

func TestSeededEagerTotalOverBudgetFailsTheAudit(t *testing.T) {
	dir := t.TempDir()
	memory := filepath.Join(dir, "MEMORY.md")
	// 7,990 characters are 1,998 tokens: under the limit of the index. The eager total is then 4,012 tokens.
	if err := os.WriteFile(memory, []byte(strings.Repeat("x", 7990)), 0o600); err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(dir, "AGENTS.md")
	if err := os.WriteFile(global, []byte(strings.Repeat("y", 2400)), 0o600); err != nil {
		t.Fatal(err)
	}
	root := repoFixture(t)
	for _, rel := range []string{"AGENTS.md", "CLAUDE.md"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(strings.Repeat("z", 1600)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scripts/hooks/context/guardrails.md"), []byte(strings.Repeat("w", 2400)), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := exec("-repo", root, "-global", global, "-memory", memory)
	if code != 1 || !strings.Contains(out, "loaded at start: ") || !strings.Contains(out, "the limit is 4000") {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
}
