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

func TestResolveBundleRoot_SymlinkAndLibexec(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlink layout")
	}
	// Homebrew keg layout: <prefix>/Cellar/ukar/1.24.0/{bin/ukar-install -> ../libexec/bin/ukar-install, libexec/{bin,config/mcp.json.template}}
	tmp := t.TempDir()
	keg := filepath.Join(tmp, "Cellar", "ukar", "1.24.0")
	libexec := filepath.Join(keg, "libexec")
	if err := os.MkdirAll(filepath.Join(libexec, "bin"), 0755); err != nil {
		t.Fatalf("mkdir libexec/bin: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(libexec, "config"), 0755); err != nil {
		t.Fatalf("mkdir libexec/config: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(keg, "bin"), 0755); err != nil {
		t.Fatalf("mkdir keg/bin: %v", err)
	}
	realBin := filepath.Join(libexec, "bin", "ukar-install")
	writeFileHelper(t, realBin, "#!/bin/sh\n")
	writeFileHelper(t, filepath.Join(libexec, "config", "mcp.json.template"), "{}")
	linkBin := filepath.Join(keg, "bin", "ukar-install")
	if err := os.Symlink(realBin, linkBin); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	wantLibexec := libexec
	if eval, err := filepath.EvalSymlinks(libexec); err == nil {
		wantLibexec = eval
	}
	got := ResolveBundleRoot(linkBin)
	if got != wantLibexec {
		t.Fatalf("ResolveBundleRoot(symlink) = %q, want %q", got, wantLibexec)
	}

	// Non-symlink keg fallback: executable directly inside <keg>/bin/ with sibling <keg>/libexec/
	directBin := filepath.Join(keg, "bin", "ukar-install-direct")
	writeFileHelper(t, directBin, "#!/bin/sh\n")
	got2 := ResolveBundleRoot(directBin)
	if got2 != wantLibexec {
		t.Fatalf("ResolveBundleRoot(direct libexec fallback) = %q, want %q", got2, wantLibexec)
	}
}

func TestIsPackageManagerManaged(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/opt/homebrew/Cellar/ukar/1.24.0/libexec", true},
		{"/home" + "/linuxbrew/.linuxbrew/Cellar/ukar/1.24.0/libexec", true},
		{"/nix/store/abc-ukar-1.24.0", true},
		{"C:\\Users\\dev\\scoop\\apps\\ukar\\1.24.0", true},
		{"/Users/dev/Downloads/ukar-v1.24.0", false},
		{"/tmp/ukar-dist", false},
		{"/opt/miniforge3/envs/dev/libexec/ukar", true},
		{"/home" + "/ci/micromamba/envs/ukar/libexec/ukar", true},
		{"/tmp/project/.pixi/envs/default/libexec/ukar", true},
	}
	for _, tc := range cases {
		if got := IsPackageManagerManaged(tc.path); got != tc.want {
			t.Errorf("IsPackageManagerManaged(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestResolveBundleRoot_CondaLayoutsAndPrefixEnv(t *testing.T) {
	tmp := t.TempDir()
	// Windows-style Conda layout (no symlink): <prefix>/Library/bin/ukar-install.exe -> <prefix>/Library/libexec/ukar
	winBundle := filepath.Join(tmp, "Library", "libexec", "ukar")
	if err := os.MkdirAll(filepath.Join(winBundle, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(winBundle, "config"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, "Library", "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	writeFileHelper(t, filepath.Join(winBundle, "config", "mcp.json.template"), "{}")
	winBin := filepath.Join(tmp, "Library", "bin", "ukar-install.exe")
	writeFileHelper(t, winBin, "bin")

	want := winBundle
	if eval, err := filepath.EvalSymlinks(winBundle); err == nil {
		want = eval
	}
	if got := ResolveBundleRoot(winBin); got != want {
		t.Fatalf("ResolveBundleRoot(conda win) = %q, want %q", got, want)
	}

	// CONDA_PREFIX env var marks arbitrary custom env paths as managed.
	customEnv := filepath.Join(tmp, "custom-env")
	t.Setenv("CONDA_PREFIX", customEnv)
	if !IsPackageManagerManaged(filepath.Join(customEnv, "libexec", "ukar")) {
		t.Fatal("expected CONDA_PREFIX path to be marked package-manager managed")
	}
}

func TestRelocateInstall_OverwritesReadOnlyFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX chmod semantics")
	}
	src := t.TempDir()
	dest := filepath.Join(t.TempDir(), "install")
	if err := os.MkdirAll(filepath.Join(src, "config"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cfgFile := filepath.Join(src, "config", "mcp.json.template")
	writeFileHelper(t, cfgFile, "{\"v\":1}")
	if err := os.Chmod(cfgFile, 0444); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	if relocated, err := RelocateInstall(src, dest); err != nil || !relocated {
		t.Fatalf("first relocate failed: relocated=%v err=%v", relocated, err)
	}
	if err := os.Chmod(cfgFile, 0644); err != nil {
		t.Fatalf("chmod writable: %v", err)
	}
	writeFileHelper(t, cfgFile, "{\"v\":2}")
	if err := os.Chmod(cfgFile, 0444); err != nil {
		t.Fatalf("chmod ro again: %v", err)
	}
	if relocated, err := RelocateInstall(src, dest); err != nil || !relocated {
		t.Fatalf("second relocate failed: relocated=%v err=%v", relocated, err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "config", "mcp.json.template"))
	if err != nil {
		t.Fatalf("read dest: %v", err)
	}
	if string(got) != "{\"v\":2}" {
		t.Fatalf("got %q, want %q", string(got), "{\"v\":2}")
	}
}
