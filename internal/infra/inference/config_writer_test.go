package inference

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

func TestParseRoleSpec_SupportsColonsAndOptions(t *testing.T) {
	role, rc, err := ParseRoleSpec("reasoning=ollama-cloud:model-a:31b,think=false,num_ctx=4096")
	if err != nil {
		t.Fatalf("ParseRoleSpec failed: %v", err)
	}
	if role != "reasoning" || rc.Provider != "ollama-cloud" || rc.Model != "model-a:31b" {
		t.Fatalf("unexpected parse: role=%q rc=%+v", role, rc)
	}
	if rc.Think == nil || *rc.Think || rc.NumCtx != 4096 {
		t.Fatalf("unexpected options: %+v", rc)
	}
	if _, _, err := ParseRoleSpec("badrole=opencode-api:m1"); err == nil {
		t.Fatal("expected error for unknown role")
	}
	if _, _, err := ParseRoleSpec("simple=missing-colon"); err == nil {
		t.Fatal("expected error for missing colon")
	}
}

func TestSaveAIConfig_AndUpsertEnvSecret_HeterogeneousMatrix(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgPath := filepath.Join(home, ".ukar", "ai-providers.yaml")
	envPath := filepath.Join(home, ".ukar", "env")

	if err := os.MkdirAll(filepath.Dir(envPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(envPath, []byte("UKAR_PG_DSN=postgres://u@localhost/db\nUKAR_AI_PROVIDER=ollama\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := seedBuiltInProviders()
	cfg.DefaultProvider = "opencode-api"
	cfg.Roles["simple"] = domaininference.RoleConfig{Provider: "opencode-api", Model: "model-a"}
	cfg.Roles["reasoning"] = domaininference.RoleConfig{Provider: "opencode-api", Model: "model-b"}
	cfg.Roles["antagonist"] = domaininference.RoleConfig{Provider: "grok-bot", Model: "model-c"}
	cfg.Roles["embed"] = domaininference.RoleConfig{Provider: "ollama-cloud", Model: "model-d"}

	if err := SaveAIConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveAIConfig: %v", err)
	}
	envRaw, _ := os.ReadFile(envPath)
	envTxt := string(envRaw)
	if strings.Contains(envTxt, "UKAR_AI_PROVIDER=") {
		t.Fatalf("SaveAIConfig must strip stale global UKAR_AI_PROVIDER pin, got:\n%s", envTxt)
	}
	if !strings.Contains(envTxt, "UKAR_AI_PROVIDERS_PATH="+cfgPath) {
		t.Fatalf("SaveAIConfig must persist UKAR_AI_PROVIDERS_PATH, got:\n%s", envTxt)
	}

	if err := UpsertEnvSecret(envPath, "XAI_API_KEY", "xai-test-secret"); err != nil {
		t.Fatalf("UpsertEnvSecret: %v", err)
	}
	info, _ := os.Stat(envPath)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("env perms = %v, want 0600", info.Mode().Perm())
	}

	// Inline secret rejected.
	bad := seedBuiltInProviders()
	p := bad.Providers["grok-bot"]
	p.APIKey = "inline-forbidden"
	bad.Providers["grok-bot"] = p
	if err := SaveAIConfig(cfgPath, bad); !errors.Is(err, domaininference.ErrInlineSecret) {
		t.Fatalf("expected ErrInlineSecret, got %v", err)
	}

	// Heterogeneous runtime routing: even when OLLAMA_URL is set, select.go honors per-role providers!
	t.Setenv("UKAR_AI_PROVIDERS_PATH", cfgPath)
	t.Setenv("UKAR_AI_PROVIDER", "")
	t.Setenv("OLLAMA_URL", "http://127.0.0.1:1")
	t.Setenv("OPENCODE_API_KEY", "oc-k")
	t.Setenv("XAI_API_KEY", "xai-k")
	t.Setenv("OLLAMA_API_KEY", "ol-k")

	simple := SelectCompleter()
	if _, ok := simple.(*OpenCodeZenInference); !ok {
		t.Fatalf("simple got %T, want *OpenCodeZenInference", simple)
	}
	reasoner := SelectReasoner()
	if _, ok := reasoner.(*OpenCodeZenInference); !ok {
		t.Fatalf("reasoning got %T, want *OpenCodeZenInference", reasoner)
	}
	rSimple, _ := ResolveRole(domaininference.RoleSimple)
	rReason, _ := ResolveRole(domaininference.RoleReasoning)
	rAntag, _ := ResolveRole(domaininference.RoleAntagonist)
	rEmbed, _ := ResolveRole(domaininference.RoleEmbed)
	if rSimple.ProviderName != "opencode-api" || rSimple.Model != "model-a" ||
		rReason.ProviderName != "opencode-api" || rReason.Model != "model-b" ||
		rAntag.ProviderName != "grok-bot" || rAntag.Model != "model-c" ||
		rEmbed.ProviderName != "ollama-cloud" || rEmbed.Model != "model-d" {
		t.Fatalf("heterogeneous matrix mismatch: simple=%+v reason=%+v antag=%+v embed=%+v", rSimple, rReason, rAntag, rEmbed)
	}

	// ProbeAllActiveProviders reports every active provider.
	h := ProbeAllActiveProviders(context.Background())
	if h.Status != "ok" || !strings.Contains(h.Detail, "opencode-api=ok") || !strings.Contains(h.Detail, "grok-bot=ok") || !strings.Contains(h.Detail, "ollama-cloud=ok") {
		t.Fatalf("unexpected multi-provider health: %+v", h)
	}
	if UsesLocalOllama() {
		t.Fatal("UsesLocalOllama must be false when no role uses local ollama")
	}
}
