package vaulthttp

import (
	"net/http/httptest"
	"testing"
)

// TestGradle_safeFilePath_groupRoots proves CD-FSGRP-A3 and, crucially, the
// EP-122 gradle-traversal regression: gradle paths are now confined to the
// caller's group roots (or GRADLE_BASE_PATH), instead of being returned
// unconfined. Reuses fakeGroupRoots from filemanager_group_test.go.
func TestGradle_safeFilePath_groupRoots(t *testing.T) {
	h := NewGradleHandlers("/tmp/gradlebase").
		WithGroupRoots(fakeGroupRoots{roots: []string{"/tmp/grp/orch", "/tmp/grp/comp"}})

	req := httptest.NewRequest("POST", "/tools/gradle.get", nil)
	req.Header.Set("X-Ukar-Workspace", "COMP1")

	if fp, ok := h.safeFilePath(req, httptest.NewRecorder(), "/tmp/grp/comp/build.gradle"); !ok || fp != "/tmp/grp/comp/build.gradle" {
		t.Errorf("gradle path in sibling group root must be accepted, got ok=%v fp=%q", ok, fp)
	}
	// EP-122 regression: an absolute path outside the group used to be allowed
	// (safeFilePath returned it unconfined) — it must now be rejected.
	if _, ok := h.safeFilePath(req, httptest.NewRecorder(), "/etc/cron.d/evil"); ok {
		t.Error("EP-122: absolute path outside the group must be rejected")
	}
	if _, ok := h.safeFilePath(req, httptest.NewRecorder(), "../../etc/passwd"); ok {
		t.Error("traversal must be rejected")
	}

	// No workspace header → confine to GRADLE_BASE_PATH only.
	bare := httptest.NewRequest("POST", "/tools/gradle.get", nil)
	if _, ok := h.safeFilePath(bare, httptest.NewRecorder(), "/etc/passwd"); ok {
		t.Error("without header, an out-of-base absolute path must be rejected")
	}
	if fp, ok := h.safeFilePath(bare, httptest.NewRecorder(), "sub/build.gradle"); !ok || fp != "/tmp/gradlebase/sub/build.gradle" {
		t.Errorf("relative under GRADLE_BASE_PATH must be accepted, got ok=%v fp=%q", ok, fp)
	}
}
