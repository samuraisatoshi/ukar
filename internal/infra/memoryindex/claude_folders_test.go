package memoryindex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

type rootsFake struct {
	roots []string
	err   error
}

func (r rootsFake) RootsForWorkspace(context.Context, string) ([]string, error) {
	return r.roots, r.err
}

// claudeHome makes a home with the projects folder of Claude Code and the memory folder of a workspace root.
type claudeHome struct {
	home, root, projects, slugDir, memDir string
}

func newClaudeHome(t *testing.T) claudeHome {
	t.Helper()
	h := claudeHome{home: t.TempDir(), root: filepath.Join(t.TempDir(), "my_workspace")}
	h.projects = filepath.Join(h.home, ".claude", "projects")
	h.slugDir = filepath.Join(h.projects, ds.ProjectSlug(h.root))
	h.memDir = filepath.Join(h.slugDir, ds.MemoryDirName)
	if err := os.MkdirAll(h.memDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h claudeHome) finder(roots ...string) ClaudeFolders {
	return ClaudeFolders{Roots: rootsFake{roots: roots}, Home: h.home}
}

func resolved(t *testing.T, path string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeFoldersFindsTheFolderOfThePrimaryRoot(t *testing.T) {
	h := newClaudeHome(t)
	f, err := h.finder(h.root).Folder(context.Background(), "WS")
	if err != nil {
		t.Fatal(err)
	}
	mem := resolved(t, h.memDir)
	idx := filepath.Join(mem, ds.IndexFile)
	archive := filepath.Join(resolved(t, h.slugDir), ds.ArchiveDirName)
	if src, ok := f.Source.(DirSource); !ok || src.Dir != mem {
		t.Fatalf("source = %#v, want the folder %s", f.Source, mem)
	}
	if fi, ok := f.Index.(FileIndex); !ok || fi.Path != idx {
		t.Fatalf("index = %#v, want %s", f.Index, idx)
	}
	if sink, ok := f.Sink.(FileSink); !ok || sink.Path != idx || sink.ArchiveDir != archive {
		t.Fatalf("sink = %#v, want the index %s and the archive %s", f.Sink, idx, archive)
	}
}

func TestClaudeFoldersUsesOnlyThePrimaryRoot(t *testing.T) {
	h := newClaudeHome(t)
	other := filepath.Join(t.TempDir(), "other_root")
	if _, err := h.finder(h.root, other).Folder(context.Background(), "WS"); err != nil {
		t.Fatalf("primary first: %v", err)
	}
	// The folder of the second root exists, but the first root has none: the answer is not found, and the second root is not tried.
	if err := os.MkdirAll(filepath.Join(h.projects, ds.ProjectSlug(other), ds.MemoryDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := h.finder(filepath.Join(t.TempDir(), "no_memory_here"), other).Folder(context.Background(), "WS")
	if !errors.Is(err, ds.ErrNoMemory) {
		t.Fatalf("error = %v, want ErrNoMemory", err)
	}
}

func TestClaudeFoldersMissingFoldersAreErrNoMemoryWithContext(t *testing.T) {
	h := newClaudeHome(t)
	noRoot := filepath.Join(t.TempDir(), "unknown_root")
	_, err := h.finder(noRoot).Folder(context.Background(), "WS")
	if !errors.Is(err, ds.ErrNoMemory) || !strings.Contains(err.Error(), "unknown_root") || !strings.Contains(err.Error(), `"WS"`) {
		t.Fatalf("no memory folder: error = %v, want ErrNoMemory that names the workspace and the root", err)
	}
	bare := ClaudeFolders{Roots: rootsFake{roots: []string{h.root}}, Home: t.TempDir()}
	if _, err := bare.Folder(context.Background(), "WS"); !errors.Is(err, ds.ErrNoMemory) || !strings.Contains(err.Error(), "projects folder") {
		t.Fatalf("no projects folder: error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(h.projects, "a-file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fileRoot := filepath.Join(t.TempDir(), "file_root")
	if err := os.MkdirAll(filepath.Join(h.projects, ds.ProjectSlug(fileRoot)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.projects, ds.ProjectSlug(fileRoot), ds.MemoryDirName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.finder(fileRoot).Folder(context.Background(), "WS"); !errors.Is(err, ds.ErrNoMemory) || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("memory is a file: error = %v", err)
	}
}

func TestClaudeFoldersBadInputAndRootErrors(t *testing.T) {
	h := newClaudeHome(t)
	ctx := context.Background()
	if _, err := (ClaudeFolders{Home: h.home}).Folder(ctx, "WS"); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("no roots provider: error = %v", err)
	}
	if _, err := (ClaudeFolders{Roots: rootsFake{}}).Folder(ctx, "WS"); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("no home: error = %v", err)
	}
	if _, err := h.finder(h.root).Folder(ctx, "  "); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("empty workspace id: error = %v", err)
	}
	cause := errors.New("registry down")
	if _, err := (ClaudeFolders{Roots: rootsFake{err: cause}, Home: h.home}).Folder(ctx, "WS"); !errors.Is(err, cause) || !strings.Contains(err.Error(), `"WS"`) {
		t.Fatalf("roots error = %v, want the cause with the workspace", err)
	}
	for name, roots := range map[string][]string{"no root": nil, "empty root": {""}} {
		if _, err := h.finder(roots...).Folder(ctx, "WS"); !errors.Is(err, ds.ErrNoMemory) {
			t.Errorf("%s: error = %v, want ErrNoMemory", name, err)
		}
	}
}

func TestClaudeFoldersRefusesALinkThatLeavesTheProjectsFolder(t *testing.T) {
	outside := t.TempDir()
	t.Run("the memory folder is a link", func(t *testing.T) {
		h := newClaudeHome(t)
		if err := os.Remove(h.memDir); err != nil {
			t.Fatal(err)
		}
		link(t, outside, h.memDir)
		if _, err := h.finder(h.root).Folder(context.Background(), "WS"); !errors.Is(err, ds.ErrOutsideProjects) || !strings.Contains(err.Error(), "outside") {
			t.Fatalf("error = %v, want ErrOutsideProjects", err)
		}
	})
	t.Run("the folder of the project is a link", func(t *testing.T) {
		h := newClaudeHome(t)
		other := t.TempDir()
		if err := os.MkdirAll(filepath.Join(other, ds.MemoryDirName), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(h.slugDir); err != nil {
			t.Fatal(err)
		}
		link(t, other, h.slugDir)
		if _, err := h.finder(h.root).Folder(context.Background(), "WS"); !errors.Is(err, ds.ErrOutsideProjects) {
			t.Fatalf("error = %v, want ErrOutsideProjects", err)
		}
	})
	t.Run("the index is a link", func(t *testing.T) {
		h := newClaudeHome(t)
		target := filepath.Join(outside, "secret.md")
		if err := os.WriteFile(target, []byte("outside"), 0o600); err != nil {
			t.Fatal(err)
		}
		link(t, target, filepath.Join(h.memDir, ds.IndexFile))
		if _, err := h.finder(h.root).Folder(context.Background(), "WS"); !errors.Is(err, ds.ErrOutsideProjects) {
			t.Fatalf("error = %v, want ErrOutsideProjects", err)
		}
	})
	t.Run("the archive folder is a link", func(t *testing.T) {
		h := newClaudeHome(t)
		link(t, outside, filepath.Join(h.slugDir, ds.ArchiveDirName))
		if _, err := h.finder(h.root).Folder(context.Background(), "WS"); !errors.Is(err, ds.ErrOutsideProjects) {
			t.Fatalf("error = %v, want ErrOutsideProjects", err)
		}
	})
}

func TestClaudeFoldersAllowsALinkThatStaysInsideTheFolders(t *testing.T) {
	h := newClaudeHome(t)
	inner := filepath.Join(h.memDir, "real-index.md")
	if err := os.WriteFile(inner, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link(t, inner, filepath.Join(h.memDir, ds.IndexFile))
	if _, err := h.finder(h.root).Folder(context.Background(), "WS"); err != nil {
		t.Fatalf("a link inside the memory folder must pass: %v", err)
	}
}

func TestDirSourceRefusesATopicFileThatIsALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(target, []byte("---\nname: x\ndescription: y\nmetadata:\n  type: user\n---\nbody\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link(t, target, filepath.Join(dir, "user-x.md"))
	if _, err := (DirSource{Dir: dir}).Entries(context.Background()); !errors.Is(err, ds.ErrOutsideProjects) || !strings.Contains(err.Error(), "user-x.md") {
		t.Fatalf("error = %v, want ErrOutsideProjects that names the file", err)
	}
}

func TestClaudeFoldersGivesAdaptersThatWork(t *testing.T) {
	h := newClaudeHome(t)
	topic := "---\nname: feedback-a\ndescription: a description\nmetadata:\n  type: feedback\n---\n\nThe body.\n"
	if err := os.WriteFile(filepath.Join(h.memDir, "feedback-a.md"), []byte(topic), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.memDir, ds.IndexFile), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := h.finder(h.root).Folder(context.Background(), "WS")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := f.Source.Entries(context.Background())
	snap, ierr := f.Index.Index(context.Background())
	if err != nil || ierr != nil || len(entries) != 1 || snap.Text != "old" {
		t.Fatalf("entries %d (%v), index %q (%v)", len(entries), err, snap.Text, ierr)
	}
	rec, err := f.Sink.Replace(context.Background(), "new", snap.SHA256)
	if err != nil || !strings.HasPrefix(rec.BackupPath, filepath.Join(resolved(t, h.slugDir), ds.ArchiveDirName)) {
		t.Fatalf("receipt = %+v, error = %v: want a backup in the archive folder next to the memory folder", rec, err)
	}
}
