package portability

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	// BundleMagic identifies UKAR workspace portability bundles.
	BundleMagic = "ukar.bundle.v1"
	// BundleVersion is the manifest format revision.
	BundleVersion = 1
	// DefaultVaultRel is used when a workspace has no custom vault_rel.
	DefaultVaultRel = "obsidian-vault"
)

// CompressionProfile selects a Tipiti built-in compression profile.
type CompressionProfile string

const (
	ProfileFast      CompressionProfile = "fast"
	ProfileBalanced  CompressionProfile = "balanced"
	ProfileMaxStream CompressionProfile = "max-stream"
	ProfileArchival  CompressionProfile = "archival"
)

// ParseCompressionProfile normalizes and validates a profile name (empty defaults to balanced).
func ParseCompressionProfile(raw string) (CompressionProfile, error) {
	p := CompressionProfile(strings.ToLower(strings.TrimSpace(raw)))
	if p == "" {
		return ProfileBalanced, nil
	}
	switch p {
	case ProfileFast, ProfileBalanced, ProfileMaxStream, ProfileArchival:
		return p, nil
	default:
		return "", fmt.Errorf("%w: %q (use fast, balanced, max-stream, or archival)", ErrInvalidProfile, raw)
	}
}

// ConflictPolicy controls workspace_id collision handling during import.
type ConflictPolicy string

const (
	ConflictFail   ConflictPolicy = "fail"
	ConflictRename ConflictPolicy = "rename"
)

// ParseConflictPolicy validates a conflict policy (empty defaults to fail).
func ParseConflictPolicy(raw string) (ConflictPolicy, error) {
	p := ConflictPolicy(strings.ToLower(strings.TrimSpace(raw)))
	if p == "" {
		return ConflictFail, nil
	}
	switch p {
	case ConflictFail, ConflictRename:
		return p, nil
	default:
		return "", fmt.Errorf("%w: invalid conflict policy %q (use fail or rename)", ErrInvalidBundle, raw)
	}
}

var workspaceIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// ValidateWorkspaceID checks the canonical workspace ID format.
func ValidateWorkspaceID(id string) error {
	if !workspaceIDPattern.MatchString(id) {
		return fmt.Errorf("%w: invalid workspace id %q", ErrInvalidBundle, id)
	}
	return nil
}

// TableEntry describes one exported NDJSON table file in the bundle.
type TableEntry struct {
	Name     string `json:"name"`
	RelPath  string `json:"rel_path"`
	RowCount int64  `json:"row_count"`
	Bytes    int64  `json:"bytes"`
	SHA256   string `json:"sha256"`
	Catalog  bool   `json:"catalog,omitempty"`
}

// VaultFileEntry describes one exported vault file in the bundle.
type VaultFileEntry struct {
	RelPath string `json:"rel_path"`
	Bytes   int64  `json:"bytes"`
	SHA256  string `json:"sha256"`
	Mode    uint32 `json:"mode"`
}

// BundleManifest is the self-describing metadata stored at manifest.json.
type BundleManifest struct {
	Magic             string           `json:"magic"`
	BundleVersion     int              `json:"bundle_version"`
	SchemaVersion     int64            `json:"schema_version"`
	UkarVersion       string           `json:"ukar_version,omitempty"`
	ExportedAt        time.Time        `json:"exported_at"`
	SourceWorkspaceID string           `json:"source_workspace_id"`
	SourceName        string           `json:"source_name,omitempty"`
	SourceDirectory   string           `json:"source_directory,omitempty"`
	SourceGitRoot     string           `json:"source_git_root,omitempty"`
	SourceVaultRel    string           `json:"source_vault_rel,omitempty"`
	SourceHost        string           `json:"source_host,omitempty"`
	SourceOS          string           `json:"source_os,omitempty"`
	IncludeSecrets    bool             `json:"include_secrets"`
	IncludeEmbeddings bool             `json:"include_embeddings"`
	Tables            []TableEntry     `json:"tables"`
	VaultFiles        []VaultFileEntry `json:"vault_files"`
}

// Validate checks magic, version, paths, and required manifest fields.
func (m BundleManifest) Validate() error {
	if m.Magic != BundleMagic {
		return fmt.Errorf("%w: unexpected magic %q (want %q)", ErrInvalidBundle, m.Magic, BundleMagic)
	}
	if m.BundleVersion != BundleVersion {
		return fmt.Errorf("%w: unsupported bundle version %d (want %d)", ErrInvalidBundle, m.BundleVersion, BundleVersion)
	}
	if m.SchemaVersion < 0 {
		return fmt.Errorf("%w: negative schema version %d", ErrInvalidBundle, m.SchemaVersion)
	}
	if err := ValidateWorkspaceID(m.SourceWorkspaceID); err != nil {
		return err
	}
	if m.SourceVaultRel != "" {
		if err := ValidateRelativePath(m.SourceVaultRel); err != nil {
			return fmt.Errorf("source_vault_rel: %w", err)
		}
	}
	for _, t := range m.Tables {
		if strings.TrimSpace(t.Name) == "" {
			return fmt.Errorf("%w: table entry has empty name", ErrInvalidBundle)
		}
		if err := ValidateRelativePath(t.RelPath); err != nil {
			return fmt.Errorf("table %s: %w", t.Name, err)
		}
		if len(t.SHA256) != 64 {
			return fmt.Errorf("%w: table %s has invalid sha256", ErrInvalidBundle, t.Name)
		}
	}
	for _, f := range m.VaultFiles {
		if err := ValidateRelativePath(f.RelPath); err != nil {
			return fmt.Errorf("vault file: %w", err)
		}
		if len(f.SHA256) != 64 {
			return fmt.Errorf("%w: vault file %s has invalid sha256", ErrInvalidBundle, f.RelPath)
		}
	}
	return nil
}

