// Package handoff provides the filesystem implementation of domain/handoff.Repository.
package handoff

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/handoff"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
)

// latestDirName is the subdirectory holding the durable last-handoff pointers,
// one JSON file per workspace. It is skipped by the directory scans (which only
// read regular *.json files at the base level), so it never masquerades as a
// handoff document.
const latestDirName = "_latest"

// latestPointer is the durable per-workspace "last handoff" record. It lets
// LatestByWorkspace resolve the most recent handoff in O(1) without scanning
// and reading every document. The directory scan remains as a fallback.
type latestPointer struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	CreatedAt time.Time `json:"created_at"`
}

// FilesystemRepository implements handoff.Repository using the local filesystem.
// Each HandoffDocument is stored as a JSON file under BasePath.
type FilesystemRepository struct {
	basePath string
}

// NewFilesystemRepository constructs the repository.
// basePath must be non-empty — fail-fast: HANDOFF_BASE_PATH is required.
func NewFilesystemRepository(basePath string) (*FilesystemRepository, error) {
	if basePath == "" {
		return nil, fmt.Errorf("HANDOFF_BASE_PATH must be set")
	}
	abs, err := filepath.Abs(basePath)
	if err != nil {
		return nil, fmt.Errorf("handoff: invalid base path: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("handoff: create base dir: %w", err)
	}
	return &FilesystemRepository{basePath: abs}, nil
}

// compile-time assertion
var _ handoff.Repository = (*FilesystemRepository)(nil)

// Save persists doc as <basePath>/<id>.json and, when the document carries a
// workspace, updates that workspace's durable last-handoff pointer. Pointer
// failures are fatal (fail-fast): they signal a filesystem anomaly and must not
// be silently swallowed. Reads still tolerate a missing pointer via scan fallback.
func (r *FilesystemRepository) Save(doc handoff.HandoffDocument) error {
	p, err := r.safePath(doc.ID + ".json")
	if err != nil {
		return err
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("handoff: marshal: %w", err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return fmt.Errorf("handoff: write %q: %w", doc.ID, err)
	}
	if strings.TrimSpace(doc.WorkspaceID) != "" {
		if err := r.writeLatestPointer(doc, p); err != nil {
			return err
		}
	}
	return nil
}

// writeLatestPointer atomically records doc as the latest handoff for its
// workspace at <basePath>/_latest/<sanitize(workspace_id)>.json.
func (r *FilesystemRepository) writeLatestPointer(doc handoff.HandoffDocument, docPath string) error {
	dir := filepath.Join(r.basePath, latestDirName)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("handoff: create latest dir: %w", err)
	}
	ptr := latestPointer{ID: doc.ID, Path: docPath, CreatedAt: doc.CreatedAt}
	data, err := json.Marshal(ptr)
	if err != nil {
		return fmt.Errorf("handoff: marshal pointer: %w", err)
	}
	name := handoff.SanitizeID(doc.WorkspaceID) + ".json"
	final := filepath.Join(dir, filepath.Base(name))
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("handoff: write pointer: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		return fmt.Errorf("handoff: commit pointer: %w", err)
	}
	return nil
}

// FindByID reads <basePath>/<id>.json.
func (r *FilesystemRepository) FindByID(id string) (handoff.HandoffDocument, error) {
	p, err := r.safePath(id + ".json")
	if err != nil {
		return handoff.HandoffDocument{}, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return handoff.HandoffDocument{}, fmt.Errorf("handoff: read %q: %w", id, err)
	}
	var doc handoff.HandoffDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return handoff.HandoffDocument{}, fmt.Errorf("handoff: unmarshal %q: %w", id, err)
	}
	return doc, nil
}

// List returns all documents whose session_id matches, ordered by creation time (oldest first).
func (r *FilesystemRepository) List(sessionID string) ([]handoff.HandoffDocument, error) {
	entries, err := os.ReadDir(r.basePath)
	if err != nil {
		return nil, fmt.Errorf("handoff: list: %w", err)
	}
	var docs []handoff.HandoffDocument
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(r.basePath, e.Name()))
		if err != nil {
			continue
		}
		var doc handoff.HandoffDocument
		if err := json.Unmarshal(data, &doc); err != nil {
			continue
		}
		if sessionID == "" || doc.SessionID == sessionID {
			docs = append(docs, doc)
		}
	}
	// sort ascending by CreatedAt
	sortByCreatedAt(docs)
	return docs, nil
}

// safePath resolves name to a safe absolute path inside basePath. It keeps the
// flat namespace (filepath.Base strips any directory component) and confines the
// result via the unified pathsafe.ConfineToGroup (CD-FSGRP-A4, single-base
// defense-in-depth), replacing the ad-hoc ".." reject.
func (r *FilesystemRepository) safePath(name string) (string, error) {
	abs, err := fsconfine.Resolve([]string{r.basePath}, filepath.Base(name))
	if err != nil {
		return "", fmt.Errorf("handoff: %w", err)
	}
	return abs, nil
}

// LatestByWorkspace returns the most recent HandoffDocument matching workspaceID.
// It resolves the durable pointer first (O(1)); when the pointer is absent or
// stale it falls back to a full directory scan. Returns handoff.ErrNotFound when
// no document matches under either path.
func (r *FilesystemRepository) LatestByWorkspace(workspaceID string) (handoff.HandoffDocument, error) {
	if doc, ok := r.latestByPointer(workspaceID); ok {
		return doc, nil
	}
	return r.latestByScan(workspaceID)
}

// latestByPointer reads <basePath>/_latest/<sanitize(workspaceID)>.json and loads
// the referenced document. It returns ok=false (never an error) when the pointer
// is missing, corrupt, or references a document that no longer exists, so callers
// transparently fall back to the scan.
func (r *FilesystemRepository) latestByPointer(workspaceID string) (handoff.HandoffDocument, bool) {
	name := handoff.SanitizeID(workspaceID) + ".json"
	p := filepath.Join(r.basePath, latestDirName, filepath.Base(name))
	data, err := os.ReadFile(p)
	if err != nil {
		return handoff.HandoffDocument{}, false
	}
	var ptr latestPointer
	if err := json.Unmarshal(data, &ptr); err != nil || ptr.ID == "" {
		return handoff.HandoffDocument{}, false
	}
	doc, err := r.FindByID(ptr.ID)
	if err != nil || doc.WorkspaceID != workspaceID {
		return handoff.HandoffDocument{}, false
	}
	return doc, true
}

// latestByScan reads every base-level document and returns the most recent one
// matching workspaceID. Returns handoff.ErrNotFound when none matches.
func (r *FilesystemRepository) latestByScan(workspaceID string) (handoff.HandoffDocument, error) {
	entries, err := os.ReadDir(r.basePath)
	if err != nil {
		return handoff.HandoffDocument{}, fmt.Errorf("handoff: list: %w", err)
	}
	var latest handoff.HandoffDocument
	found := false
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(r.basePath, e.Name()))
		if err != nil {
			continue
		}
		var doc handoff.HandoffDocument
		if err := json.Unmarshal(data, &doc); err != nil {
			continue
		}
		if doc.WorkspaceID != workspaceID {
			continue
		}
		if !found || doc.CreatedAt.After(latest.CreatedAt) {
			latest = doc
			found = true
		}
	}
	if !found {
		return handoff.HandoffDocument{}, handoff.ErrNotFound
	}
	return latest, nil
}

// sortByCreatedAt sorts docs in-place ascending by CreatedAt.
func sortByCreatedAt(docs []handoff.HandoffDocument) {
	for i := 1; i < len(docs); i++ {
		for j := i; j > 0; j-- {
			a := docs[j-1].CreatedAt
			b := docs[j].CreatedAt
			if b.Before(a) {
				docs[j-1], docs[j] = docs[j], docs[j-1]
			} else {
				break
			}
		}
	}
}
