package ukarconfig_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ukarconfig"
	infra "github.com/samuraisatoshi/ukar/internal/infra/ukarconfig"
)

func TestYAMLConfigRepo_RoundTripKeepsDocSummaryAllowCloudTrue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg", "ukar-config.yaml")
	repo := infra.NewYAMLConfigRepo(path)
	cfg := domain.Defaults()
	if err := cfg.Set("docsummary_allow_cloud", "true"); err != nil {
		t.Fatalf("Set error: %v", err)
	}
	if err := repo.Save(cfg); err != nil {
		t.Fatalf("Save error: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if !strings.Contains(string(raw), "docsummary_allow_cloud: true") {
		t.Fatalf("saved YAML lacks the key with value true:\n%s", raw)
	}
	got, err := infra.NewYAMLConfigRepo(path).Load()
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if !got.DocSummaryAllowCloud {
		t.Fatal("Load after Save returned DocSummaryAllowCloud = false, want true")
	}
	v, err := got.Get("docsummary_allow_cloud")
	if err != nil || v != "true" {
		t.Fatalf("Get after Load = %q, %v; want \"true\", nil", v, err)
	}
}

func TestYAMLConfigRepo_RoundTripKeepsDocSummaryAllowCloudFalse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ukar-config.yaml")
	repo := infra.NewYAMLConfigRepo(path)
	cfg := domain.Defaults()
	cfg.DocSummaryAllowCloud = true
	if err := cfg.Set("docsummary_allow_cloud", "false"); err != nil {
		t.Fatalf("Set error: %v", err)
	}
	if err := repo.Save(cfg); err != nil {
		t.Fatalf("Save error: %v", err)
	}
	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if got.DocSummaryAllowCloud {
		t.Fatal("Load after Save returned DocSummaryAllowCloud = true, want false")
	}
}

func TestYAMLConfigRepo_FileWithoutKeyLoadsDocSummaryAllowCloudFalse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ukar-config.yaml")
	old := "ollama_url: http://example.test:11434\nrag_enabled: false\nmax_context_tokens: 1234\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	got, err := infra.NewYAMLConfigRepo(path).Load()
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if got.DocSummaryAllowCloud {
		t.Fatal("file without the key loaded DocSummaryAllowCloud = true, want false")
	}
	if got.OllamaURL != "http://example.test:11434" || got.RAGEnabled || got.MaxContextTokens != 1234 {
		t.Fatalf("existing keys were not loaded from the file: %+v", got)
	}
}

func TestYAMLConfigRepo_MissingFileLoadsDocSummaryAllowCloudFalse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.yaml")
	got, err := infra.NewYAMLConfigRepo(path).Load()
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if got.DocSummaryAllowCloud {
		t.Fatal("missing file loaded DocSummaryAllowCloud = true, want false")
	}
}

func TestYAMLConfigRepo_FileWithKeyTrueLoadsTrue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ukar-config.yaml")
	if err := os.WriteFile(path, []byte("docsummary_allow_cloud: true\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	got, err := infra.NewYAMLConfigRepo(path).Load()
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if !got.DocSummaryAllowCloud {
		t.Fatal("file with key true loaded DocSummaryAllowCloud = false, want true")
	}
}

func TestYAMLConfigRepo_SavePreservesExtraSections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ukar.yaml")
	initial := "ollama:\n  url: http://localhost:11434\nkanban:\n  minTransitionIntervalSecs: 5\ninteraction:\n  verbosity: concise\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	repo := infra.NewYAMLConfigRepo(path)
	cfg, err := repo.Load()
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if err := cfg.Set("default_model", "test-model:1b"); err != nil {
		t.Fatalf("Set error: %v", err)
	}
	if err := repo.Save(cfg); err != nil {
		t.Fatalf("Save error: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	text := string(raw)
	for _, want := range []string{"default_model: test-model:1b", "kanban:", "minTransitionIntervalSecs: 5", "interaction:", "verbosity: concise"} {
		if !strings.Contains(text, want) {
			t.Fatalf("saved YAML dropped %q:\n%s", want, text)
		}
	}
}
