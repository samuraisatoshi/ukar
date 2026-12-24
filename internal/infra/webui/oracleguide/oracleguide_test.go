package oracleguide

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestGuide(t *testing.T, dir, slug, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, slug+".md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write test guide: %v", err)
	}
}

func TestRenderSection_RendersRealMarkdownToHTML(t *testing.T) {
	dir := t.TempDir()
	writeTestGuide(t, dir, "acvc-native", "domain: governance\n\n## acvc-overview\n\nO ACVC rastreia hipóteses de experimentação via campanhas.\n\n## acvc-overview-example\n\n```\nacvc.seed\n```\n")
	r := &Reader{guidesDir: dir}

	html, err := r.RenderSection("acvc-native", "acvc-overview")
	if err != nil {
		t.Fatalf("RenderSection: %v", err)
	}
	if !strings.Contains(string(html), "<p>") || !strings.Contains(string(html), "ACVC rastreia hipóteses") {
		t.Errorf("RenderSection html = %q, want a <p> paragraph containing the guide prose", html)
	}
}

func TestRenderSection_RendersBulletsAndTables(t *testing.T) {
	dir := t.TempDir()
	writeTestGuide(t, dir, "skillforge-candidates", "domain: governance\n\n## skillforge-candidate-list-parameters\n\n| Name | Type |\n|------|------|\n| status | string |\n\n- item um\n- item dois\n")
	r := &Reader{guidesDir: dir}

	html, err := r.RenderSection("skillforge-candidates", "skillforge-candidate-list-parameters")
	if err != nil {
		t.Fatalf("RenderSection: %v", err)
	}
	if !strings.Contains(string(html), "<table>") {
		t.Errorf("RenderSection html = %q, want a rendered <table>", html)
	}
	if !strings.Contains(string(html), "<ul>") || !strings.Contains(string(html), "<li>") {
		t.Errorf("RenderSection html = %q, want a rendered <ul>/<li> list", html)
	}
}

func TestRenderSection_UnknownGuide_ErrorsWithContext(t *testing.T) {
	r := &Reader{guidesDir: t.TempDir()}

	_, err := r.RenderSection("does-not-exist", "overview")
	if err == nil {
		t.Fatal("RenderSection: want error for missing guide, got nil")
	}
	if !strings.Contains(err.Error(), "does-not-exist") {
		t.Errorf("RenderSection error = %q, want it to name the missing guide", err)
	}
}

func TestRenderSection_UnknownSection_ErrorsWithContext(t *testing.T) {
	dir := t.TempDir()
	writeTestGuide(t, dir, "workspace", "domain: governance\n\n## workspace-overview\n\nTexto.\n")
	r := &Reader{guidesDir: dir}

	_, err := r.RenderSection("workspace", "section-que-nao-existe")
	if err == nil {
		t.Fatal("RenderSection: want error for missing section, got nil")
	}
	if !strings.Contains(err.Error(), "section-que-nao-existe") {
		t.Errorf("RenderSection error = %q, want it to name the missing section", err)
	}
}

func TestNewReader_ResolvesFromEnv(t *testing.T) {
	t.Setenv("UKAR_ORACLE_GUIDES_PATH", "/tmp/example-guides")
	r := NewReader()
	if r.guidesDir != "/tmp/example-guides" {
		t.Errorf("NewReader guidesDir = %q, want /tmp/example-guides", r.guidesDir)
	}
}

func TestExecutableRelativeGuidesDir_FindsPackagedLayout(t *testing.T) {
	// Mirrors scripts/package.sh: binary at <pkg>/bin/ukar-core, guides at
	// <pkg>/docs/oracle-guides -- the layout a launchd/systemd-launched
	// binary must find without any cwd or REPO_ROOT guarantee.
	pkgDir := t.TempDir()
	guidesDir := filepath.Join(pkgDir, "docs", "oracle-guides")
	if err := os.MkdirAll(guidesDir, 0o755); err != nil {
		t.Fatalf("mkdir guides dir: %v", err)
	}
	exePath := filepath.Join(pkgDir, "bin", "ukar-core")

	got := executableRelativeGuidesDir(exePath)
	want, err := filepath.EvalSymlinks(guidesDir)
	if err != nil {
		t.Fatalf("resolve want: %v", err)
	}
	gotResolved, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatalf("resolve got (%q): %v", got, err)
	}
	if gotResolved != want {
		t.Errorf("executableRelativeGuidesDir(%q) = %q, want %q", exePath, got, want)
	}
}

func TestExecutableRelativeGuidesDir_EmptyWhenMissing(t *testing.T) {
	pkgDir := t.TempDir() // no docs/oracle-guides under it
	exePath := filepath.Join(pkgDir, "bin", "ukar-core")

	if got := executableRelativeGuidesDir(exePath); got != "" {
		t.Errorf("executableRelativeGuidesDir(%q) = %q, want \"\" (no such dir)", exePath, got)
	}
}
