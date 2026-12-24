// Package artifact stores big payloads once and serves them as ref:art:<id> references.
// Policy (TTL, quota, access, janitor, index) lives here; persistence is the BlobStore port.
package artifact

import (
	"errors"
	"time"
)

// ErrBlobNotFound is returned by a BlobStore when the payload text is absent.
var ErrBlobNotFound = errors.New("artifact: blob not found")

// Meta describes one stored payload.
type Meta struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	WorkspaceID string    `json:"workspace_id"`
	SessionID   string    `json:"session_id"`
	Created     time.Time `json:"created"`
	Seq         int64     `json:"seq"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
}

// Orphan is a payload or temp file with no metadata (left by a crash).
type Orphan struct {
	Name     string
	Size     int64
	Modified time.Time
}

// BlobStore persists payload text and metadata by id; it holds no policy.
// List skips (and quarantines) unreadable metadata instead of failing.
type BlobStore interface {
	Write(meta Meta, text string) error
	ReadText(id string) (string, error)
	List() ([]Meta, error)
	Delete(id string) error
	Quarantine(id, reason string) error
	Orphans() ([]Orphan, error)
	DeleteOrphan(name string) error
}
