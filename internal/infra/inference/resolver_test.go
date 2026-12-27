package inference

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

func TestLoadAIConfig_OfficialFileValid(t *testing.T) {
	path := filepath.Join("..", "..", "..", "config", "ai-providers.yaml")
	cfg, err := LoadAIConfig(path)
	if err != nil {
		t.Fatalf("official config/ai-providers.yaml failed validation: %v", err)
	}
	if cfg.DefaultProvider == "" || len(cfg.Providers) < 3 || len(cfg.Roles) < 5 {
		t.Fatalf("unexpected config shape: %+v", cfg)
	}
}

func TestOpenAICompatInference_EnvKeyAndFailClosed(t *testing.T) {
	var gotAuth, gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = r.Body.Close()
		gotModel = "called"
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok-compat"}}]}`))
	}))
	defer srv.Close()

	prov := domaininference.ProviderConfig{
		Kind:      domaininference.ProviderOpenAICompat,
		BaseURL:   srv.URL,
		APIKeyEnv: "TEST_COMPAT_KEY",
	}

	// Missing API key env fails closed.
	t.Setenv("TEST_COMPAT_KEY", "")
	ad := NewOpenAICompatInference("openrouter", prov, "m1")
	if _, err := ad.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "hi"}); !errors.Is(err, domaininference.ErrNotConfigured) {
		t.Fatalf("missing key must fail closed with ErrNotConfigured, got %v", err)
	}

	// Present key sends Bearer header and succeeds.
	t.Setenv("TEST_COMPAT_KEY", "secret-123")
	out, err := ad.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "hi"})
	if err != nil || out != "ok-compat" || gotAuth != "Bearer secret-123" || gotModel != "called" {
		t.Fatalf("unexpected result out=%q auth=%q err=%v", out, gotAuth, err)
	}

	// Missing model fails closed.
	adNoModel := NewOpenAICompatInference("openrouter", prov, "")
	if _, err := adNoModel.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "hi"}); !errors.Is(err, domaininference.ErrNotConfigured) {
		t.Fatalf("missing model must fail closed with ErrNotConfigured, got %v", err)
	}
}

func TestCLIHeadlessInference_RunsDirectArgv(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-cli")
	script := "#!/bin/sh\necho \"args=$* stdin=$(cat)\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	prov := domaininference.ProviderConfig{
		Kind:      domaininference.ProviderCLIHeadless,
		Command:   bin,
		Args:      []string{"--headless"},
		ModelFlag: "--model",
	}
	ad := NewCLIHeadlessInference("agy-cli", prov, "m-cli")
	out, err := ad.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "hello"})
	if err != nil {
		t.Fatalf("cli_headless failed: %v", err)
	}
	if !strings.Contains(out, "--headless --model m-cli") || !strings.Contains(out, "stdin=hello") {
		t.Fatalf("unexpected cli output: %q", out)
	}
}

func TestSelectRole_FailClosedWhenUnconfigured(t *testing.T) {
	emptyCfg := filepath.Join(t.TempDir(), "empty.yaml")
	if err := os.WriteFile(emptyCfg, []byte("default_provider: ollama\nproviders:\n  ollama:\n    kind: ollama\n    base_url: http://127.0.0.1:1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("UKAR_AI_CONFIG_PATH", emptyCfg)
	t.Setenv("OLLAMA_SIMPLE_MODEL", "")
	t.Setenv("UKAR_AI_ROLE_SIMPLE_MODEL", "")
	inf := SelectRole(domaininference.RoleSimple)
	if _, err := inf.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "hi"}); !errors.Is(err, domaininference.ErrNotConfigured) {
		t.Fatalf("unconfigured role must fail closed with ErrNotConfigured, got %v", err)
	}
	if SelectRoleOrNil(domaininference.RoleSimple) != nil {
		t.Fatal("SelectRoleOrNil must return nil when unconfigured")
	}
}
