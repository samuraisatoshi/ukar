package tipiti_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
	"github.com/samuraisatoshi/ukar/internal/infra/tipiti"
)

func writeFakeTipiti(t *testing.T, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tipiti")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("write fake tipiti: %v", err)
	}
	return p
}

func TestCLIAdapter_MissingBinary(t *testing.T) {
	t.Setenv("TIPITI_BIN", filepath.Join(t.TempDir(), "missing-tipiti"))
	a := tipiti.NewCLIAdapter()
	_, err := a.ResolveBinary()
	if !errors.Is(err, portability.ErrTipitiNotFound) {
		t.Fatalf("expected ErrTipitiNotFound, got %v", err)
	}
	if !strings.Contains(err.Error(), "TIPITI_BIN") {
		t.Fatalf("expected install hint in error, got %v", err)
	}
}

func TestCLIAdapter_CreateVerifyAndFlags(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "args.log")
	bin := writeFakeTipiti(t, `
echo "$@" >> "`+logFile+`"
case "$1" in
  create)
    echo "fake-tipiti-data" > "$2"
    exit 0
    ;;
  verify)
    exit 0
    ;;
  --version)
    echo "tipiti 1.8.0 (test)"
    exit 0
    ;;
esac
exit 1
`)
	staging := t.TempDir()
	if err := os.WriteFile(filepath.Join(staging, "manifest.json"), []byte(`{"ok":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "ws.tipiti")
	a := tipiti.NewCLIAdapter(tipiti.WithBinary(bin))

	res, err := a.Create(context.Background(), archive, staging, portability.CreateOpts{
		Profile: portability.ProfileArchival,
		Crypto: portability.CryptoCreateOpts{
			Recipient:      "age1pub",
			PassphraseFile: "/tmp/pass.txt",
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if res.RawBytes != 11 || res.CompressedBytes == 0 || len(res.SHA256) != 64 {
		t.Fatalf("unexpected CreateResult: %+v", res)
	}
	if err := a.Verify(context.Background(), archive, portability.CryptoOpenOpts{
		Identity:       "/tmp/id.key",
		PassphraseFile: "/tmp/pass.txt",
	}); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	probe := a.Probe(context.Background())
	if !probe.Available || probe.Version != "tipiti 1.8.0 (test)" {
		t.Fatalf("unexpected ProbeResult: %+v", probe)
	}
	rawLog, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	logged := string(rawLog)
	for _, want := range []string{"--profile archival", "--recipient age1pub", "--passphrase-file /tmp/pass.txt", "--identity /tmp/id.key"} {
		if !strings.Contains(logged, want) {
			t.Errorf("expected flag %q in log:\n%s", want, logged)
		}
	}
}

func TestCLIAdapter_VerifyCorruptFailsClosed(t *testing.T) {
	bin := writeFakeTipiti(t, `
echo "checksum mismatch" >&2
exit 2
`)
	a := tipiti.NewCLIAdapter(tipiti.WithBinary(bin))
	err := a.Verify(context.Background(), filepath.Join(t.TempDir(), "bad.tipiti"), portability.CryptoOpenOpts{})
	if !errors.Is(err, portability.ErrCorruptArchive) {
		t.Fatalf("expected ErrCorruptArchive, got %v", err)
	}
	if !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected stderr detail, got %v", err)
	}
}

