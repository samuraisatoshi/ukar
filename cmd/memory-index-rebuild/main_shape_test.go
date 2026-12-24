package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeIndex(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTheDefaultShapeIsPlainAndTheLinkShapeIsAnOption(t *testing.T) {
	dir := memoryFixture(t)
	srv := fakeOllama(t)
	defer srv.Close()
	_, plain, _ := exec("-memory-dir", dir, "-ollama-url", srv.URL, "-print")
	if !strings.Contains(plain, "\n- feedback-trains.md — ") || strings.Contains(plain, "](") {
		t.Fatalf("the default index must have plain lines:\n%s", plain)
	}
	_, link, _ := exec("-memory-dir", dir, "-ollama-url", srv.URL, "-print", "-shape", "link")
	if !strings.Contains(link, "\n- [trains](feedback-trains.md) — ") {
		t.Fatalf("-shape link must give link lines:\n%s", link)
	}
}

func TestApplyReplacesALinkIndexWithPlainLinesAndKeepsTheBackup(t *testing.T) {
	dir := memoryFixture(t)
	old := "# Memory index\n\n- [trains](feedback-trains.md) — old hook\n- feedback-boats.md — plain old hook\n- ghost.md — gone\n"
	writeIndex(t, dir, old)
	archive := filepath.Join(t.TempDir(), "archive")
	srv := fakeOllama(t)
	defer srv.Close()
	// The dry run reads both shapes: 4 files have no line, and ghost.md is broken.
	_, dry, _ := exec("-memory-dir", dir, "-ollama-url", srv.URL)
	if !strings.Contains(dry, "COVERAGE missing 4, broken 1") || !strings.Contains(dry, "BROKEN LINKS: ghost.md") {
		t.Fatalf("dry run of a mixed index:\n%s", dry)
	}
	if code, out, errOut := exec("-memory-dir", dir, "-ollama-url", srv.URL, "-archive-dir", archive, "-apply"); code != 0 {
		t.Fatalf("apply: exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	newIndex, _ := os.ReadFile(filepath.Join(dir, "MEMORY.md"))
	backups, _ := filepath.Glob(filepath.Join(archive, "*", "MEMORY-*.md"))
	if strings.Contains(string(newIndex), "](") || strings.Contains(string(newIndex), "ghost") || len(backups) != 1 {
		t.Fatalf("new index:\n%s\nbackups %v", newIndex, backups)
	}
	if b, _ := os.ReadFile(backups[0]); string(b) != old {
		t.Fatalf("the backup does not hold the old index: %q", b)
	}
}

func TestABadShapeExitsTwoAndNamesTheTwoShapes(t *testing.T) {
	code, _, errOut := exec("-memory-dir", memoryFixture(t), "-shape", "markdown", "-verify=false")
	if code != 2 || !strings.Contains(errOut, "plain or link") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}
