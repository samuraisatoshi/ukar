package portability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	dom "github.com/samuraisatoshi/ukar/internal/domain/portability"
)

// ExportRequest configures a portable workspace archive export.
type ExportRequest struct {
	WorkspaceID       string
	OutputPath        string
	Profile           dom.CompressionProfile
	Crypto            dom.CryptoCreateOpts
	IncludeSecrets    bool
	IncludeEmbeddings bool
	UkarVersion       string
}

// ExportResult summarizes the created and verified Tipiti bundle.
type ExportResult struct {
	WorkspaceID     string             `json:"workspace_id"`
	ArchivePath     string             `json:"archive_path"`
	Profile         string             `json:"profile"`
	SchemaVersion   int64              `json:"schema_version"`
	TablesExported  int                `json:"tables_exported"`
	VaultFiles      int                `json:"vault_files"`
	RawBytes        int64              `json:"raw_bytes"`
	CompressedBytes int64              `json:"compressed_bytes"`
	Ratio           float64            `json:"ratio"`
	SHA256          string             `json:"sha256"`
	Manifest        dom.BundleManifest `json:"-"`
}

// Exporter orchestrates streaming workspace export into a verified Tipiti archive.
type Exporter struct {
	workspaces dom.WorkspaceLookupPort
	store      dom.ExportStorePort
	archive    dom.ArchivePort
	now        func() time.Time
}

// NewExporter constructs an Exporter from hexagonal ports.
func NewExporter(workspaces dom.WorkspaceLookupPort, store dom.ExportStorePort, archive dom.ArchivePort) *Exporter {
	return &Exporter{
		workspaces: workspaces,
		store:      store,
		archive:    archive,
		now:        func() time.Time { return time.Now().UTC() },
	}
}

// Export streams tables and vault files into a staging dir, packs via Tipiti, and verifies integrity.
func (e *Exporter) Export(ctx context.Context, req ExportRequest) (ExportResult, error) {
	wsID := strings.TrimSpace(req.WorkspaceID)
	if err := dom.ValidateWorkspaceID(wsID); err != nil {
		return ExportResult{}, err
	}
	if strings.TrimSpace(req.OutputPath) == "" {
		return ExportResult{}, fmt.Errorf("%w: output_path is required", dom.ErrInvalidBundle)
	}
	profile, err := dom.ParseCompressionProfile(string(req.Profile))
	if err != nil {
		return ExportResult{}, err
	}
	ws, err := e.workspaces.LookupWorkspace(ctx, wsID)
	if err != nil {
		return ExportResult{}, fmt.Errorf("lookup workspace %s: %w", wsID, err)
	}
	stagingDir, err := os.MkdirTemp("", "ukar-export-*")
	if err != nil {
		return ExportResult{}, fmt.Errorf("create staging dir: %w", err)
	}
	defer os.RemoveAll(stagingDir)

	tablesRes, err := e.store.ExportWorkspaceTables(ctx, dom.ExportTablesRequest{
		WorkspaceID:       ws.ID,
		TablesDir:         filepath.Join(stagingDir, "tables"),
		IncludeSecrets:    req.IncludeSecrets,
		IncludeEmbeddings: req.IncludeEmbeddings,
	})
	if err != nil {
		return ExportResult{}, err
	}
	vaultRel := strings.TrimSpace(ws.VaultRel)
	if vaultRel == "" {
		vaultRel = dom.DefaultVaultRel
	}
	if err := dom.ValidateRelativePath(vaultRel); err != nil {
		return ExportResult{}, fmt.Errorf("workspace vault_rel: %w", err)
	}
	vaultFiles, err := stageVault(ws.Directory, vaultRel, filepath.Join(stagingDir, "vault"))
	if err != nil {
		return ExportResult{}, err
	}
	host, _ := os.Hostname()
	manifest := dom.BundleManifest{
		Magic:             dom.BundleMagic,
		BundleVersion:     dom.BundleVersion,
		SchemaVersion:     tablesRes.SchemaVersion,
		UkarVersion:       req.UkarVersion,
		ExportedAt:        e.now(),
		SourceWorkspaceID: ws.ID,
		SourceName:        ws.Name,
		SourceDirectory:   ws.Directory,
		SourceGitRoot:     ws.GitRoot,
		SourceVaultRel:    vaultRel,
		SourceHost:        host,
		SourceOS:          runtime.GOOS + "/" + runtime.GOARCH,
		IncludeSecrets:    req.IncludeSecrets,
		IncludeEmbeddings: req.IncludeEmbeddings,
		Tables:            tablesRes.Tables,
		VaultFiles:        vaultFiles,
	}
	if err := manifest.Validate(); err != nil {
		return ExportResult{}, err
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return ExportResult{}, fmt.Errorf("marshal manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stagingDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		return ExportResult{}, fmt.Errorf("write manifest: %w", err)
	}
	archRes, err := e.archive.Create(ctx, req.OutputPath, stagingDir, dom.CreateOpts{
		Profile: profile,
		Crypto:  req.Crypto,
	})
	if err != nil {
		return ExportResult{}, err
	}
	openCrypto := dom.CryptoOpenOpts{PassphraseFile: req.Crypto.PassphraseFile}
	// Skip verify only when encrypting for a remote recipient public key without local identity.
	if strings.TrimSpace(req.Crypto.Recipient) == "" {
		if err := e.archive.Verify(ctx, archRes.ArchivePath, openCrypto); err != nil {
			_ = os.Remove(archRes.ArchivePath)
			return ExportResult{}, fmt.Errorf("post-export verify failed: %w", err)
		}
	}
	return ExportResult{
		WorkspaceID:     ws.ID,
		ArchivePath:     archRes.ArchivePath,
		Profile:         string(profile),
		SchemaVersion:   manifest.SchemaVersion,
		TablesExported:  len(manifest.Tables),
		VaultFiles:      len(manifest.VaultFiles),
		RawBytes:        archRes.RawBytes,
		CompressedBytes: archRes.CompressedBytes,
		Ratio:           archRes.Ratio,
		SHA256:          archRes.SHA256,
		Manifest:        manifest,
	}, nil
}

func stageVault(wsDir, vaultRel, dstVaultDir string) ([]dom.VaultFileEntry, error) {
	if strings.TrimSpace(wsDir) == "" {
		return nil, nil
	}
	srcRoot, err := dom.ConfineJoin(wsDir, vaultRel)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(srcRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("stat vault %s: %w", srcRoot, err)
	}
	if !info.IsDir() {
		return nil, nil
	}
	realRoot, err := filepath.EvalSymlinks(srcRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve vault root: %w", err)
	}
	var entries []dom.VaultFileEntry
	err = filepath.WalkDir(realRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			// Skip symlinks that resolve outside the vault root to prevent leakage.
			target, serr := filepath.EvalSymlinks(p)
			if serr != nil || !isInsideDir(realRoot, target) {
				return nil
			}
			p = target
		}
		relFS, err := filepath.Rel(realRoot, p)
		if err != nil || strings.HasPrefix(relFS, "..") {
			return nil
		}
		relSlash := filepath.ToSlash(relFS)
		if err := dom.ValidateRelativePath(relSlash); err != nil {
			return nil
		}
		dstPath := filepath.Join(dstVaultDir, filepath.FromSlash(relSlash))
		size, digest, mode, err := copyWithSHA256(p, dstPath)
		if err != nil {
			return err
		}
		entries = append(entries, dom.VaultFileEntry{
			RelPath: "vault/" + relSlash,
			Bytes:   size,
			SHA256:  digest,
			Mode:    mode,
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("stage vault: %w", err)
	}
	return entries, nil
}

func copyWithSHA256(src, dst string) (int64, string, uint32, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, "", 0, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return 0, "", 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, "", 0, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, "", 0, err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return 0, "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), in)
	closeErr := out.Close()
	if err != nil {
		return 0, "", 0, err
	}
	if closeErr != nil {
		return 0, "", 0, closeErr
	}
	return n, hex.EncodeToString(h.Sum(nil)), uint32(info.Mode().Perm()), nil
}

func isInsideDir(root, target string) bool {
	sep := string(filepath.Separator)
	return target == root || strings.HasPrefix(target, root+sep)
}

