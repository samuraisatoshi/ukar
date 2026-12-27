package tipiti_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
	"github.com/samuraisatoshi/ukar/internal/infra/tipiti"
)

func TestCLIAdapter_MountLiveServeOnlyReadsManifest(t *testing.T) {
	a := tipiti.NewCLIAdapter()
	if _, err := a.ResolveBinary(); err != nil {
		t.Skipf("tipiti not installed: %v", err)
	}
	stage := t.TempDir()
	wantManifest := `{"magic":"ukar.bundle.v1","bundle_version":1}` + "\n"
	wantTable := `{"id":"ws-live"}` + "\n"
	if err := os.MkdirAll(filepath.Join(stage, "tables"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "manifest.json"), []byte(wantManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "tables", "workspaces.ndjson"), []byte(wantTable), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "live.tipiti")
	if _, err := a.Create(context.Background(), archive, stage, portability.CreateOpts{Profile: portability.ProfileBalanced}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	mnt, err := a.Mount(context.Background(), archive, portability.MountOpts{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("Mount --serve-only: %v", err)
	}
	defer func() { _ = mnt.Unmount(context.Background()) }()

	for rel, want := range map[string]string{
		"manifest.json":            wantManifest,
		"tables/workspaces.ndjson": wantTable,
	} {
		rc, err := mnt.Open(rel)
		if err != nil {
			t.Fatalf("Open(%s): %v", rel, err)
		}
		got, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("ReadAll(%s): %v", rel, err)
		}
		if string(got) != want {
			t.Fatalf("content %s = %q, want %q", rel, string(got), want)
		}
	}

	if err := mnt.Unmount(context.Background()); err != nil {
		t.Fatalf("Unmount: %v", err)
	}
	if err := mnt.Unmount(context.Background()); err != nil {
		t.Fatalf("second Unmount should be idempotent: %v", err)
	}
}

func TestCLIAdapter_MountEarlyExitReturnsError(t *testing.T) {
	bin := writeFakeTipiti(t, `
echo "nfs3 bind failed" >&2
exit 1
`)
	archive := filepath.Join(t.TempDir(), "ws.tipiti")
	if err := os.WriteFile(archive, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := tipiti.NewCLIAdapter(tipiti.WithBinary(bin))
	if _, err := a.Mount(context.Background(), archive, portability.MountOpts{}); !errors.Is(err, portability.ErrMountFailed) {
		t.Fatalf("expected ErrMountFailed, got %v", err)
	}
}

func TestCLIAdapter_MountTimeoutCleansUp(t *testing.T) {
	bin := writeFakeTipiti(t, `
trap 'exit 0' TERM INT
while true; do sleep 1; done
`)
	archive := filepath.Join(t.TempDir(), "ws.tipiti")
	if err := os.WriteFile(archive, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := tipiti.NewCLIAdapter(tipiti.WithBinary(bin))
	if _, err := a.Mount(context.Background(), archive, portability.MountOpts{Timeout: 250 * time.Millisecond}); !errors.Is(err, portability.ErrMountTimeout) {
		t.Fatalf("expected ErrMountTimeout, got %v", err)
	}
}
