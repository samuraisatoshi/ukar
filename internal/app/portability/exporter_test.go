package portability_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	app "github.com/samuraisatoshi/ukar/internal/app/portability"
	dom "github.com/samuraisatoshi/ukar/internal/domain/portability"
)

type fakeWSLookup struct {
	ws  dom.WorkspaceMeta
	err error
}

func (f fakeWSLookup) LookupWorkspace(_ context.Context, _ string) (dom.WorkspaceMeta, error) {
	return f.ws, f.err
}

type fakeExportStore struct {
	tables []dom.TableEntry
	err    error
}

func (f fakeExportStore) SchemaVersion(_ context.Context) (int64, error) { return 170, f.err }

func (f fakeExportStore) ExportWorkspaceTables(_ context.Context, req dom.ExportTablesRequest) (dom.ExportTablesResult, error) {
	if f.err != nil {
		return dom.ExportTablesResult{}, f.err
	}
	if err := os.MkdirAll(req.TablesDir, 0o755); err != nil {
		return dom.ExportTablesResult{}, err
	}
	data := []byte(`{"id":"ws-1"}` + "\n")
	if err := os.WriteFile(filepath.Join(req.TablesDir, "workspaces.ndjson"), data, 0o644); err != nil {
		return dom.ExportTablesResult{}, err
	}
	sum := sha256.Sum256(data)
	return dom.ExportTablesResult{
		SchemaVersion: 170,
		Tables: []dom.TableEntry{
			{Name: "workspaces", RelPath: "tables/workspaces.ndjson", RowCount: 1, Bytes: int64(len(data)), SHA256: hex.EncodeToString(sum[:])},
		},
		RawBytes: int64(len(data)),
	}, nil
}

type fakeArchive struct {
	createErr error
	verifyErr error
	lastStage []string
	verified  bool
}

func (f *fakeArchive) Create(_ context.Context, archivePath, stagingDir string, _ dom.CreateOpts) (dom.CreateResult, error) {
	if f.createErr != nil {
		return dom.CreateResult{}, f.createErr
	}
	raw, err := os.ReadFile(filepath.Join(stagingDir, "manifest.json"))
	if err != nil {
		return dom.CreateResult{}, err
	}
	var m dom.BundleManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return dom.CreateResult{}, err
	}
	for _, vf := range m.VaultFiles {
		f.lastStage = append(f.lastStage, vf.RelPath)
	}
	if err := os.WriteFile(archivePath, []byte("archive"), 0o644); err != nil {
		return dom.CreateResult{}, err
	}
	sum := sha256.Sum256([]byte("archive"))
	return dom.CreateResult{ArchivePath: archivePath, RawBytes: 100, CompressedBytes: 7, Ratio: 0.07, SHA256: hex.EncodeToString(sum[:])}, nil
}

func (f *fakeArchive) Verify(_ context.Context, _ string, _ dom.CryptoOpenOpts) error {
	f.verified = true
	return f.verifyErr
}

func (f *fakeArchive) Mount(_ context.Context, _ string, _ dom.MountOpts) (dom.MountedArchive, error) {
	return nil, errors.New("unused")
}

func (f *fakeArchive) Probe(_ context.Context) dom.ProbeResult { return dom.ProbeResult{Available: true} }

func TestExporter_HappyPathSkipsEscapingSymlink(t *testing.T) {
	wsDir := t.TempDir()
	vaultDir := filepath.Join(wsDir, ".ukar", "vault", "notes")
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultDir, "ok.md"), []byte("# OK\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outside, filepath.Join(vaultDir, "escape.md"))

	arch := &fakeArchive{}
	exp := app.NewExporter(
		fakeWSLookup{ws: dom.WorkspaceMeta{ID: "ws-1", Name: "WS", Directory: wsDir, VaultRel: ".ukar/vault"}},
		fakeExportStore{},
		arch,
	)
	outPath := filepath.Join(t.TempDir(), "ws-1.tipiti")
	res, err := exp.Export(context.Background(), app.ExportRequest{
		WorkspaceID: "ws-1",
		OutputPath:  outPath,
		Profile:     dom.ProfileBalanced,
	})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if !arch.verified || res.TablesExported != 1 || res.VaultFiles != 1 {
		t.Fatalf("unexpected ExportResult: %+v verified=%v", res, arch.verified)
	}
	if len(arch.lastStage) != 1 || arch.lastStage[0] != "vault/notes/ok.md" {
		t.Fatalf("unexpected staged vault files: %v", arch.lastStage)
	}
}

func TestExporter_VerifyFailureRemovesArchive(t *testing.T) {
	arch := &fakeArchive{verifyErr: dom.ErrCorruptArchive}
	exp := app.NewExporter(
		fakeWSLookup{ws: dom.WorkspaceMeta{ID: "ws-1", Directory: t.TempDir()}},
		fakeExportStore{},
		arch,
	)
	outPath := filepath.Join(t.TempDir(), "ws-1.tipiti")
	if _, err := exp.Export(context.Background(), app.ExportRequest{
		WorkspaceID: "ws-1",
		OutputPath:  outPath,
	}); !errors.Is(err, dom.ErrCorruptArchive) {
		t.Fatalf("expected ErrCorruptArchive, got %v", err)
	}
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatalf("expected corrupt archive removed, stat err=%v", err)
	}
}

