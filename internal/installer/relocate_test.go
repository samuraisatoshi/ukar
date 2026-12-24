package installer

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRelocateInstall_CopiesFromArbitraryLocation(t *testing.T) {
	home := setTempHome(t)
	sourceDir := t.TempDir() // stands in for ~/Downloads/ukar-vX.Y.Z-.../
	if err := os.MkdirAll(filepath.Join(sourceDir, "bin"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(sourceDir, "bin", "ukar-core"), "#!/bin/sh\necho core\n")
	if err := os.Chmod(filepath.Join(sourceDir, "bin", "ukar-core"), 0755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(sourceDir, "config"), 0755); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	writeFileHelper(t, filepath.Join(sourceDir, "config", "mcp.json.template"), "{}")

	dest := filepath.Join(home, ".ukar", "install")
	relocated, err := RelocateInstall(sourceDir, dest)
	if err != nil {
		t.Fatalf("RelocateInstall: %v", err)
	}
	if !relocated {
		t.Fatalf("relocated = false, want true for a source outside the dest dir")
	}

	gotBin, err := os.ReadFile(filepath.Join(dest, "bin", "ukar-core"))
	if err != nil {
		t.Fatalf("copied binary missing: %v", err)
	}
	if string(gotBin) != "#!/bin/sh\necho core\n" {
		t.Fatalf("copied binary content mismatch: %q", gotBin)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dest, "bin", "ukar-core"))
		if err != nil {
			t.Fatalf("stat copied binary: %v", err)
		}
		if info.Mode()&0111 == 0 {
			t.Fatalf("copied binary lost its executable bit: mode=%v", info.Mode())
		}
	}

	gotCfg, err := os.ReadFile(filepath.Join(dest, "config", "mcp.json.template"))
	if err != nil {
		t.Fatalf("copied config missing: %v", err)
	}
	if string(gotCfg) != "{}" {
		t.Fatalf("copied config content mismatch: %q", gotCfg)
	}
}

func TestRelocateInstall_NoOpWhenAlreadyAtDest(t *testing.T) {
	dest := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dest, "bin"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(dest, "bin", "ukar-core"), "already here")

	relocated, err := RelocateInstall(dest, dest)
	if err != nil {
		t.Fatalf("RelocateInstall: %v", err)
	}
	if relocated {
		t.Fatalf("relocated = true, want false when source already is the dest dir")
	}
}

func TestRelocateInstall_NoOpWhenSourceIsSubdirOfDest(t *testing.T) {
	dest := t.TempDir()
	binDir := filepath.Join(dest, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	relocated, err := RelocateInstall(binDir, dest)
	if err != nil {
		t.Fatalf("RelocateInstall: %v", err)
	}
	if relocated {
		t.Fatalf("relocated = true, want false when source is nested under dest")
	}
}

func TestRelocateInstall_ReinstallFromNewDownloadUpdatesInPlace(t *testing.T) {
	home := setTempHome(t)

	// Simulate an existing install already in place at the canonical dir.
	dest := filepath.Join(home, ".ukar", "install")
	if err := os.MkdirAll(filepath.Join(dest, "bin"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(dest, "bin", "ukar-core"), "old version")

	// ~/.ukar/env lives next to, not inside, the install dir — it must
	// survive untouched (CD-INSTALLER-RELOCATE-CANONICAL-DIR AC4).
	envPath, err := ukarEnvFilePath()
	if err != nil {
		t.Fatalf("ukarEnvFilePath: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(envPath), 0755); err != nil {
		t.Fatalf("mkdir env dir: %v", err)
	}
	writeFileHelper(t, envPath, "UKAR_WORKSPACE_ID=my-workspace\n")

	// User downloads a newer version into a fresh extraction dir and runs
	// the installer from there.
	newDownload := t.TempDir()
	if err := os.MkdirAll(filepath.Join(newDownload, "bin"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileHelper(t, filepath.Join(newDownload, "bin", "ukar-core"), "new version")

	relocated, err := RelocateInstall(newDownload, dest)
	if err != nil {
		t.Fatalf("RelocateInstall: %v", err)
	}
	if !relocated {
		t.Fatalf("relocated = false, want true for a reinstall from a new download")
	}

	got, err := os.ReadFile(filepath.Join(dest, "bin", "ukar-core"))
	if err != nil {
		t.Fatalf("read updated binary: %v", err)
	}
	if string(got) != "new version" {
		t.Fatalf("binary not updated: got %q, want %q", got, "new version")
	}

	envAfter, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("env file disappeared after reinstall: %v", err)
	}
	if string(envAfter) != "UKAR_WORKSPACE_ID=my-workspace\n" {
		t.Fatalf("env file content changed by reinstall: %q", envAfter)
	}
}

func TestCanonicalInstallDir(t *testing.T) {
	home := setTempHome(t)
	got, err := CanonicalInstallDir()
	if err != nil {
		t.Fatalf("CanonicalInstallDir: %v", err)
	}
	want := filepath.Join(home, ".ukar", "install")
	if got != want {
		t.Fatalf("CanonicalInstallDir = %q, want %q", got, want)
	}
}
