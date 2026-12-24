package tlcrs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeStub writes a fake tlc-rs. It answers -h with a release line and runs body for any other call.
func writeStub(t *testing.T, version, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tlc-rs")
	script := "#!/bin/sh\nif [ \"$1\" = \"-h\" ]; then\n  echo 'tlc-rs agent help'\n  echo 'seal: sha256:00 topic:general release:tlc-rs " + version + "'\n  exit 0\nfi\n" + body + "\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	return p
}

func failLookPath(t *testing.T) LookPathFunc {
	return func(string) (string, error) {
		t.Helper()
		t.Error("PATH lookup must not run when the env var is set")
		return "", errors.New("unexpected")
	}
}

func TestLocate_EnvPathWinsOverPATH(t *testing.T) {
	stub := writeStub(t, "0.1.0", "exit 0")
	bin, err := Locate(stub, failLookPath(t), "0.1.0")
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if bin.Path != stub || bin.Info.Version != "0.1.0" || bin.Info.Name != EngineName {
		t.Fatalf("binary = %+v", bin)
	}
}

func TestLocate_ReportsSHA256OfTheBinary(t *testing.T) {
	stub := writeStub(t, "0.1.0", "exit 0")
	raw, err := os.ReadFile(stub)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	bin, err := Locate(stub, failLookPath(t), "0.1.0")
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if bin.Info.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha256 = %s, want %s", bin.Info.SHA256, hex.EncodeToString(sum[:]))
	}
}

func TestLocate_UsesPATHWhenEnvIsEmpty(t *testing.T) {
	stub := writeStub(t, "0.1.0", "exit 0")
	look := func(name string) (string, error) {
		if name != "tlc-rs" {
			t.Errorf("looked up %q, want tlc-rs", name)
		}
		return stub, nil
	}
	bin, err := Locate("", look, "0.1.0")
	if err != nil || bin.Path != stub {
		t.Fatalf("Locate = %+v, %v", bin, err)
	}
}

func TestLocate_MissingBinaryNamesTheInstall(t *testing.T) {
	look := func(string) (string, error) { return "", exec.ErrNotFound }
	_, err := Locate("", look, "0.1.0")
	if err == nil {
		t.Fatal("expected an error for a missing binary")
	}
	for _, want := range []string{"brew install samuraisatoshi/tap/tlc-rs", EnvBin} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q must name %q", err, want)
		}
	}
}

func TestLocate_RelativeEnvPathIsRefused(t *testing.T) {
	_, err := Locate("bin/tlc-rs", failLookPath(t), "0.1.0")
	if err == nil || !strings.Contains(err.Error(), EnvBin) {
		t.Fatalf("error = %v, want it to name %s", err, EnvBin)
	}
}

func TestLocate_EnvPathThatIsNotAFileIsRefused(t *testing.T) {
	_, err := Locate(filepath.Join(t.TempDir(), "missing"), failLookPath(t), "0.1.0")
	if err == nil || !strings.Contains(err.Error(), EnvBin) {
		t.Fatalf("error = %v, want it to name %s", err, EnvBin)
	}
	_, err = Locate(t.TempDir(), failLookPath(t), "0.1.0")
	if err == nil {
		t.Fatal("a directory must be refused")
	}
}

// TestLocate_VersionOlderThanTheMinimumIsRefused: 0.2.1 (the old pin), a prerelease of the
// minimum and a malformed version are refused, and the error names the upgrade command.
func TestLocate_VersionOlderThanTheMinimumIsRefused(t *testing.T) {
	for _, v := range []string{"0.2.1", "0.2.99", "0.3.0-rc1", "0.3", "abc"} {
		stub := writeStub(t, v, "exit 0")
		_, err := Locate(stub, failLookPath(t), MinVersion)
		if err == nil {
			t.Errorf("version %s: expected an error", v)
			continue
		}
		for _, want := range []string{v, MinVersion, "brew upgrade tlc-rs"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("version %s: error %q must contain %q", v, err, want)
			}
		}
	}
}

// TestLocate_MinimumAndLaterVersionsAreAccepted: the minimum and each later release pass.
func TestLocate_MinimumAndLaterVersionsAreAccepted(t *testing.T) {
	for _, v := range []string{MinVersion, "0.3.1", "0.10.0", "1.0.0", "v0.4.0", "0.3.0+build.7"} {
		stub := writeStub(t, v, "exit 0")
		bin, err := Locate(stub, failLookPath(t), MinVersion)
		if err != nil {
			t.Errorf("version %s: %v", v, err)
			continue
		}
		if bin.Info.Version != v {
			t.Errorf("version %s: reported %s", v, bin.Info.Version)
		}
	}
}

func TestLocate_BinaryWithoutReleaseLineIsRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho hello\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Locate(p, failLookPath(t), "0.1.0")
	if err == nil || !strings.Contains(err.Error(), "not a tlc-rs binary") {
		t.Fatalf("error = %v, want not a tlc-rs binary", err)
	}
}
