package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	infrainference "github.com/samuraisatoshi/ukar/internal/infra/inference"
)

func TestCmdAIConfigure_HeterogeneousMultiProviderAndKeyIsolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgPath := filepath.Join(home, ".ukar", "ai-providers.yaml")
	envPath := filepath.Join(home, ".ukar", "env")

	code := cmdAI([]string{
		"configure",
		"--config", cfgPath,
		"--default-provider", "opencode-api",
		"--role", "simple=opencode-api:model-a",
		"--role", "reasoning=opencode-api:model-b,think=false",
		"--role", "antagonist=grok-bot:model-c",
		"--role", "embed=ollama-cloud:model-d",
	})
	if code != 0 {
		t.Fatalf("ai configure exit=%d, want 0", code)
	}

	cfg, err := infrainference.LoadAIConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadAIConfig: %v", err)
	}
	if cfg.Roles["simple"].Provider != "opencode-api" || cfg.Roles["simple"].Model != "model-a" {
		t.Fatalf("unexpected simple role: %+v", cfg.Roles["simple"])
	}
	if cfg.Roles["reasoning"].Provider != "opencode-api" || cfg.Roles["reasoning"].Model != "model-b" || cfg.Roles["reasoning"].Think == nil || *cfg.Roles["reasoning"].Think {
		t.Fatalf("unexpected reasoning role: %+v", cfg.Roles["reasoning"])
	}
	if cfg.Roles["antagonist"].Provider != "grok-bot" || cfg.Roles["antagonist"].Model != "model-c" {
		t.Fatalf("unexpected antagonist role: %+v", cfg.Roles["antagonist"])
	}
	if cfg.Roles["embed"].Provider != "ollama-cloud" || cfg.Roles["embed"].Model != "model-d" {
		t.Fatalf("unexpected embed role: %+v", cfg.Roles["embed"])
	}

	// Reject inline secret in --json batch mode.
	badCode := cmdAI([]string{
		"configure",
		"--config", cfgPath,
		"--json", `{"providers":{"grok-bot":{"kind":"xai_responses","api_key":"secret-inline"}}}`,
	})
	if badCode == 0 {
		t.Fatal("expected non-zero exit when --json contains inline api_key")
	}

	// Write secret via stdin to ~/.ukar/env (0600).
	origStdin := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString("xai-secret-value\n")
	_ = w.Close()
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = origStdin })

	keyCode := cmdAI([]string{"set-key", "--config", cfgPath, "--provider", "grok-bot", "--api-key-stdin", "--env-file", envPath})
	if keyCode != 0 {
		t.Fatalf("ai set-key exit=%d, want 0", keyCode)
	}
	envRaw, _ := os.ReadFile(envPath)
	if !strings.Contains(string(envRaw), "XAI_API_KEY=xai-secret-value") {
		t.Fatalf("expected secret in env file, got %q", string(envRaw))
	}
	yamlRaw, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(yamlRaw), "xai-secret-value") {
		t.Fatal("secret must never be written into ai-providers.yaml")
	}
}
