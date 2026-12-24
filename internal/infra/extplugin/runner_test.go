package extplugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

func writeFakePlugin(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-plugin")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckMinVersion(t *testing.T) {
	if err := domain.CheckMinVersion("1.1.0", "1.1.0"); err != nil {
		t.Fatalf("equal version rejected: %v", err)
	}
	if err := domain.CheckMinVersion("v1.2.3", "1.1.0"); err != nil {
		t.Fatalf("newer version rejected: %v", err)
	}
	if err := domain.CheckMinVersion("1.1.0-rc.1", "1.1.0"); err == nil {
		t.Fatal("prerelease must not satisfy stable floor")
	}
	if err := domain.CheckMinVersion("1.0.9", "1.1.0"); err == nil {
		t.Fatal("older version must be rejected")
	}
}

func TestExecRunner_LocateDoctorExport(t *testing.T) {
	desc := domain.PluginDescriptor{
		Name:             "sample",
		Binary:           "sample",
		EnvBin:           "UKAR_TEST_SAMPLE_BIN",
		MinVersion:       "1.1.0",
		RequiredFeatures: []string{"capabilities", "doctor", "export"},
		InstallHint:      "install sample",
	}

	// Not installed when missing from PATH and env.
	t.Setenv("UKAR_TEST_SAMPLE_BIN", "")
	r := NewExecRunner(func(string) (string, error) { return "", os.ErrNotExist })
	st := r.ProbeStatus(context.Background(), desc)
	if st.State != "not_installed" {
		t.Fatalf("missing state = %q, want not_installed", st.State)
	}

	// Valid executable returns installed and decodes doctor/export JSON.
	goodBin := writeFakePlugin(t, `
case "$*" in
  *capabilities*) echo '{"name":"sample","version":"1.2.0","transports":["stdio"],"features":["capabilities","doctor","export"]}' ;;
  *doctor*) echo '{"ok":true,"repo":"/tmp/r","checks":[{"name":"repo_dir","status":"ok","detail":"ok"}]}' ;;
  *export*) echo '{"schema_version":2,"repo":"/tmp/r","campaigns":["c1"],"rejections":[],"promotions":[],"spends":[]}' ;;
esac`)
	t.Setenv("UKAR_TEST_SAMPLE_BIN", goodBin)
	bin, err := r.Locate(context.Background(), desc)
	if err != nil {
		t.Fatalf("Locate failed: %v", err)
	}
	if bin.SHA256 == "" || bin.Capabilities.Version != "1.2.0" {
		t.Fatalf("unexpected binary metadata: %+v", bin)
	}
	doc, err := r.Doctor(context.Background(), bin.Path, "/tmp/r")
	if err != nil || !doc.OK || len(doc.Checks) != 1 {
		t.Fatalf("Doctor failed: %+v err=%v", doc, err)
	}
	exp, err := r.Export(context.Background(), bin.Path, "/tmp/r", domain.ExportOptions{Campaign: "c1"})
	if err != nil || exp.SchemaVersion != 2 || len(exp.Campaigns) != 1 {
		t.Fatalf("Export failed: %+v err=%v", exp, err)
	}

	// Missing required feature reports outdated.
	badFeat := writeFakePlugin(t, `echo '{"name":"sample","version":"1.2.0","features":["capabilities"]}'`)
	t.Setenv("UKAR_TEST_SAMPLE_BIN", badFeat)
	if st := r.ProbeStatus(context.Background(), desc); st.State != "outdated" {
		t.Fatalf("missing feature state = %q, want outdated", st.State)
	}

	// Broken capabilities output reports error (not outdated).
	brokenBin := writeFakePlugin(t, `echo 'not-json' && exit 1`)
	t.Setenv("UKAR_TEST_SAMPLE_BIN", brokenBin)
	if st := r.ProbeStatus(context.Background(), desc); st.State != "error" {
		t.Fatalf("broken probe state = %q, want error", st.State)
	}
}

type countingRunner struct {
	calls int
}

func (c *countingRunner) Locate(context.Context, domain.PluginDescriptor) (domain.Binary, error) {
	return domain.Binary{}, nil
}
func (c *countingRunner) ProbeStatus(_ context.Context, desc domain.PluginDescriptor) domain.PluginStatus {
	c.calls++
	return domain.PluginStatus{
		State:      "installed",
		MinVersion: desc.MinVersion,
		Version:    "1.1.0",
		Transports: []string{"stdio"},
		Features:   []string{"capabilities"},
	}
}
func (c *countingRunner) Doctor(context.Context, string, string) (domain.DoctorReport, error) {
	return domain.DoctorReport{}, nil
}
func (c *countingRunner) Export(context.Context, string, string, domain.ExportOptions) (domain.ExportPayload, error) {
	return domain.ExportPayload{}, nil
}

func TestCachedProber_HonorsTTL(t *testing.T) {
	cr := &countingRunner{}
	descs := []domain.PluginDescriptor{{Name: "sample", Binary: "sample", MinVersion: "1.1.0"}}
	cur := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	prober := NewCachedProber(cr, descs, 60*time.Second)
	prober.now = func() time.Time { return cur }

	if res := prober.ProbeAll(context.Background()); res["sample"].State != "installed" || cr.calls != 1 {
		t.Fatalf("first probe: calls=%d res=%+v", cr.calls, res)
	}
	first := prober.ProbeAll(context.Background())
	first["sample"].Transports[0] = "mutated"
	first["sample"].Features[0] = "mutated"
	cur = cur.Add(30 * time.Second)
	cached := prober.ProbeAll(context.Background())
	if cached["sample"].State != "installed" || cr.calls != 1 {
		t.Fatalf("cached probe should not re-run: calls=%d", cr.calls)
	}
	if cached["sample"].Transports[0] != "stdio" || cached["sample"].Features[0] != "capabilities" {
		t.Fatalf("cached slices must be deep-cloned: %+v", cached["sample"])
	}
	cur = cur.Add(31 * time.Second)
	if res := prober.ProbeAll(context.Background()); res["sample"].State != "installed" || cr.calls != 2 {
		t.Fatalf("expired probe should refresh: calls=%d", cr.calls)
	}
}

func TestLoadDescriptors_OfficialRegistry(t *testing.T) {
	descs, err := LoadDescriptors(filepath.Join("..", "..", "..", "config", "external-plugins.yaml"))
	if err != nil {
		t.Fatalf("LoadDescriptors failed: %v", err)
	}
	if len(descs) == 0 || descs[0].Name != "parabok" || len(descs[0].ContractIDs) != 3 {
		t.Fatalf("unexpected descriptors: %+v", descs)
	}
}
