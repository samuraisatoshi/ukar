package inference

import (
	"errors"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

func TestAIConfig_Validate(t *testing.T) {
	badSecret := AIConfig{
		DefaultProvider: "openrouter",
		Providers: map[string]ProviderConfig{
			"openrouter": {Kind: ProviderOpenAICompat, BaseURL: "https://example.invalid/v1", APIKey: "sk-inline-secret"},
		},
	}
	if err := badSecret.Validate(); !errors.Is(err, ErrInlineSecret) {
		t.Fatalf("inline secret must fail with ErrInlineSecret, got %v", err)
	}

	badKind := AIConfig{
		DefaultProvider: "x",
		Providers:       map[string]ProviderConfig{"x": {Kind: "magic"}},
	}
	if err := badKind.Validate(); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("unknown kind must fail with ErrUnknownProvider, got %v", err)
	}

	badRef := AIConfig{
		DefaultProvider: "ollama",
		Providers:       map[string]ProviderConfig{"ollama": {Kind: ProviderOllama, BaseURL: "http://localhost:11434"}},
		Roles:           map[string]RoleConfig{RoleSimple: {Provider: "missing", Model: "m1"}},
	}
	if err := badRef.Validate(); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("undefined role provider must fail with ErrUnknownProvider, got %v", err)
	}

	badCLI := AIConfig{
		DefaultProvider: "cli",
		Providers:       map[string]ProviderConfig{"cli": {Kind: ProviderCLIHeadless}},
	}
	if err := badCLI.Validate(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("cli_headless without command must fail with ErrNotConfigured, got %v", err)
	}
}

func TestAIConfig_ResolveFailClosedAndOverrides(t *testing.T) {
	cfg := AIConfig{
		DefaultProvider: "local",
		Providers: map[string]ProviderConfig{
			"local": {Kind: ProviderOllama, BaseURL: "http://localhost:11434"},
			"compat": {
				Kind:      ProviderOpenAICompat,
				BaseURL:   "http://127.0.0.1:9999/v1",
				APIKeyEnv: "TEST_API_KEY",
			},
		},
		Roles: map[string]RoleConfig{
			RoleGrooming: {Provider: "local", Model: "model-a", Think: boolPtr(false)},
			RoleSimple:   {Provider: "local"},
		},
	}

	// Missing model fails closed — zero hardcoded fallback.
	if _, err := cfg.Resolve(RoleSimple, nil); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("missing model must fail closed with ErrNotConfigured, got %v", err)
	}

	// Empty config fails closed.
	if _, err := (AIConfig{}).Resolve(RoleSimple, nil); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty config must fail closed with ErrNotConfigured, got %v", err)
	}

	// Think=false honored from YAML.
	rr, err := cfg.Resolve(RoleGrooming, nil)
	if err != nil {
		t.Fatalf("resolve grooming failed: %v", err)
	}
	if rr.ProviderName != "local" || rr.Model != "model-a" || rr.Think == nil || *rr.Think {
		t.Fatalf("unexpected resolved role: %+v", rr)
	}

	// Env overrides win over YAML.
	env := map[string]string{
		"UKAR_AI_ROLE_GROOMING_PROVIDER": "compat",
		"UKAR_AI_ROLE_GROOMING_MODEL":    "model-b",
		"UKAR_AI_ROLE_GROOMING_THINK":    "true",
	}
	rr, err = cfg.Resolve(RoleGrooming, func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("resolve override failed: %v", err)
	}
	if rr.ProviderName != "compat" || rr.Model != "model-b" || rr.Think == nil || !*rr.Think {
		t.Fatalf("unexpected overridden role: %+v", rr)
	}

	// Unknown provider via env fails closed.
	if _, err := cfg.Resolve(RoleGrooming, func(k string) string {
		if k == "UKAR_AI_PROVIDER" {
			return "ghost"
		}
		return ""
	}); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("unknown provider must fail with ErrUnknownProvider, got %v", err)
	}
}

func TestAIConfig_MultiProtocolKindsAndProviderSwitch(t *testing.T) {
	cfg := AIConfig{
		DefaultProvider: "local",
		Providers: map[string]ProviderConfig{
			"local":        {Kind: ProviderOllama, BaseURL: "http://localhost:11434"},
			"ollama-cloud": {Kind: ProviderOllamaCloud, BaseURL: "https://ollama.com", APIKeyEnv: "OLLAMA_API_KEY", DefaultModel: "cloud-model"},
			"grok-bot":     {Kind: ProviderXAIResponses, BaseURL: "https://api.x.ai", APIKeyEnv: "XAI_API_KEY", DefaultModel: "grok-model"},
			"opencode-api": {Kind: ProviderOpenCodeZen, BaseURL: "https://opencode.ai/zen/v1", APIKeyEnv: "OPENCODE_API_KEY", Protocol: "auto", DefaultModel: "zen-model"},
			"gemini-api":   {Kind: ProviderGeminiAPI, BaseURL: "https://generativelanguage.googleapis.com", APIKeyEnv: "GEMINI_API_KEY", DefaultModel: "gem-model"},
			"grok-build":   {Kind: ProviderCLIHeadless, Command: "grok", PromptMode: "arg", SystemFlag: "--system-prompt", DefaultModel: "cli-model"},
		},
		Roles: map[string]RoleConfig{
			RoleReasoning: {Provider: "local", Model: "local-only-model"},
		},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid multi-protocol config, got %v", err)
	}

	// Switching UKAR_AI_PROVIDER prefers the new provider's DefaultModel over local-only-model.
	rr, err := cfg.Resolve(RoleReasoning, func(k string) string {
		if k == "UKAR_AI_PROVIDER" {
			return "grok-bot"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("resolve switched provider failed: %v", err)
	}
	if rr.ProviderName != "grok-bot" || rr.Model != "grok-model" {
		t.Fatalf("got (%s, %s), want (grok-bot, grok-model)", rr.ProviderName, rr.Model)
	}

	// Ollama Cloud URL override works.
	rr, err = cfg.Resolve(RoleReasoning, func(k string) string {
		switch k {
		case "UKAR_AI_PROVIDER":
			return "ollama-cloud"
		case "OLLAMA_CLOUD_URL":
			return "https://cloud.example.invalid"
		default:
			return ""
		}
	})
	if err != nil || rr.Provider.BaseURL != "https://cloud.example.invalid" || rr.Model != "cloud-model" {
		t.Fatalf("unexpected ollama-cloud resolve: %+v err=%v", rr, err)
	}

	// Invalid prompt_mode fails validation.
	badMode := AIConfig{
		Providers: map[string]ProviderConfig{"c": {Kind: ProviderCLIHeadless, Command: "agy", PromptMode: "pipe"}},
	}
	if err := badMode.Validate(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("invalid prompt_mode must fail with ErrNotConfigured, got %v", err)
	}

	// Invalid opencode_zen protocol fails validation.
	badProto := AIConfig{
		Providers: map[string]ProviderConfig{"z": {Kind: ProviderOpenCodeZen, Protocol: "grpc"}},
	}
	if err := badProto.Validate(); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("invalid protocol must fail with ErrUnknownProvider, got %v", err)
	}
}
