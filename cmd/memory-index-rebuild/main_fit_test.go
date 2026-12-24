package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// manyTopics writes n topic files with a long description into a new memory folder.
func manyTopics(t *testing.T, n int) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "memory")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("feedback-memory-%03d-topic", i)
		desc := fmt.Sprintf("Memory number %d keeps a rule about the work of the agents, with a reason and a way to apply it in a session", i)
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(topic(name, "feedback", desc, fmt.Sprintf("Opening of memory %03d.", i))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTheReportShowsTheHookLengthTheShapeAndTheRunway(t *testing.T) {
	dir := manyTopics(t, 90)
	code, out, errOut := exec("-memory-dir", dir, "-verify=false", "-print")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	for _, want := range []string{"\nHOOK CHARS ", "\nSHAPE plain\n", "\nRUNWAY "} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout does not hold %q:\n%s", want, out)
		}
	}
	_, link, _ := exec("-memory-dir", dir, "-verify=false", "-shape", "link")
	if !strings.Contains(link, "\nSHAPE link\n") {
		t.Fatalf("-shape link must be in the report:\n%s", link)
	}
}

func TestFourHundredMemoriesAreRefusedWithTheCauseAndNothingIsWritten(t *testing.T) {
	dir := manyTopics(t, 400)
	before := folderHash(t, dir)
	code, out, _ := exec("-memory-dir", dir, "-verify=false")
	if code != 1 || !strings.Contains(out, "OVER BUDGET: tokens") || !strings.Contains(out, "\nHOOK CHARS 10\n") || !strings.Contains(out, "\nRUNWAY 0 ") {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
	srv := fakeOllama(t)
	defer srv.Close()
	code, out, _ = exec("-memory-dir", dir, "-ollama-url", srv.URL, "-archive-dir", t.TempDir(), "-apply", "-min-top3", "0.01")
	if code != 1 || !strings.Contains(out, "GATE: the proposed index is over its budget") || !strings.Contains(out, "archive or merge memories") || folderHash(t, dir) != before {
		t.Fatalf("apply: exit %d, stdout:\n%s", code, out)
	}
}
