package portability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	dom "github.com/samuraisatoshi/ukar/internal/domain/portability"
)

const defaultUnmountTimeout = 10 * time.Second

// ImportRequest configures zero-extract workspace import over Tipiti NFSv3.
type ImportRequest struct {
	ArchivePath       string
	TargetDir         string
	TargetWorkspaceID string
	TargetGitRoot     string
	ConflictPolicy    dom.ConflictPolicy
	OverwriteVault    bool
	Crypto            dom.CryptoOpenOpts
	BufferSize        string
	MountTimeout      time.Duration
}

// ImportResult summarizes a completed atomic workspace import.
type ImportResult struct {
	WorkspaceID       string `json:"workspace_id"`
	SourceWorkspaceID string `json:"source_workspace_id"`
	TargetDir         string `json:"target_dir"`
	SchemaVersion     int64  `json:"schema_version"`
	TablesImported    int    `json:"tables_imported"`
	TotalRows         int64  `json:"total_rows"`
	VaultFiles        int    `json:"vault_files"`
	MountMode         string `json:"mount_mode"`
	ZeroExtract       bool   `json:"zero_extract"`
	Unmounted         bool   `json:"unmounted"`
}

// Importer verifies, mounts via NFSv3, validates digests, and imports atomically.
type Importer struct {
	store   dom.ImportStorePort
	archive dom.ArchivePort
}

// NewImporter constructs an Importer from hexagonal ports.
func NewImporter(store dom.ImportStorePort, archive dom.ArchivePort) *Importer {
	return &Importer{store: store, archive: archive}
}

// Import verifies the archive, mounts read-only over NFSv3, loads atomically, and always unmounts.
func (im *Importer) Import(ctx context.Context, req ImportRequest) (ImportResult, error) {
	if strings.TrimSpace(req.ArchivePath) == "" {
		return ImportResult{}, fmt.Errorf("%w: archive_path is required", dom.ErrInvalidBundle)
	}
	targetDir := filepath.Clean(strings.TrimSpace(req.TargetDir))
	if targetDir == "." || !filepath.IsAbs(targetDir) {
		return ImportResult{}, fmt.Errorf("%w: target_dir must be an absolute path", dom.ErrInvalidBundle)
	}
	policy, err := dom.ParseConflictPolicy(string(req.ConflictPolicy))
	if err != nil {
		return ImportResult{}, err
	}
	if policy == dom.ConflictRename && strings.TrimSpace(req.TargetWorkspaceID) == "" {
		return ImportResult{}, fmt.Errorf("%w: target_workspace_id is required when conflict_policy=rename", dom.ErrInvalidBundle)
	}
	if targetID := strings.TrimSpace(req.TargetWorkspaceID); targetID != "" {
		if err := dom.ValidateWorkspaceID(targetID); err != nil {
			return ImportResult{}, err
		}
	}

	// Verify archive integrity before starting NFSv3 streaming.
	if err := im.archive.Verify(ctx, req.ArchivePath, req.Crypto); err != nil {
		return ImportResult{}, err
	}

	mnt, err := im.archive.Mount(ctx, req.ArchivePath, dom.MountOpts{
		Crypto:     req.Crypto,
		Timeout:    req.MountTimeout,
		BufferSize: req.BufferSize,
	})
	if err != nil {
		return ImportResult{}, err
	}
	unmounted := false
	defer func() {
		if !unmounted {
			uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultUnmountTimeout)
			defer cancel()
			_ = mnt.Unmount(uctx)
		}
	}()

	manifest, err := readAndValidateManifest(mnt)
	if err != nil {
		return ImportResult{}, err
	}
	localSchema, err := im.store.SchemaVersion(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	if localSchema > 0 && manifest.SchemaVersion > localSchema {
		return ImportResult{}, fmt.Errorf("%w: bundle=%d local=%d",
			dom.ErrSchemaMismatch, manifest.SchemaVersion, localSchema)
	}
	if err := verifyMountedDigests(mnt, manifest); err != nil {
		return ImportResult{}, err
	}

	effectiveID := manifest.SourceWorkspaceID
	if t := strings.TrimSpace(req.TargetWorkspaceID); t != "" {
		effectiveID = t
	}
	exists, err := im.store.WorkspaceExists(ctx, effectiveID)
	if err != nil {
		return ImportResult{}, err
	}
	if exists {
		return ImportResult{}, fmt.Errorf("%w: %s", dom.ErrWorkspaceCollision, effectiveID)
	}
	if owner, taken, err := im.store.DirectoryOwner(ctx, targetDir); err != nil {
		return ImportResult{}, err
	} else if taken {
		return ImportResult{}, fmt.Errorf("%w: %s owned by %s", dom.ErrDirectoryConflict, targetDir, owner)
	}

	vaultRel := manifest.SourceVaultRel
	if vaultRel == "" {
		vaultRel = dom.DefaultVaultRel
	}
	targetVaultDir, err := dom.ConfineJoin(targetDir, vaultRel)
	if err != nil {
		return ImportResult{}, err
	}
	if !req.OverwriteVault && len(manifest.VaultFiles) > 0 {
		if err := ensureDirEmptyOrMissing(targetVaultDir); err != nil {
			return ImportResult{}, err
		}
	}

	var writtenFiles []string
	txRes, err := im.store.ImportWorkspaceTx(ctx, dom.ImportTxRequest{
		MountPoint:           mnt.MountPoint(),
		Archive:              mnt,
		Manifest:             manifest,
		EffectiveWorkspaceID: effectiveID,
		TargetDir:            targetDir,
		TargetGitRoot:        strings.TrimSpace(req.TargetGitRoot),
		ConflictPolicy:       policy,
		PreCommit: func(_ context.Context) error {
			if len(manifest.VaultFiles) == 0 {
				return nil
			}
			var copyErr error
			writtenFiles, copyErr = copyVaultFromMount(mnt, targetVaultDir, manifest.VaultFiles)
			if copyErr != nil {
				removeFiles(writtenFiles)
				return copyErr
			}
			return nil
		},
	})
	if err != nil {
		removeFiles(writtenFiles)
		return ImportResult{}, err
	}

	uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultUnmountTimeout)
	defer cancel()
	if err := mnt.Unmount(uctx); err != nil {
		return ImportResult{}, fmt.Errorf("import committed but unmount failed: %w", err)
	}
	unmounted = true
	return ImportResult{
		WorkspaceID:       effectiveID,
		SourceWorkspaceID: manifest.SourceWorkspaceID,
		TargetDir:         targetDir,
		SchemaVersion:     manifest.SchemaVersion,
		TablesImported:    txRes.TablesImported,
		TotalRows:         txRes.TotalRows,
		VaultFiles:        len(manifest.VaultFiles),
		MountMode:         "nfsv3-ro",
		ZeroExtract:       true,
		Unmounted:         true,
	}, nil
}

func readAndValidateManifest(mnt dom.MountedArchive) (dom.BundleManifest, error) {
	rc, err := mnt.Open("manifest.json")
	if err != nil {
		return dom.BundleManifest{}, fmt.Errorf("%w: open manifest: %v", dom.ErrInvalidBundle, err)
	}
	defer rc.Close()
	raw, err := io.ReadAll(rc)
	if err != nil {
		return dom.BundleManifest{}, fmt.Errorf("%w: read manifest: %v", dom.ErrInvalidBundle, err)
	}
	var m dom.BundleManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return dom.BundleManifest{}, fmt.Errorf("%w: parse manifest: %v", dom.ErrInvalidBundle, err)
	}
	if err := m.Validate(); err != nil {
		return dom.BundleManifest{}, err
	}
	return m, nil
}

func verifyMountedDigests(mnt dom.MountedArchive, m dom.BundleManifest) error {
	for _, t := range m.Tables {
		if err := dom.ValidateRelativePath(t.RelPath); err != nil {
			return err
		}
		if err := checkStreamSHA256(mnt, t.RelPath, t.SHA256); err != nil {
			return fmt.Errorf("table %s: %w", t.Name, err)
		}
	}
	for _, f := range m.VaultFiles {
		if err := dom.ValidateRelativePath(f.RelPath); err != nil {
			return err
		}
		if err := checkStreamSHA256(mnt, f.RelPath, f.SHA256); err != nil {
			return fmt.Errorf("vault file %s: %w", f.RelPath, err)
		}
	}
	return nil
}

func checkStreamSHA256(mnt dom.MountedArchive, relPath, want string) error {
	f, err := mnt.Open(relPath)
	if err != nil {
		return fmt.Errorf("%w: open %s: %v", dom.ErrCorruptArchive, relPath, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("%w: read %s: %v", dom.ErrCorruptArchive, relPath, err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != want {
		return fmt.Errorf("%w: sha256 mismatch for %s (got %s, want %s)", dom.ErrCorruptArchive, relPath, got, want)
	}
	return nil
}

func ensureDirEmptyOrMissing(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%w: %s (pass overwrite_vault=true to replace)", dom.ErrVaultNotEmpty, dir)
	}
	return nil
}

func copyVaultFromMount(mnt dom.MountedArchive, targetVaultDir string, files []dom.VaultFileEntry) ([]string, error) {
	var written []string
	for _, vf := range files {
		if err := dom.ValidateRelativePath(vf.RelPath); err != nil {
			return written, err
		}
		relInside := strings.TrimPrefix(vf.RelPath, "vault/")
		dst, err := dom.ConfineJoin(targetVaultDir, relInside)
		if err != nil {
			return written, err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return written, err
		}
		in, err := mnt.Open(vf.RelPath)
		if err != nil {
			return written, err
		}
		mode := os.FileMode(vf.Mode) & 0o777
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = in.Close()
			return written, err
		}
		_, cpErr := io.Copy(out, in)
		closeIn := in.Close()
		closeOut := out.Close()
		if cpErr != nil || closeIn != nil || closeOut != nil {
			return written, errors.Join(cpErr, closeIn, closeOut)
		}
		written = append(written, dst)
	}
	return written, nil
}

func removeFiles(paths []string) {
	for _, p := range paths {
		_ = os.Remove(p)
	}
}
