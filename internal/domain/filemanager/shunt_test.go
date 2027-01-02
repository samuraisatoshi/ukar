package filemanager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeLinesFile(t *testing.T, dir, name string, count int, trailingNewline bool) string {
	t.Helper()
	p := filepath.Join(dir, name)
	lines := make([]string, count)
	for i := range lines {
		lines[i] = "line content"
	}
	content := strings.Join(lines, "\n")
	if trailingNewline && count > 0 {
		content += "\n"
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckLargeUnboundedRead(t *testing.T) {
	dir := t.TempDir()
	small := writeLinesFile(t, dir, "small.txt", 350, true)
	large := writeLinesFile(t, dir, "large.txt", 351, false)
	empty := writeLinesFile(t, dir, "empty.txt", 0, false)
	cfg := ShuntConfig{Mode: "block", MinLines: DefaultShuntMinLines}

	if d, err := CheckLargeUnboundedRead(empty, 0, 0, cfg); err != nil || d.Blocked {
		t.Fatalf("empty file blocked=%v err=%v", d.Blocked, err)
	}
	if d, err := CheckLargeUnboundedRead(small, 0, 0, cfg); err != nil || d.Blocked || d.Lines != 350 {
		t.Fatalf("small file decision=%+v err=%v", d, err)
	}
	d, err := CheckLargeUnboundedRead(large, 0, 0, cfg)
	if err != nil || !d.Blocked || d.Lines != 351 {
		t.Fatalf("large unbounded decision=%+v err=%v", d, err)
	}
	if !strings.Contains(d.Message, "doc_summarize") || !strings.Contains(d.Message, "file_read-section") {
		t.Fatalf("unexpected shunt message: %s", d.Message)
	}
	if d, err := CheckLargeUnboundedRead(large, 1, 50, cfg); err != nil || d.Blocked {
		t.Fatalf("ranged read blocked=%v err=%v", d.Blocked, err)
	}
	if d, err := CheckLargeUnboundedRead(large, 0, 0, ShuntConfig{Mode: "warn", MinLines: 350}); err != nil || d.Blocked {
		t.Fatalf("warn mode blocked=%v err=%v", d.Blocked, err)
	}
	if d, err := CheckLargeUnboundedRead(large, 0, 0, ShuntConfig{Mode: "off", MinLines: 350}); err != nil || d.Blocked {
		t.Fatalf("off mode blocked=%v err=%v", d.Blocked, err)
	}
	if d, err := CheckLargeUnboundedRead(filepath.Join(dir, "missing.txt"), 0, 0, cfg); err != nil || d.Blocked {
		t.Fatalf("missing file blocked=%v err=%v", d.Blocked, err)
	}
}

func TestShuntConfigFromEnv(t *testing.T) {
	t.Setenv("UKAR_SHUNT_MODE", "")
	t.Setenv("UKAR_SHUNT_MIN_LINES", "")
	t.Setenv("UKAR_RECOVERY_MODE", "")
	cfg := ShuntConfigFromEnv()
	if cfg.Mode != "block" || cfg.MinLines != 350 {
		t.Fatalf("default cfg=%+v", cfg)
	}
	t.Setenv("UKAR_SHUNT_MODE", "warn")
	t.Setenv("UKAR_SHUNT_MIN_LINES", "120")
	cfg = ShuntConfigFromEnv()
	if cfg.Mode != "warn" || cfg.MinLines != 120 {
		t.Fatalf("custom cfg=%+v", cfg)
	}
	t.Setenv("UKAR_RECOVERY_MODE", "1")
	cfg = ShuntConfigFromEnv()
	if cfg.Mode != "off" {
		t.Fatalf("recovery mode cfg=%+v", cfg)
	}
}
