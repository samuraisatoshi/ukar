package handoff

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/handoff"
)

func mustRepo(t *testing.T) (*FilesystemRepository, string) {
	t.Helper()
	dir := t.TempDir()
	repo, err := NewFilesystemRepository(dir)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	return repo, dir
}

func doc(id, ws string, ts time.Time) handoff.HandoffDocument {
	return handoff.HandoffDocument{ID: id, SessionID: id, WorkspaceID: ws, Content: "c-" + id, CreatedAt: ts}
}

// AC1: Save writes the durable per-workspace pointer.
func TestSave_WritesLatestPointer(t *testing.T) {
	repo, dir := mustRepo(t)
	d := doc("WS_A--sess-1", "WS_A", time.Unix(1000, 0).UTC())
	if err := repo.Save(d); err != nil {
		t.Fatalf("save: %v", err)
	}
	ptrPath := filepath.Join(dir, latestDirName, handoff.SanitizeID("WS_A")+".json")
	raw, err := os.ReadFile(ptrPath)
	if err != nil {
		t.Fatalf("pointer not written: %v", err)
	}
	var ptr latestPointer
	if err := json.Unmarshal(raw, &ptr); err != nil {
		t.Fatalf("pointer unmarshal: %v", err)
	}
	if ptr.ID != d.ID {
		t.Fatalf("pointer id = %q, want %q", ptr.ID, d.ID)
	}
	if ptr.Path == "" || ptr.CreatedAt.IsZero() {
		t.Fatalf("pointer missing path/created_at: %+v", ptr)
	}
}

// Save without a workspace must not create a pointer.
func TestSave_NoWorkspace_NoPointer(t *testing.T) {
	repo, dir := mustRepo(t)
	if err := repo.Save(doc("sess-x", "", time.Unix(1, 0).UTC())); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, latestDirName)); !os.IsNotExist(err) {
		t.Fatalf("pointer dir should not exist, stat err = %v", err)
	}
}

// AC2: the pointer is consulted before the scan — a pointer aimed at an older
// document wins over a newer one still on disk.
func TestLatestByWorkspace_PointerFirst(t *testing.T) {
	repo, dir := mustRepo(t)
	older := doc("WS_A--older", "WS_A", time.Unix(1000, 0).UTC())
	newer := doc("WS_A--newer", "WS_A", time.Unix(2000, 0).UTC())
	if err := repo.Save(older); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(newer); err != nil {
		t.Fatal(err)
	}
	// Re-point the pointer at the OLDER doc; scan would pick newer.
	ptr := latestPointer{ID: older.ID, Path: filepath.Join(dir, older.ID+".json"), CreatedAt: older.CreatedAt}
	raw, _ := json.Marshal(ptr)
	if err := os.WriteFile(filepath.Join(dir, latestDirName, "WS_A.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := repo.LatestByWorkspace("WS_A")
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if got.ID != older.ID {
		t.Fatalf("pointer-first failed: got %q, want %q", got.ID, older.ID)
	}
}

// AC2: when the pointer is missing, resolution falls back to the directory scan.
func TestLatestByWorkspace_ScanFallback(t *testing.T) {
	repo, dir := mustRepo(t)
	older := doc("WS_A--older", "WS_A", time.Unix(1000, 0).UTC())
	newer := doc("WS_A--newer", "WS_A", time.Unix(2000, 0).UTC())
	for _, d := range []handoff.HandoffDocument{older, newer} {
		if err := repo.Save(d); err != nil {
			t.Fatal(err)
		}
	}
	// Remove the pointer entirely.
	if err := os.Remove(filepath.Join(dir, latestDirName, "WS_A.json")); err != nil {
		t.Fatal(err)
	}
	got, err := repo.LatestByWorkspace("WS_A")
	if err != nil {
		t.Fatalf("latest (fallback): %v", err)
	}
	if got.ID != newer.ID {
		t.Fatalf("scan fallback: got %q, want %q (newest)", got.ID, newer.ID)
	}
}

// A corrupt pointer must fall back to the scan rather than error out.
func TestLatestByWorkspace_CorruptPointerFallsBack(t *testing.T) {
	repo, dir := mustRepo(t)
	d := doc("WS_A--only", "WS_A", time.Unix(1000, 0).UTC())
	if err := repo.Save(d); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, latestDirName, "WS_A.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := repo.LatestByWorkspace("WS_A")
	if err != nil {
		t.Fatalf("latest (corrupt): %v", err)
	}
	if got.ID != d.ID {
		t.Fatalf("corrupt pointer fallback: got %q, want %q", got.ID, d.ID)
	}
}

func TestLatestByWorkspace_NotFound(t *testing.T) {
	repo, _ := mustRepo(t)
	if _, err := repo.LatestByWorkspace("WS_NONE"); err != handoff.ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
