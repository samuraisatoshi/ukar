package fsconfine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func contains(list []string, want string) bool {
	for _, p := range list {
		if p == want {
			return true
		}
	}
	return false
}

func TestScratchRoots_Off(t *testing.T) {
	for _, v := range []string{"off", "OFF", " Off "} {
		roots, err := ScratchRoots(v, t.TempDir())
		if err != nil || len(roots) != 0 {
			t.Errorf("env %q: want no roots and no error, got %v, %v", v, roots, err)
		}
	}
}

func TestScratchRoots_DefaultsHoldTheOSTempFolder(t *testing.T) {
	tempDir := t.TempDir()
	roots, err := ScratchRoots("", tempDir)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(roots, filepath.Clean(tempDir)) {
		t.Errorf("the OS temp folder %q must be a root, got %v", tempDir, roots)
	}
	if _, err := os.Stat("/tmp"); err == nil && !contains(roots, "/tmp") {
		t.Errorf("/tmp exists and must be a root, got %v", roots)
	}
}

func TestScratchRoots_DefaultsSkipAFolderThatDoesNotExist(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-folder")
	roots, err := ScratchRoots("", missing)
	if err != nil {
		t.Fatal(err)
	}
	if contains(roots, missing) {
		t.Errorf("a missing folder must not be a root, got %v", roots)
	}
	if roots, err = ScratchRoots("", ""); err != nil {
		t.Fatalf("an empty temp folder must not fail: %v", err)
	}
	for _, r := range roots {
		if r == "" || r == "." {
			t.Errorf("an empty temp folder must not give the root %q", r)
		}
	}
}

func TestScratchRoots_LinkKeepsBothNames(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	link := filepath.Join(base, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	roots, err := ScratchRoots("", link)
	if err != nil {
		t.Fatal(err)
	}
	realResolved, _ := filepath.EvalSymlinks(real)
	if !contains(roots, link) || !contains(roots, realResolved) {
		t.Errorf("both the link %q and the real path %q must be roots, got %v", link, realResolved, roots)
	}
}

func TestScratchRoots_ListReplacesTheDefaults(t *testing.T) {
	a := t.TempDir()
	b := filepath.Join(t.TempDir(), "not-created-yet")
	roots, err := ScratchRoots(a+" , "+b+",", "/should/not/matter")
	if err != nil {
		t.Fatal(err)
	}
	if !contains(roots, filepath.Clean(a)) || !contains(roots, b) {
		t.Errorf("the listed folders must be roots, got %v", roots)
	}
	if contains(roots, "/tmp") && a != "/tmp" {
		t.Errorf("a list must replace the defaults, got %v", roots)
	}
}

func TestScratchRoots_ListDropsDuplicates(t *testing.T) {
	a := t.TempDir()
	roots, err := ScratchRoots(a+","+a+"/.", "")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, r := range roots {
		seen[r]++
		if seen[r] > 1 {
			t.Errorf("root %q appears twice in %v", r, roots)
		}
	}
}

func TestScratchRoots_BadListIsAnError(t *testing.T) {
	cases := map[string]string{
		"relative entry": "/tmp,relative/dir",
		"only commas":    " , ,",
	}
	for name, env := range cases {
		roots, err := ScratchRoots(env, t.TempDir())
		if err == nil {
			t.Errorf("%s: want an error, got roots %v", name, roots)
			continue
		}
		if !strings.Contains(err.Error(), EnvScratchRoots) {
			t.Errorf("%s: the error must name the env var, got %q", name, err)
		}
	}
	_, err := ScratchRoots("/tmp,relative/dir", "")
	if err == nil || !strings.Contains(err.Error(), "relative/dir") {
		t.Errorf("the error must name the bad entry, got %v", err)
	}
}

func TestScratchRoots_RootsLetConfinementReachAScratchFile(t *testing.T) {
	ws := t.TempDir()
	scratch := t.TempDir()
	file := filepath.Join(scratch, "scratchpad", "notes.txt")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve([]string{ws}, file); err == nil {
		t.Fatal("without scratch roots the file tools must refuse the scratch file")
	}
	scratchRoots, err := ScratchRoots("", scratch)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Resolve(append([]string{ws}, scratchRoots...), file)
	if err != nil {
		t.Fatalf("with scratch roots the file tools must reach the scratch file: %v", err)
	}
	if got != file {
		t.Errorf("want %q, got %q", file, got)
	}
}

func TestScratchRoots_LinkOutOfTheScratchRootIsStillRefused(t *testing.T) {
	ws := t.TempDir()
	scratch := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(scratch, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	scratchRoots, err := ScratchRoots(scratch, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(append([]string{ws}, scratchRoots...), filepath.Join(link, "secret.txt")); err == nil {
		t.Fatal("a link inside the scratch root that leaves every root must be refused")
	}
}
