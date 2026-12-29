package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type lookMapRunner struct {
	fakeRunner
	bins map[string]bool
}

func (r *lookMapRunner) LookPath(name string) bool { return r.bins[name] }

func stubLocalAIProbes(t *testing.T, ollamaOK, magnitudeOK bool) {
	t.Helper()
	prevO, prevM := ollamaResponds, magnitudeResponds
	ollamaResponds = func(time.Duration) bool { return ollamaOK }
	magnitudeResponds = func(time.Duration) bool { return magnitudeOK }
	t.Cleanup(func() {
		ollamaResponds = prevO
		magnitudeResponds = prevM
	})
}

func TestIsValidAIProvider(t *testing.T) {
	for _, id := range []string{"", "auto", "ollama", "magnitude", "antigravity", "grok-build", "grok-bot", "opencode-cli", "opencode-api", "ollama-cloud", "gemini-api", "claude-cli"} {
		if !IsValidAIProvider(id) {
			t.Fatalf("expected %q to be valid", id)
		}
	}
	if IsValidAIProvider("unknown-vendor") {
		t.Fatal("expected unknown-vendor to be invalid")
	}
}

func TestResolveAutoAIProvider_DegradedUsesHarnessCLIBeforeOllama(t *testing.T) {
	stubLocalAIProbes(t, false, false)
	t.Setenv("OLLAMA_API_KEY", "")
	t.Setenv("OPENCODE_API_KEY", "")
	t.Setenv("XAI_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	r := &lookMapRunner{bins: map[string]bool{"grok": true}}
	id, reason := ResolveAutoAIProvider(Config{}, r, true)
	if id != "grok-build" {
		t.Fatalf("got (%q, %q), want grok-build", id, reason)
	}

	t.Setenv("OPENCODE_API_KEY", "oc-test")
	id, reason = ResolveAutoAIProvider(Config{}, r, true)
	if id != "opencode-api" {
		t.Fatalf("got (%q, %q), want opencode-api", id, reason)
	}

	// Capable host with no local AI defaults to ollama when no key or CLI override applies.
	t.Setenv("OPENCODE_API_KEY", "")
	id, _ = ResolveAutoAIProvider(Config{}, &lookMapRunner{bins: map[string]bool{"ollama": true}}, false)
	if id != "ollama" {
		t.Fatalf("capable host got %q, want ollama", id)
	}
}

func TestWriteUserAIProvidersYAML_NeverEmbedsSecrets(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteUserAIProvidersYAML(dir, Config{
		AIProvider: "grok-bot",
		AIAPIKey:   "xai-must-never-appear-in-yaml",
	})
	if err != nil {
		t.Fatalf("WriteUserAIProvidersYAML: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read yaml: %v", err)
	}
	txt := string(raw)
	if !strings.Contains(txt, "default_provider: grok-bot") {
		t.Fatalf("expected default_provider: grok-bot, got:\n%s", txt)
	}
	if !strings.Contains(txt, `api_key_env: "XAI_API_KEY"`) {
		t.Fatalf("expected api_key_env: XAI_API_KEY, got:\n%s", txt)
	}
	if strings.Contains(txt, "xai-must-never-appear-in-yaml") {
		t.Fatal("literal API key must NEVER be written to ai-providers.yaml")
	}
	if filepath.Base(path) != "ai-providers.yaml" {
		t.Fatalf("unexpected filename: %s", path)
	}
}

func TestBuildPlan_DropsOllamaForNonOllamaProvider(t *testing.T) {
	r := &lookMapRunner{bins: map[string]bool{}}
	deps := BuildPlan(Config{AIProvider: "opencode-api"}, r)
	for _, d := range deps {
		if d.Key == DepOllama || d.Key == DepModels {
			t.Fatalf("non-Ollama provider must not schedule %s", d.Key)
		}
	}
}

func TestCheckAIProvider_RespectsSelectedProvider(t *testing.T) {
	stubLocalAIProbes(t, false, true)
	if got := checkAIProvider(Config{AIProvider: "magnitude"}, &lookMapRunner{}); !strings.Contains(got, "Magnitude") {
		t.Fatalf("unexpected magnitude check: %q", got)
	}
	if got := checkAIProvider(Config{AIProvider: "antigravity"}, &lookMapRunner{bins: map[string]bool{"agy": true}}); !strings.Contains(got, "agy") {
		t.Fatalf("unexpected antigravity check: %q", got)
	}
	t.Setenv("XAI_API_KEY", "")
	if got := checkAIProvider(Config{AIProvider: "grok-bot", AIAPIKey: "xai-set"}, &lookMapRunner{}); !strings.Contains(got, "XAI_API_KEY") {
		t.Fatalf("unexpected grok-bot check: %q", got)
	}
}

func TestWriteUserAIProvidersYAML_AppliesHeterogeneousRoleOverrides(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteUserAIProvidersYAML(dir, Config{
		AIProvider: "opencode-api",
		RoleOverrides: []string{
			"simple=opencode-api:kimi-k2.5",
			"reasoning=opencode-api:gpt-5-codex,think=false",
			"antagonist=grok-bot:grok-4",
			"embed=ollama-cloud:embeddinggemma",
		},
	})
	if err != nil {
		t.Fatalf("WriteUserAIProvidersYAML: %v", err)
	}
	raw, _ := os.ReadFile(path)
	txt := string(raw)
	for _, want := range []string{
		"simple:\n    provider: opencode-api\n    model: \"kimi-k2.5\"",
		"reasoning:\n    provider: opencode-api\n    model: \"gpt-5-codex\"\n    think: false",
		"antagonist:\n    provider: grok-bot\n    model: \"grok-4\"",
		"embed:\n    provider: ollama-cloud\n    model: \"embeddinggemma\"",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("expected %q in YAML; got:\n%s", want, txt)
		}
	}
}

func TestWriteUserAIProvidersYAML_GeminiUsesGeminiEmbedding001(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteUserAIProvidersYAML(dir, Config{AIProvider: "gemini-api"})
	if err != nil {
		t.Fatalf("WriteUserAIProvidersYAML: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read yaml: %v", err)
	}
	txt := string(raw)
	if strings.Contains(txt, "text-embedding-004") {
		t.Fatalf("retired text-embedding-004 must not appear in YAML:\n%s", txt)
	}
	if !strings.Contains(txt, "embed:\n    provider: gemini-api\n    model: \"gemini-embedding-001\"") {
		t.Fatalf("expected gemini-embedding-001 for embed role, got:\n%s", txt)
	}
}
