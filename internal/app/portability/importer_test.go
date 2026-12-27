package portability_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	app "github.com/samuraisatoshi/ukar/internal/app/portability"
	dom "github.com/samuraisatoshi/ukar/internal/domain/portability"
)

type fakeMount struct {
	dir       string
	unmounted int
}

func (m *fakeMount) MountPoint() string { return m.dir }
func (m *fakeMount) Open(relPath string) (io.ReadCloser, error) {
	p, err := dom.ConfineJoin(m.dir, relPath)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}
func (m *fakeMount) Unmount(_ context.Context) error {
	m.unmounted++
	return nil
}

type fakeImportArchive struct {
	verifyErr error
	mounted   *fakeMount
	mountHits int
}

func (f *fakeImportArchive) Create(_ context.Context, _, _ string, _ dom.CreateOpts) (dom.CreateResult, error) {
	return dom.CreateResult{}, errors.New("unused")
}
func (f *fakeImportArchive) Verify(_ context.Context, _ string, _ dom.CryptoOpenOpts) error {
	return f.verifyErr
}
func (f *fakeImportArchive) Mount(_ context.Context, _ string, _ dom.MountOpts) (dom.MountedArchive, error) {
	f.mountHits++
	return f.mounted, nil
}
func (f *fakeImportArchive) Probe(_ context.Context) dom.ProbeResult {
	return dom.ProbeResult{Available: true}
}

type fakeImportStore struct {
	schemaVer int64
	exists    bool
	txErr     error
	txCalls   int
}

func (s *fakeImportStore) SchemaVersion(_ context.Context) (int64, error) { return s.schemaVer, nil }
func (s *fakeImportStore) WorkspaceExists(_ context.Context, _ string) (bool, error) {
	return s.exists, nil
}
func (s *fakeImportStore) DirectoryOwner(_ context.Context, _ string) (string, bool, error) {
	return "", false, nil
}
func (s *fakeImportStore) ImportWorkspaceTx(ctx context.Context, req dom.ImportTxRequest) (dom.ImportTxResult, error) {
	s.txCalls++
	if req.PreCommit != nil {
		if err := req.PreCommit(ctx); err != nil {
			return dom.ImportTxResult{}, err
		}
	}
	if s.txErr != nil {
		return dom.ImportTxResult{}, s.txErr
	}
	return dom.ImportTxResult{TablesImported: len(req.Manifest.Tables), TotalRows: 1}, nil
}

func writeTestBundleDir(t *testing.T, schemaVer int64, vaultRel string, corruptHash bool) string {
	t.Helper()
	dir := t.TempDir()
	tblData := []byte(`{"id":"ws-src"}` + "\n")
	tblSum := sha256.Sum256(tblData)
	tblHash := hex.EncodeToString(tblSum[:])
	if corruptHash {
		tblHash = "0000000000000000000000000000000000000000000000000000000000000000"
	}
	if err := os.MkdirAll(filepath.Join(dir, "tables"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tables", "workspaces.ndjson"), tblData, 0o644); err != nil {
		t.Fatal(err)
	}
	vaultData := []byte("# Note\n")
	vaultSum := sha256.Sum256(vaultData)
	if err := os.MkdirAll(filepath.Join(dir, "vault", "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vault", "notes", "a.md"), vaultData, 0o644); err != nil {
		t.Fatal(err)
	}
	m := dom.BundleManifest{
		Magic:             dom.BundleMagic,
		BundleVersion:     dom.BundleVersion,
		SchemaVersion:     schemaVer,
		ExportedAt:        time.Now().UTC(),
		SourceWorkspaceID: "ws-src",
		SourceVaultRel:    ".ukar/vault",
		Tables: []dom.TableEntry{
			{Name: "workspaces", RelPath: "tables/workspaces.ndjson", RowCount: 1, Bytes: int64(len(tblData)), SHA256: tblHash},
		},
		VaultFiles: []dom.VaultFileEntry{
			{RelPath: vaultRel, Bytes: int64(len(vaultData)), SHA256: hex.EncodeToString(vaultSum[:]), Mode: 0o644},
		},
	}
	raw, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestImporter_HappyPathAndUnmount(t *testing.T) {
	mnt := &fakeMount{dir: writeTestBundleDir(t, 170, "vault/notes/a.md", false)}
	arch := &fakeImportArchive{mounted: mnt}
	store := &fakeImportStore{schemaVer: 170}
	targetDir := t.TempDir()

	res, err := app.NewImporter(store, arch).Import(context.Background(), app.ImportRequest{
		ArchivePath:       "ws.tipiti",
		TargetDir:         targetDir,
		TargetWorkspaceID: "ws-dst",
		ConflictPolicy:    dom.ConflictRename,
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if res.WorkspaceID != "ws-dst" || res.MountMode != "nfsv3-ro" || !res.ZeroExtract || !res.Unmounted || mnt.unmounted != 1 {
		t.Fatalf("unexpected result=%+v unmounted=%d", res, mnt.unmounted)
	}
	if _, err := os.Stat(filepath.Join(targetDir, ".ukar", "vault", "notes", "a.md")); err != nil {
		t.Fatalf("expected vault file copied: %v", err)
	}
}

func TestImporter_VerifyFailureNeverMounts(t *testing.T) {
	arch := &fakeImportArchive{verifyErr: dom.ErrCorruptArchive, mounted: &fakeMount{}}
	store := &fakeImportStore{schemaVer: 170}
	_, err := app.NewImporter(store, arch).Import(context.Background(), app.ImportRequest{
		ArchivePath: "bad.tipiti",
		TargetDir:   t.TempDir(),
	})
	if !errors.Is(err, dom.ErrCorruptArchive) || arch.mountHits != 0 {
		t.Fatalf("err=%v mountHits=%d, want ErrCorruptArchive and 0 mounts", err, arch.mountHits)
	}
}

func TestImporter_FailureModesAlwaysUnmount(t *testing.T) {
	cases := []struct {
		name    string
		dir     func(t *testing.T) string
		store   *fakeImportStore
		wantErr error
	}{
		{"schema mismatch", func(t *testing.T) string { return writeTestBundleDir(t, 999, "vault/notes/a.md", false) }, &fakeImportStore{schemaVer: 170}, dom.ErrSchemaMismatch},
		{"sha256 mismatch", func(t *testing.T) string { return writeTestBundleDir(t, 170, "vault/notes/a.md", true) }, &fakeImportStore{schemaVer: 170}, dom.ErrCorruptArchive},
		{"path traversal", func(t *testing.T) string { return writeTestBundleDir(t, 170, "../evil.md", false) }, &fakeImportStore{schemaVer: 170}, dom.ErrPathTraversal},
		{"workspace collision", func(t *testing.T) string { return writeTestBundleDir(t, 170, "vault/notes/a.md", false) }, &fakeImportStore{schemaVer: 170, exists: true}, dom.ErrWorkspaceCollision},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mnt := &fakeMount{dir: tc.dir(t)}
			arch := &fakeImportArchive{mounted: mnt}
			_, err := app.NewImporter(tc.store, arch).Import(context.Background(), app.ImportRequest{
				ArchivePath: "ws.tipiti",
				TargetDir:   t.TempDir(),
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if mnt.unmounted != 1 {
				t.Fatalf("expected unmount=1, got %d", mnt.unmounted)
			}
		})
	}
}

func TestImporter_TxFailureRollsBackVaultAndUnmounts(t *testing.T) {
	mnt := &fakeMount{dir: writeTestBundleDir(t, 170, "vault/notes/a.md", false)}
	arch := &fakeImportArchive{mounted: mnt}
	txBoom := errors.New("db commit failed")
	store := &fakeImportStore{schemaVer: 170, txErr: txBoom}
	targetDir := t.TempDir()
	_, err := app.NewImporter(store, arch).Import(context.Background(), app.ImportRequest{
		ArchivePath: "ws.tipiti",
		TargetDir:   targetDir,
	})
	if !errors.Is(err, txBoom) {
		t.Fatalf("err = %v, want %v", err, txBoom)
	}
	if mnt.unmounted != 1 {
		t.Fatalf("expected unmount=1, got %d", mnt.unmounted)
	}
	if _, statErr := os.Stat(filepath.Join(targetDir, ".ukar", "vault", "notes", "a.md")); !os.IsNotExist(statErr) {
		t.Fatalf("expected vault file cleaned up on tx rollback, statErr=%v", statErr)
	}
}
