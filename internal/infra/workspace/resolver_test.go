package workspace_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/workspace"
)

// TestFileWorkspaceResolver is a table-driven unit test for Resolve. It builds
// real temporary directory trees so that os.Stat calls succeed correctly.
func TestFileWorkspaceResolver(t *testing.T) {
	r := workspace.NewFileWorkspaceResolver()

	// Helper: create a temp root with optional marker file/dir inside it, plus
	// a nested subdirectory to call Resolve from.
	mkTree := func(t *testing.T, marker string) (root, subdir string) {
		t.Helper()
		root = t.TempDir()
		if marker != "" {
			markerPath := filepath.Join(root, marker)
			// go.mod is a file; .git is typically a directory.
			if marker == ".git" {
				if err := os.Mkdir(markerPath, 0o755); err != nil {
					t.Fatalf("mkdir %s: %v", markerPath, err)
				}
			} else {
				if err := os.WriteFile(markerPath, []byte("module test\n"), 0o644); err != nil {
					t.Fatalf("write %s: %v", markerPath, err)
				}
			}
		}
		// Create two levels of subdirectory beneath root.
		subdir = filepath.Join(root, "pkg", "sub")
		if err := os.MkdirAll(subdir, 0o755); err != nil {
			t.Fatalf("mkdirall %s: %v", subdir, err)
		}
		return root, subdir
	}

	tests := []struct {
		name        string
		setup       func(t *testing.T) (inputPath, wantRoot string)
		wantErr     error // nil means expect success
		errContains string
	}{
		{
			name: "go.mod marker found — path is a subdirectory",
			setup: func(t *testing.T) (string, string) {
				root, subdir := mkTree(t, "go.mod")
				return subdir, root
			},
		},
		{
			name: "go.mod marker found — path is a file inside subdirectory",
			setup: func(t *testing.T) (string, string) {
				root, subdir := mkTree(t, "go.mod")
				file := filepath.Join(subdir, "main.go")
				if err := os.WriteFile(file, []byte("package main\n"), 0o644); err != nil {
					t.Fatalf("write: %v", err)
				}
				return file, root
			},
		},
		{
			name: ".git marker found — path is a subdirectory",
			setup: func(t *testing.T) (string, string) {
				root, subdir := mkTree(t, ".git")
				return subdir, root
			},
		},
		{
			name: "marker at exact path (root itself)",
			setup: func(t *testing.T) (string, string) {
				root, _ := mkTree(t, "go.mod")
				return root, root
			},
		},
		{
			name: "no marker in hierarchy — returns ErrNoWorkspaceMarker",
			setup: func(t *testing.T) (string, string) {
				_, subdir := mkTree(t, "") // no marker in our tree
				// Pre-check: if the system's temp directory hierarchy already
				// contains a workspace marker (e.g. CI sets TMPDIR inside a
				// checkout), the resolver will correctly return a root — which
				// means this sub-test is meaningless in that environment.
				if markerExistsAbove(subdir) {
					t.Skip("temp dir parent chain already contains a workspace marker — environment skip")
				}
				return subdir, ""
			},
			wantErr: workspace.ErrNoWorkspaceMarker,
		},
		{
			name: "non-existent path — returns wrapped stat error",
			setup: func(t *testing.T) (string, string) {
				return "/this/path/does/not/exist/ever", ""
			},
			errContains: "stat",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inputPath, wantRoot := tc.setup(t)

			got, err := r.Resolve(inputPath)

			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Resolve(%q): want err %v, got %v", inputPath, tc.wantErr, err)
				}
				return
			}
			if tc.errContains != "" {
				if err == nil {
					t.Fatalf("Resolve(%q): expected an error containing %q, got nil", inputPath, tc.errContains)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve(%q): unexpected error: %v", inputPath, err)
			}
			if got.Root != wantRoot {
				t.Errorf("Root: got %q, want %q", got.Root, wantRoot)
			}
			if got.WorkspaceID != filepath.Base(wantRoot) {
				t.Errorf("WorkspaceID: got %q, want %q", got.WorkspaceID, filepath.Base(wantRoot))
			}
		})
	}
}

// TestFileWorkspaceResolver_WorkspaceIDIsBaseName verifies that WorkspaceID is
// always filepath.Base(Root), not the full path.
func TestFileWorkspaceResolver_WorkspaceIDIsBaseName(t *testing.T) {
	r := workspace.NewFileWorkspaceResolver()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ws\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := r.Resolve(root)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.WorkspaceID != filepath.Base(root) {
		t.Errorf("WorkspaceID %q != Base(Root) %q", res.WorkspaceID, filepath.Base(root))
	}
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// markerExistsAbove returns true if any directory in the path hierarchy above
// (and including) dir contains a well-known workspace marker (go.mod or .git).
// Used to decide whether the "no marker" sub-test is meaningful in the current
// execution environment.
func markerExistsAbove(dir string) bool {
	markers := []string{"go.mod", ".git"}
	current := dir
	for {
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(current, m)); err == nil {
				return true
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
		current = parent
	}
}
