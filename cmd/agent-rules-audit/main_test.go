package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoFixture writes the nine repo files. Each holds one rule of its own.
func repoFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"AGENTS.md":                            "First rule of the adapter that has enough words.",
		"CLAUDE.md":                            "Second rule of the adapter that has enough words.",
		"UKAR.md":                               "Third rule of the kernel that has enough words.",
		"scripts/hooks/context/guardrails.md":  "Fourth rule of the hook that has enough words.",
		"scripts/hooks/context/topology.md":    "Tenth rule of the topology list that has enough words.",
		"docs/agent-rules/communication.md":    "Fifth rule of the writing family that has enough words.",
		"docs/agent-rules/tools-routing.md":    "Sixth rule of the routing family that has enough words.",
		"docs/agent-rules/kanban-lifecycle.md": "Seventh rule of the lifecycle family that has enough words.",
		"docs/agent-rules/design.md":           "Eighth rule of the design family that has enough words.",
		"docs/agent-rules/git.md":              "Ninth rule of the branch family that has enough words.",
	}
	for rel, text := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func exec(args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = run(args, &o, &e)
	return code, o.String(), e.String()
}

func TestRunCleanRepoExitsZeroAndPrintsTheTable(t *testing.T) {
	code, out, errOut := exec("-repo", repoFixture(t))
	if code != 0 || errOut != "" || !strings.Contains(out, "RESULT: clean") || !strings.Contains(out, "guardrails.md") {
		t.Fatalf("exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
}

func TestRunSeededDuplicateExitsOneAndNamesBothFiles(t *testing.T) {
	root := repoFixture(t)
	shared := "Write all agent text in ASD-STE100 English.\n"
	for _, rel := range []string{"AGENTS.md", "CLAUDE.md"} {
		p := filepath.Join(root, rel)
		raw, _ := os.ReadFile(p)
		if err := os.WriteFile(p, append(raw, []byte("\n"+shared)...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	code, out, _ := exec("-repo", root)
	if code != 1 || !strings.Contains(out, "write all agent text in asd-ste100 english") || !strings.Contains(out, "AGENTS.md, CLAUDE.md") {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
}

func TestRunSeededConflictExitsOneAndNamesTheValues(t *testing.T) {
	root := repoFixture(t)
	global := filepath.Join(t.TempDir(), "AGENTS.md")
	if err := os.WriteFile(global, []byte("LOC ≤ 550 / file."), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "UKAR.md"), []byte("Third rule of the kernel. LOC ≤ 540 / file."), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := exec("-repo", root, "-global", global)
	if code != 1 || !strings.Contains(out, "lines-per-file (decided 540): 540 [UKAR.md] | 550 [~/AGENTS.md (global)]") {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
}

func TestRunAddsTheGlobalAndMemoryLayersOnRequest(t *testing.T) {
	dir := t.TempDir()
	g := filepath.Join(dir, "AGENTS.md")
	m := filepath.Join(dir, "MEMORY.md")
	for _, p := range []string{g, m} {
		if err := os.WriteFile(p, []byte("A rule that has enough words in it."), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, out, _ := exec("-repo", repoFixture(t), "-global", g, "-memory", m)
	if !strings.Contains(out, "~/AGENTS.md (global)") || !strings.Contains(out, "MEMORY.md") {
		t.Fatalf("stdout:\n%s", out)
	}
}

func TestRunMissingFileExitsTwoAndNamesIt(t *testing.T) {
	root := repoFixture(t)
	if err := os.Remove(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := exec("-repo", root)
	if code != 2 || out != "" || !strings.Contains(errOut, "CLAUDE.md") {
		t.Fatalf("exit %d, stdout %q, stderr %q: want 2, nothing on stdout, the file named", code, out, errOut)
	}
}

func TestRunBadFlagExitsTwo(t *testing.T) {
	if code, _, errOut := exec("-nope"); code != 2 || errOut == "" {
		t.Fatalf("exit %d, stderr %q: want 2 and a message", code, errOut)
	}
}

func TestRunJSONIsValid(t *testing.T) {
	code, out, _ := exec("-repo", repoFixture(t), "-json")
	var got struct {
		Clean  bool `json:"clean"`
		Layers []struct {
			Name string `json:"name"`
		} `json:"layers"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || !got.Clean || len(got.Layers) != 10 {
		t.Fatalf("exit %d, error %v, report %+v", code, err, got)
	}
}

func TestRunOnlyReadsTheFiles(t *testing.T) {
	root := repoFixture(t)
	hash := func() [32]byte {
		h := sha256.New()
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, _ error) error {
			if d != nil && !d.IsDir() {
				raw, _ := os.ReadFile(p)
				h.Write([]byte(p))
				h.Write(raw)
			}
			return nil
		})
		var out [32]byte
		copy(out[:], h.Sum(nil))
		return out
	}
	before := hash()
	exec("-repo", root)
	exec("-repo", root, "-json")
	if hash() != before {
		t.Fatal("the audit changed a file or added one")
	}
}

// The real case at the time of the audit: no layer says 540, and the layers that give a limit say 550.
func TestRunWrongValueInOneLayerExitsOne(t *testing.T) {
	root := repoFixture(t)
	if err := os.WriteFile(filepath.Join(root, "scripts/hooks/context/guardrails.md"), []byte("Keep SOLID+DDD and ≤550 LOC/file."), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := exec("-repo", root)
	if code != 1 || !strings.Contains(out, "lines-per-file (decided 540): 550 [guardrails.md]") {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
}

// The layers that load at each session start are AGENTS.md, CLAUDE.md, guardrails.md, the global file and the memory index.
func TestRunMarksTheLayersThatLoadAtStart(t *testing.T) {
	dir := t.TempDir()
	g := filepath.Join(dir, "AGENTS.md")
	m := filepath.Join(dir, "MEMORY.md")
	for _, p := range []string{g, m} {
		if err := os.WriteFile(p, []byte("A rule that has enough words in it."), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, out, _ := exec("-repo", repoFixture(t), "-global", g, "-memory", m, "-json")
	var got struct {
		Layers []struct {
			Name  string `json:"name"`
			Eager bool   `json:"eager"`
		} `json:"layers"`
		EagerTokens int `json:"eager_tokens"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"AGENTS.md": true, "CLAUDE.md": true, "UKAR.md": false, "guardrails.md": true, "topology.md": true,
		"agent-rules/communication.md": false, "agent-rules/tools-routing.md": false, "agent-rules/kanban-lifecycle.md": false,
		"agent-rules/design.md": false, "agent-rules/git.md": false, "~/AGENTS.md (global)": true, "MEMORY.md": true,
	}
	for _, l := range got.Layers {
		if l.Eager != want[l.Name] {
			t.Errorf("%s eager = %v, want %v", l.Name, l.Eager, want[l.Name])
		}
	}
	if len(got.Layers) != len(want) || got.EagerTokens == 0 {
		t.Fatalf("layers %d, eager tokens %d: want %d layers and a non-zero eager total", len(got.Layers), got.EagerTokens, len(want))
	}
}
