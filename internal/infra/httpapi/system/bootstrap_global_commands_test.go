package syshttp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writeFile(%s): %v", path, err)
	}
}

func TestSyncGlobalCommands_InstallsNewFile(t *testing.T) {
	srcDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "nested", "commands")

	writeFile(t, filepath.Join(srcDir, "delegate-ukar.md"), "hello world")

	detail, warnings := syncGlobalCommands(srcDir, destDir)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if detail != "delegate-ukar.md: installed" {
		t.Fatalf("unexpected detail: %q", detail)
	}

	got, err := os.ReadFile(filepath.Join(destDir, "delegate-ukar.md"))
	if err != nil {
		t.Fatalf("dest file not created: %v", err)
	}
	if string(got) != "hello world" {
		t.Fatalf("dest content mismatch: %q", got)
	}
}

func TestSyncGlobalCommands_UpdatesDifferentFile(t *testing.T) {
	srcDir := t.TempDir()
	destDir := t.TempDir()

	writeFile(t, filepath.Join(srcDir, "delegate-ukar.md"), "new content")
	writeFile(t, filepath.Join(destDir, "delegate-ukar.md"), "old content")

	detail, warnings := syncGlobalCommands(srcDir, destDir)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if detail != "delegate-ukar.md: updated" {
		t.Fatalf("unexpected detail: %q", detail)
	}

	got, err := os.ReadFile(filepath.Join(destDir, "delegate-ukar.md"))
	if err != nil {
		t.Fatalf("dest file missing: %v", err)
	}
	if string(got) != "new content" {
		t.Fatalf("dest content not updated: %q", got)
	}
}

func TestSyncGlobalCommands_UnchangedWhenIdentical(t *testing.T) {
	srcDir := t.TempDir()
	destDir := t.TempDir()

	writeFile(t, filepath.Join(srcDir, "delegate-ukar.md"), "same content")
	writeFile(t, filepath.Join(destDir, "delegate-ukar.md"), "same content")

	detail, warnings := syncGlobalCommands(srcDir, destDir)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if detail != "delegate-ukar.md: unchanged" {
		t.Fatalf("unexpected detail: %q", detail)
	}
}

func TestSyncGlobalCommands_MissingSourceDirWarns(t *testing.T) {
	srcDir := filepath.Join(t.TempDir(), "does-not-exist")
	destDir := t.TempDir()

	detail, warnings := syncGlobalCommands(srcDir, destDir)
	if detail != "" {
		t.Fatalf("expected empty detail, got %q", detail)
	}
	if len(warnings) != 1 {
		t.Fatalf("expected exactly one warning, got %v", warnings)
	}
}

func TestSyncGlobalCommands_CreatesDestDirOnDemand(t *testing.T) {
	srcDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "a", "b", "c")

	writeFile(t, filepath.Join(srcDir, "delegate-ukar.md"), "content")

	if _, err := os.Stat(destDir); !os.IsNotExist(err) {
		t.Fatalf("destDir should not exist yet: %v", err)
	}

	_, warnings := syncGlobalCommands(srcDir, destDir)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}

	if _, err := os.Stat(destDir); err != nil {
		t.Fatalf("destDir was not created: %v", err)
	}
}

func TestSyncGlobalCommands_IgnoresNonMarkdownFiles(t *testing.T) {
	srcDir := t.TempDir()
	destDir := t.TempDir()

	writeFile(t, filepath.Join(srcDir, "delegate-ukar.md"), "content")
	writeFile(t, filepath.Join(srcDir, "README.txt"), "ignored")

	detail, warnings := syncGlobalCommands(srcDir, destDir)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if detail != "delegate-ukar.md: installed" {
		t.Fatalf("unexpected detail: %q", detail)
	}
	if _, err := os.Stat(filepath.Join(destDir, "README.txt")); !os.IsNotExist(err) {
		t.Fatalf("README.txt should not have been copied")
	}
}

func TestSyncGlobalCommands_PrunesRenamedSourceFile(t *testing.T) {
	srcDir := t.TempDir()
	destDir := t.TempDir()

	writeFile(t, filepath.Join(srcDir, "old-name.md"), "content")
	if _, warnings := syncGlobalCommands(srcDir, destDir); len(warnings) != 0 {
		t.Fatalf("unexpected warnings on install: %v", warnings)
	}

	if err := os.Remove(filepath.Join(srcDir, "old-name.md")); err != nil {
		t.Fatalf("remove source: %v", err)
	}
	writeFile(t, filepath.Join(srcDir, "new-name.md"), "content")

	detail, warnings := syncGlobalCommands(srcDir, destDir)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings on rename sync: %v", warnings)
	}
	if detail != "new-name.md: installed; old-name.md: removed (stale)" {
		t.Fatalf("unexpected detail: %q", detail)
	}
	if _, err := os.Stat(filepath.Join(destDir, "old-name.md")); !os.IsNotExist(err) {
		t.Fatalf("old-name.md should have been pruned")
	}
	if _, err := os.Stat(filepath.Join(destDir, "new-name.md")); err != nil {
		t.Fatalf("new-name.md should exist: %v", err)
	}
}

func TestSyncGlobalCommands_NeverPrunesFileNotInManifest(t *testing.T) {
	srcDir := t.TempDir()
	destDir := t.TempDir()

	writeFile(t, filepath.Join(srcDir, "tracked.md"), "content")
	writeFile(t, filepath.Join(destDir, "custom.md"), "the user's own file")

	if _, warnings := syncGlobalCommands(srcDir, destDir); len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}

	got, err := os.ReadFile(filepath.Join(destDir, "custom.md"))
	if err != nil {
		t.Fatalf("custom.md should survive: %v", err)
	}
	if string(got) != "the user's own file" {
		t.Fatalf("custom.md content changed: %q", got)
	}
}

func TestSyncGlobalCommands_NeverPrunesUserModifiedTrackedFile(t *testing.T) {
	srcDir := t.TempDir()
	destDir := t.TempDir()

	writeFile(t, filepath.Join(srcDir, "a.md"), "original")
	if _, warnings := syncGlobalCommands(srcDir, destDir); len(warnings) != 0 {
		t.Fatalf("unexpected warnings on install: %v", warnings)
	}

	// User edits the installed file directly, then its source disappears.
	writeFile(t, filepath.Join(destDir, "a.md"), "edited by user")
	if err := os.Remove(filepath.Join(srcDir, "a.md")); err != nil {
		t.Fatalf("remove source: %v", err)
	}
	writeFile(t, filepath.Join(srcDir, "b.md"), "content")

	detail, warnings := syncGlobalCommands(srcDir, destDir)
	if len(warnings) != 1 {
		t.Fatalf("expected exactly one warning about the modified file, got %v", warnings)
	}
	if detail != "b.md: installed" {
		t.Fatalf("unexpected detail: %q", detail)
	}
	got, err := os.ReadFile(filepath.Join(destDir, "a.md"))
	if err != nil {
		t.Fatalf("a.md should survive: %v", err)
	}
	if string(got) != "edited by user" {
		t.Fatalf("a.md content was overwritten: %q", got)
	}
}

func TestSyncGlobalCommands_ManifestPersistedWithContentHash(t *testing.T) {
	srcDir := t.TempDir()
	destDir := t.TempDir()

	writeFile(t, filepath.Join(srcDir, "a.md"), "content")
	if _, warnings := syncGlobalCommands(srcDir, destDir); len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}

	raw, err := os.ReadFile(filepath.Join(destDir, globalCommandsManifestFile))
	if err != nil {
		t.Fatalf("manifest not written: %v", err)
	}
	var m commandManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("manifest is not valid JSON: %v", err)
	}
	if m["a.md"] != hashContent([]byte("content")) {
		t.Fatalf("manifest hash mismatch for a.md: %v", m)
	}
}

func TestSyncGlobalCommands_CorruptManifestTreatedAsEmpty(t *testing.T) {
	srcDir := t.TempDir()
	destDir := t.TempDir()

	writeFile(t, filepath.Join(srcDir, "a.md"), "content")
	writeFile(t, filepath.Join(destDir, globalCommandsManifestFile), "{not valid json")

	detail, warnings := syncGlobalCommands(srcDir, destDir)
	if len(warnings) != 0 {
		t.Fatalf("corrupt manifest should not produce warnings, got: %v", warnings)
	}
	if detail != "a.md: installed" {
		t.Fatalf("unexpected detail: %q", detail)
	}
}

// TestGlobalCommandDestDirs_IncludesClaudeAndOpenCode (CD-GRILL-ME-UKAR-GLOBAL-INSTALL):
// global commands must be synced into both Claude Code's and OpenCode's
// commands directory, given the same home dir.
func TestGlobalCommandDestDirs_IncludesClaudeAndOpenCode(t *testing.T) {
	dests := globalCommandDestDirs("/home/u")

	want := map[string]string{
		"claude":   filepath.Join("/home/u", ".claude", "commands"),
		"opencode": filepath.Join("/home/u", ".config", "opencode", "commands"),
	}
	if len(dests) != len(want) {
		t.Fatalf("len(dests) = %d, want %d (%v)", len(dests), len(want), dests)
	}
	for _, d := range dests {
		wantDir, ok := want[d.Host]
		if !ok {
			t.Fatalf("unexpected host %q in %v", d.Host, dests)
		}
		if d.Dir != wantDir {
			t.Errorf("host %q: dir = %q, want %q", d.Host, d.Dir, wantDir)
		}
	}
}

// TestResolveProjectFile_PackageLayout simulates a real packaged install
// (scripts/package.sh): the binary sits in <pkg>/bin/, a sibling of
// <pkg>/.ukar/commands/global — not its parent. Before
// CD-INSTALLER-GLOBAL-COMMANDS-NEVER-PACKAGED, projectFile only tried
// exeDir+rel, which never found this layout; it worked in dev only because
// the cwd fallback happened to point at the repo root. cwd is set to an
// unrelated empty temp dir here specifically to prove the parent-dir try
// (not the cwd fallback) is what resolves it.
func TestResolveProjectFile_PackageLayout(t *testing.T) {
	pkgDir := t.TempDir()
	exeDir := filepath.Join(pkgDir, "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatalf("mkdir exeDir: %v", err)
	}
	globalDir := filepath.Join(pkgDir, ".ukar", "commands", "global")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatalf("mkdir globalDir: %v", err)
	}
	writeFile(t, filepath.Join(globalDir, "grill-me-ukar.md"), "# grill me")

	unrelatedCwd := t.TempDir()

	got := resolveProjectFile(exeDir, unrelatedCwd, ".ukar/commands/global")
	want := globalDir
	if got != want {
		t.Fatalf("resolveProjectFile = %q, want %q", got, want)
	}
}

func TestResolveProjectFile_FallsBackToCwdWhenNotNextToExe(t *testing.T) {
	exeDir := t.TempDir() // nothing here, nor in its parent
	cwd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, "scripts"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(cwd, "scripts", "register.js"), "// dev-only tool")

	got := resolveProjectFile(exeDir, cwd, "scripts/register.js")
	want := filepath.Join(cwd, "scripts/register.js")
	if got != want {
		t.Fatalf("resolveProjectFile = %q, want %q", got, want)
	}
}

func TestResolveProjectFile_EmptyCwdSkipsThatCandidate(t *testing.T) {
	exeDir := t.TempDir() // nothing here, nor in its parent, nowhere else to look

	got := resolveProjectFile(exeDir, "", "scripts/register.js")
	if got != "" {
		t.Fatalf("resolveProjectFile = %q, want empty", got)
	}
}
