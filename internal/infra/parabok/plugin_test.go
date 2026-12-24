package parabok

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeFakeParabok(t *testing.T, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell stub tests run on unix")
	}
	path := filepath.Join(t.TempDir(), "parabok")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("write fake parabok: %v", err)
	}
	return path
}

func TestCheckMinVersion(t *testing.T) {
	if err := checkMinVersion("1.1.0", "1.1.0"); err != nil {
		t.Fatalf("expected 1.1.0 to satisfy 1.1.0: %v", err)
	}
	if err := checkMinVersion("1.2.0", "1.1.0"); err != nil {
		t.Fatalf("expected 1.2.0 to satisfy 1.1.0: %v", err)
	}
	for _, bad := range []string{"1.0.1", "1.1.0-rc1", "0.9.0", "not-semver"} {
		if err := checkMinVersion(bad, "1.1.0"); err == nil {
			t.Fatalf("expected %q to fail min version 1.1.0", bad)
		}
	}
}

func TestLocateAndProbeStatus(t *testing.T) {
	ctx := context.Background()
	missingLook := func(string) (string, error) { return "", errors.New("not found") }

	if _, err := Locate(ctx, "", missingLook, MinVersion); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable for missing binary, got %v", err)
	}
	status := ProbeStatus(ctx, "", missingLook)
	if status.State != "not_installed" || !strings.Contains(status.InstallHint, "brew install") {
		t.Fatalf("unexpected missing status: %+v", status)
	}

	oldBin := writeFakeParabok(t, `echo '{"name":"parabok","version":"1.0.1","features":["capabilities"]}'`)
	if _, err := Locate(ctx, oldBin, missingLook, MinVersion); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable for outdated binary, got %v", err)
	}
	outdated := ProbeStatus(ctx, oldBin, missingLook)
	if outdated.State != "outdated" || outdated.Version != "1.0.1" {
		t.Fatalf("unexpected outdated status: %+v", outdated)
	}

	goodBin := writeFakeParabok(t, `case "$1" in
  capabilities) echo '{"name":"parabok","version":"1.1.0","store_schema_version":2,"transports":["stdio","http"],"features":["capabilities","doctor","multi_workspace_roots","refs","export","streamable_http"]}' ;;
  --repo) shift; shift; case "$1" in
    doctor) echo '{"ok":true,"repo":"/tmp/r","checks":[{"name":"repo_dir","status":"ok","detail":"ok"}]}' ;;
    export) echo '{"schema_version":2,"repo":"/tmp/r","campaigns":["c1"],"frontier":[],"rejections":[{"campaign":"c1","variant":"abcd","claim":"x","reason":"dead","created_at":10,"refs":[{"key":"card","value":"CD-1"}]}],"promotions":[],"spends":[{"campaign":"c1","id":1,"agent":"a","tokens":50,"note":"run","created_at":11,"refs":[{"key":"card","value":"CD-1"}]}]}' ;;
  esac ;;
esac`)
	bin, err := Locate(ctx, goodBin, missingLook, MinVersion)
	if err != nil {
		t.Fatalf("Locate failed: %v", err)
	}
	if bin.Capabilities.Version != "1.1.0" || len(bin.SHA256) != 64 {
		t.Fatalf("unexpected binary metadata: %+v", bin)
	}
	installed := ProbeStatus(ctx, goodBin, missingLook)
	if installed.State != "installed" || installed.Version != "1.1.0" {
		t.Fatalf("unexpected installed status: %+v", installed)
	}
	doc, err := Doctor(ctx, goodBin, "/tmp/r")
	if err != nil || !doc.OK || len(doc.Checks) != 1 {
		t.Fatalf("unexpected doctor report: %+v err=%v", doc, err)
	}
	exp, err := Export(ctx, goodBin, "/tmp/r", ExportOptions{Campaign: "c1", Include: "all"})
	if err != nil || len(exp.Rejections) != 1 || len(exp.Spends) != 1 {
		t.Fatalf("unexpected export payload: %+v err=%v", exp, err)
	}
}

func TestRealBinarySmokeWhenEnvSet(t *testing.T) {
	realBin := os.Getenv(EnvBin)
	if realBin == "" {
		t.Skip("UKAR_PARABOK_BIN not set")
	}
	ctx := context.Background()
	bin, err := Locate(ctx, realBin, nil, MinVersion)
	if err != nil {
		t.Fatalf("Locate real binary %s: %v", realBin, err)
	}
	if bin.Capabilities.StoreSchemaVersion < 2 {
		t.Fatalf("expected store schema >= 2, got %d", bin.Capabilities.StoreSchemaVersion)
	}
	doc, err := Doctor(ctx, bin.Path, t.TempDir())
	if err != nil {
		t.Fatalf("Doctor on empty dir returned error: %v", err)
	}
	if doc.OK {
		t.Fatalf("expected ok=false on uninitialized dir, got %+v", doc)
	}
}
