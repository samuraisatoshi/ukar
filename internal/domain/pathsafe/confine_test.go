package pathsafe

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestConfineToGroup(t *testing.T) {
	// Two group roots (primary + sibling component) and one outsider.
	rootA := filepath.Clean("/tmp/fsgrp/orch")
	rootB := filepath.Clean("/tmp/fsgrp/comp")
	roots := []string{rootA, rootB}

	tests := []struct {
		name    string
		roots   []string
		path    string
		want    string
		wantErr error
	}{
		{"relative anchors to primary root", roots, "sub/file.go", filepath.Join(rootA, "sub/file.go"), nil},
		{"relative dot-segment stays inside", roots, "a/../b.go", filepath.Join(rootA, "b.go"), nil},
		{"relative traversal escapes primary", roots, "../evil.txt", "", ErrOutsideGroup},
		{"absolute inside primary root", roots, filepath.Join(rootA, "x/y.go"), filepath.Join(rootA, "x/y.go"), nil},
		{"absolute inside sibling root", roots, filepath.Join(rootB, "z.go"), filepath.Join(rootB, "z.go"), nil},
		{"absolute outside every root", roots, "/etc/passwd", "", ErrOutsideGroup},
		{"absolute with traversal escaping", roots, filepath.Join(rootA, "../../etc/passwd"), "", ErrOutsideGroup},
		{"root itself is allowed", roots, rootA, rootA, nil},
		{"non-canonical root still matches", []string{"/tmp/fsgrp/orch/"}, "f.go", filepath.Clean("/tmp/fsgrp/orch/f.go"), nil},
		{"single root (compat with confineToRoot)", []string{rootA}, "only.go", filepath.Join(rootA, "only.go"), nil},
		{"single root rejects sibling absolute", []string{rootA}, filepath.Join(rootB, "z.go"), "", ErrOutsideGroup},
		{"empty path", roots, "", "", ErrEmptyPath},
		{"no roots", []string{"", "  "}, "f.go", "", ErrNoRoots},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ConfineToGroup(tt.roots, tt.path)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("want error %v, got %v (path=%q)", tt.wantErr, err, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("ConfineToGroup(%v, %q) = %q, want %q", tt.roots, tt.path, got, tt.want)
			}
		})
	}
}

// TestConfineToGroup_textualPrefixSibling is the security-critical case that a
// naive strings.HasPrefix(abs, root) check gets WRONG: a root /tmp/a must NOT
// grant access to the sibling directory /tmp/ab (which shares the textual prefix
// "/tmp/a"). filepath.Rel must reject it.
func TestConfineToGroup_textualPrefixSibling(t *testing.T) {
	roots := []string{"/tmp/a"}

	// /tmp/ab is NOT inside /tmp/a even though "/tmp/ab" has prefix "/tmp/a".
	if got, err := ConfineToGroup(roots, "/tmp/ab/secret"); err == nil {
		t.Errorf("textual-prefix sibling must be rejected, got %q", got)
	}
	// The exact sibling directory itself.
	if _, err := ConfineToGroup(roots, "/tmp/ab"); err == nil {
		t.Error("sibling dir /tmp/ab must be rejected against root /tmp/a")
	}
	// Sanity: a real child of /tmp/a is still accepted.
	if got, err := ConfineToGroup(roots, "/tmp/a/real.go"); err != nil || got != "/tmp/a/real.go" {
		t.Errorf("real child must be accepted, got %q err=%v", got, err)
	}
}

// TestConfineToGroup_siblingViaRelative proves a relative path that resolves
// into a sibling group root is still accepted (the boundary is the group, not a
// single root) — while one that leaves the group is rejected.
func TestConfineToGroup_siblingViaRelative(t *testing.T) {
	roots := []string{"/tmp/fsgrp/orch", "/tmp/fsgrp/comp"}

	got, err := ConfineToGroup(roots, "../comp/shared.go")
	if err != nil {
		t.Fatalf("relative into sibling root must be allowed: %v", err)
	}
	if got != filepath.Clean("/tmp/fsgrp/comp/shared.go") {
		t.Errorf("got %q", got)
	}

	if _, err := ConfineToGroup(roots, "../../outside.go"); !errors.Is(err, ErrOutsideGroup) {
		t.Errorf("relative leaving the group must be rejected, got %v", err)
	}
}
