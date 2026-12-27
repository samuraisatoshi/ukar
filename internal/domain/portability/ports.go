package portability

import (
	"context"
	"io"
	"time"
)

// CryptoCreateOpts configures optional Tipiti encryption during archive creation.
type CryptoCreateOpts struct {
	Recipient      string
	PassphraseFile string
}

// CryptoOpenOpts configures optional Tipiti decryption during verify or mount.
type CryptoOpenOpts struct {
	Identity       string
	PassphraseFile string
}

// CreateOpts configures Tipiti archive creation.
type CreateOpts struct {
	Profile CompressionProfile
	Crypto  CryptoCreateOpts
}

// CreateResult reports measured archive statistics after creation.
type CreateResult struct {
	ArchivePath     string  `json:"archive_path"`
	RawBytes        int64   `json:"raw_bytes"`
	CompressedBytes int64   `json:"compressed_bytes"`
	Ratio           float64 `json:"ratio"`
	SHA256          string  `json:"sha256"`
}

// MountOpts configures loopback NFSv3 mount parameters.
type MountOpts struct {
	Crypto     CryptoOpenOpts
	Timeout    time.Duration
	BufferSize string
}

// MountedArchive represents an active read-only Tipiti NFSv3 mount.
type MountedArchive interface {
	MountPoint() string
	Open(relPath string) (io.ReadCloser, error)
	Unmount(ctx context.Context) error
}

// ProbeResult reports Tipiti binary and loopback NFSv3 readiness.
type ProbeResult struct {
	Available   bool   `json:"available"`
	Version     string `json:"version,omitempty"`
	BinaryPath  string `json:"binary_path,omitempty"`
	MountTool   string `json:"mount_tool,omitempty"`
	NFSv3Ready  bool   `json:"nfsv3_ready"`
	InstallHint string `json:"install_hint,omitempty"`
}

// ArchivePort abstracts Tipiti container creation, verification, mounting, and probing.
type ArchivePort interface {
	Create(ctx context.Context, archivePath, stagingDir string, opts CreateOpts) (CreateResult, error)
	Verify(ctx context.Context, archivePath string, crypto CryptoOpenOpts) error
	Mount(ctx context.Context, archivePath string, opts MountOpts) (MountedArchive, error)
	Probe(ctx context.Context) ProbeResult
}

// WorkspaceMeta holds the minimal workspace metadata needed by portability services.
type WorkspaceMeta struct {
	ID        string
	Name      string
	Directory string
	GitRoot   string
	VaultRel  string
}

// WorkspaceLookupPort resolves workspace metadata without importing the workspace context.
type WorkspaceLookupPort interface {
	LookupWorkspace(ctx context.Context, id string) (WorkspaceMeta, error)
}

// ExportTablesRequest configures database table streaming for one workspace.
type ExportTablesRequest struct {
	WorkspaceID       string
	TablesDir         string
	IncludeSecrets    bool
	IncludeEmbeddings bool
}

// ExportTablesResult reports schema version and exported table entries.
type ExportTablesResult struct {
	SchemaVersion int64
	Tables        []TableEntry
	RawBytes      int64
}

// ExportStorePort exports all workspace-scoped tables to canonical NDJSON files.
type ExportStorePort interface {
	SchemaVersion(ctx context.Context) (int64, error)
	ExportWorkspaceTables(ctx context.Context, req ExportTablesRequest) (ExportTablesResult, error)
}

// ImportTxRequest configures an atomic workspace database import from a mounted archive.
type ImportTxRequest struct {
	MountPoint           string
	Archive              MountedArchive
	Manifest             BundleManifest
	EffectiveWorkspaceID string
	TargetDir            string
	TargetGitRoot        string
	ConflictPolicy       ConflictPolicy
	PreCommit            func(ctx context.Context) error
}

// ImportTxResult reports rows and tables committed during import.
type ImportTxResult struct {
	TablesImported int
	TotalRows      int64
}

// ImportStorePort checks conflicts and loads a bundle atomically inside one transaction.
type ImportStorePort interface {
	SchemaVersion(ctx context.Context) (int64, error)
	WorkspaceExists(ctx context.Context, id string) (bool, error)
	DirectoryOwner(ctx context.Context, dir string) (string, bool, error)
	ImportWorkspaceTx(ctx context.Context, req ImportTxRequest) (ImportTxResult, error)
}
