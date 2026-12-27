package tipiti_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
	"github.com/samuraisatoshi/ukar/internal/infra/tipiti"
)

func TestCLIAdapter_MountReadinessAndIdempotentUnmount(t *testing.T) {
	bin := writeFakeTipiti(t, `
if [ "$1" = "mount" ]; then
  MNT="$3"
  echo '{"magic":"ukar.bundle.v1"}' > "$MNT/manifest.json"
  echo "mounted $2 -> $MNT (1 entries, 26 B raw, ro NFSv3 127.0.0.1:2049)"
  trap 'exit 0' TERM INT
  while true; do sleep 1; done
fi
exit 1
`)
	archive := filepath.Join(t.TempDir(), "ws.tipiti")
	if err := os.WriteFile(archive, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := tipiti.NewCLIAdapter(tipiti.WithBinary(bin), tipiti.WithTimeouts(0, 0, 5*time.Second))
	mnt, err := a.Mount(context.Background(), archive, portability.MountOpts{})
	if err != nil {
		t.Fatalf("Mount: %v", err)
	}
	dir := mnt.MountPoint()
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		t.Fatalf("expected manifest.json on mountpoint: %v", err)
	}
	if err := mnt.Unmount(context.Background()); err != nil {
		t.Fatalf("Unmount: %v", err)
	}
	if err := mnt.Unmount(context.Background()); err != nil {
		t.Fatalf("second Unmount should be idempotent: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected ephemeral mountpoint removed, stat err=%v", err)
	}
}

func TestCLIAdapter_MountEarlyExitReturnsError(t *testing.T) {
	bin := writeFakeTipiti(t, `
echo "mount_nfs failed: permission denied" >&2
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
