package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeWorkspaceRelPath(t *testing.T) {
	cases := []struct {
		name string
		root string
		file string
		want string
	}{
		{
			name: "macOS absolute inside workspace",
			root: "/Users/alice/repo",
			file: "/Users/alice/repo/internal/domain/x.go",
			want: "internal/domain/x.go",
		},
		{
			name: "Linux absolute inside workspace",
			root: "/home/bob/repo",
			file: "/home/bob/repo/pkg/foo/bar.go",
			want: "pkg/foo/bar.go",
		},
		{
			name: "Windows backslash with drive case mismatch",
			root: `c:/Users/dev/repo`,
			file: `C:\Users\dev\repo\cmd\app\main.go`,
			want: "cmd/app/main.go",
		},
		{
			name: "Windows root with backslashes",
			root: `C:\Users\dev\repo\`,
			file: `C:\Users\dev\repo\internal\app\svc.go`,
			want: "internal/app/svc.go",
		},
		{
			name: "UNC path outside root rejected",
			root: "/Users/alice/repo",
			file: `\\server\share\repo\a.go`,
			want: "",
		},
		{
			name: "UNC path inside matching UNC root",
			root: `\\server\share\repo`,
			file: `\\server\share\repo\internal\x.go`,
			want: "internal/x.go",
		},
		{
			name: "outside workspace absolute path rejected",
			root: "/Users/alice/repo",
			file: "/Users/alice/other/secret.go",
			want: "",
		},
		{
			name: "sibling prefix collision rejected",
			root: "/Users/alice/repo",
			file: "/Users/alice/repo-copy/internal/x.go",
			want: "",
		},
		{
			name: "parent traversal rejected",
			root: "/Users/alice/repo",
			file: "../outside.go",
			want: "",
		},
		{
			name: "workspace root itself rejected",
			root: "/Users/alice/repo",
			file: "/Users/alice/repo",
			want: "",
		},
		{
			name: "already relative path preserved",
			root: "/Users/alice/repo",
			file: "./internal/app/x.go",
			want: "internal/app/x.go",
		},
		{
			name: "empty root rejects absolute path",
			root: "",
			file: "/Users/alice/repo/internal/x.go",
			want: "",
		},
		{
			name: "empty root preserves relative path",
			root: "",
			file: "internal/domain/x.go",
			want: "internal/domain/x.go",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeWorkspaceRelPath(tc.root, tc.file); got != tc.want {
				t.Errorf("normalizeWorkspaceRelPath(%q, %q) = %q, want %q", tc.root, tc.file, got, tc.want)
			}
		})
	}
}

func TestNormalizeWorkspaceRelPathAny_SymlinkRoot(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	linkDir := filepath.Join(base, "link")
	if err := os.MkdirAll(filepath.Join(realDir, "internal", "onto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	resolved, err := filepath.EvalSymlinks(linkDir)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(realDir, "internal", "onto", "svc.go")
	got := normalizeWorkspaceRelPathAny([]string{linkDir, resolved}, target)
	if got != "internal/onto/svc.go" {
		t.Fatalf("got %q, want %q", got, "internal/onto/svc.go")
	}
}

func TestDeriveModuleKey_RejectsUnsafePaths(t *testing.T) {
	unsafe := []string{
		"/Users/alice/repo/internal/domain/x.go",
		"/home/bob/pkg/a.go",
		`C:\Users\dev\cmd\app\main.go`,
		"//server/share/pkg/a.go",
		"../escape/a.go",
		"..",
		".",
		"",
	}
	for _, in := range unsafe {
		if got := deriveModuleKey(in); got != "" {
			t.Errorf("deriveModuleKey(%q) = %q, want empty", in, got)
		}
	}
}
