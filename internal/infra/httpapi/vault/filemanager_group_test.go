package vaulthttp

import (
	"context"
	"net/http/httptest"
	"testing"
)

// fakeGroupRoots is a scripted GroupRootsResolver: it returns a fixed root set
// (primary first) regardless of workspace id.
type fakeGroupRoots struct{ roots []string }

func (f fakeGroupRoots) RootsForWorkspace(context.Context, string) ([]string, error) {
	return f.roots, nil
}

// TestFileManager_safeFMFor_groupRoots proves CD-FSGRP-A1: with a group resolver
// wired and an X-Ukar-Workspace header, an absolute path inside a SIBLING group
// root is accepted, one outside every root is rejected, a relative path anchors
// to the primary (request) root, and without the header the group roots do not
// apply (fallback to FILE_BASE_PATH).
func TestFileManager_safeFMFor_groupRoots(t *testing.T) {
	t.Setenv("FILE_BASE_PATH", "/tmp/fbp")
	h := NewFileManagerReadHandlers(nil).
		WithGroupRoots(fakeGroupRoots{roots: []string{"/tmp/grp/orch", "/tmp/grp/comp"}})

	req := httptest.NewRequest("POST", "/tools/file.read", nil)
	req.Header.Set("X-Ukar-Workspace", "COMP1")

	if abs, ok := h.safeFMFor(req, "/tmp/grp/comp/shared.go"); !ok || abs != "/tmp/grp/comp/shared.go" {
		t.Errorf("absolute path in sibling group root must be accepted, got ok=%v abs=%q", ok, abs)
	}
	if _, ok := h.safeFMFor(req, "/etc/passwd"); ok {
		t.Error("absolute path outside every group root must be rejected")
	}
	if abs, ok := h.safeFMFor(req, "sub/f.go"); !ok || abs != "/tmp/grp/orch/sub/f.go" {
		t.Errorf("relative path must anchor to the primary root, got ok=%v abs=%q", ok, abs)
	}
	if _, ok := h.safeFMFor(req, "../evil"); ok {
		t.Error("relative traversal escaping the group must be rejected")
	}

	// No workspace header → group roots do not apply; only FILE_BASE_PATH.
	bare := httptest.NewRequest("POST", "/tools/file.read", nil)
	if _, ok := h.safeFMFor(bare, "/tmp/grp/comp/shared.go"); ok {
		t.Error("without X-Ukar-Workspace, sibling root must not be reachable")
	}
}

// TestFileManagerWrite_safeFMWFor_groupRoots mirrors the read-side check for the
// write handler.
func TestFileManagerWrite_safeFMWFor_groupRoots(t *testing.T) {
	t.Setenv("FILE_BASE_PATH", "/tmp/fbp")
	h := NewFileManagerWriteHandlers(nil).
		WithGroupRoots(fakeGroupRoots{roots: []string{"/tmp/grp/orch", "/tmp/grp/comp"}})

	req := httptest.NewRequest("POST", "/tools/file.create", nil)
	req.Header.Set("X-Ukar-Workspace", "COMP1")

	if abs, ok := h.safeFMWFor(req, "/tmp/grp/comp/new.go"); !ok || abs != "/tmp/grp/comp/new.go" {
		t.Errorf("write into sibling group root must be accepted, got ok=%v abs=%q", ok, abs)
	}
	if _, ok := h.safeFMWFor(req, "/var/tmp/outside.go"); ok {
		t.Error("write outside every group root must be rejected")
	}
}
