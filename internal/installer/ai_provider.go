package installer

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// AIProviderOption describes one selectable AI inference backend in the installer.
type AIProviderOption struct {
	ID           string // canonical ID written to UKAR_AI_PROVIDER and default_provider
	Category     string // "local" | "cli" | "api"
	Label        string
	Detail       string
	Kind         string // matches domain/inference ProviderKind
	BaseURL      string
	APIKeyEnv    string // env var name for API-key providers (never literal secrets)
	CLIBinary    string // executable name for cli_headless providers
	DefaultModel string
	Embeds       bool // true if this provider can also serve roles.embed
}

// AIProviderOptions returns the ordered catalog offered by installers and --ai-provider.
// Priority cloud/harness options requested for no-GPU / low-resource hosts appear clearly
// alongside local Ollama and Magnitude.
func AIProviderOptions() []AIProviderOption {
	return []AIProviderOption{
		{
			ID:           "ollama",
			Category:     "local",
			Label:        "Local Ollama",
			Detail:       "Default on GPU/high-RAM hosts. Runs local models at http://localhost:11434.",
			Kind:         "ollama",
			BaseURL:      "http://localhost:11434",
			DefaultModel: "gemma4:12b-mlx",
			Embeds:       true,
		},
		{
			ID:           "magnitude",
			Category:     "local",
			Label:        "Local Magnitude",
			Detail:       "OpenAI-compatible local server at http://127.0.0.1:10100/inference/v1.",
			Kind:         "openai_compat",
			BaseURL:      "http://127.0.0.1:10100/inference/v1",
			DefaultModel: "default",
			Embeds:       true,
		},
		{
			ID:           "antigravity",
			Category:     "cli",
			Label:        "Antigravity CLI (agy)",
			Detail:       "Harness CLI headless mode — no local GPU required.",
			Kind:         "cli_headless",
			CLIBinary:    "agy",
			DefaultModel: "default",
		},
		{
			ID:           "grok-build",
			Category:     "cli",
			Label:        "Grok Build CLI (grok)",
			Detail:       "Harness CLI headless mode — no local GPU required.",
			Kind:         "cli_headless",
			CLIBinary:    "grok",
			DefaultModel: "grok-4",
		},
		{
			ID:           "opencode-cli",
			Category:     "cli",
			Label:        "OpenCode CLI (opencode)",
			Detail:       "Harness CLI headless mode — no local GPU required.",
			Kind:         "cli_headless",
			CLIBinary:    "opencode",
			DefaultModel: "opencode/big-pickle",
		},
		{
			ID:           "claude-cli",
			Category:     "cli",
			Label:        "Claude Code CLI (claude)",
			Detail:       "Harness CLI headless mode — no local GPU required.",
			Kind:         "cli_headless",
			CLIBinary:    "claude",
			DefaultModel: "default",
		},
		{
			ID:           "ollama-cloud",
			Category:     "api",
			Label:        "Ollama Cloud API",
			Detail:       "Native Ollama /api/chat + /api/embed with OLLAMA_API_KEY (https://ollama.com).",
			Kind:         "ollama_cloud",
			BaseURL:      "https://ollama.com",
			APIKeyEnv:    "OLLAMA_API_KEY",
			DefaultModel: "gemma4:31b",
			Embeds:       true,
		},
		{
			ID:           "opencode-api",
			Category:     "api",
			Label:        "OpenCode API (Zen)",
			Detail:       "Native multi-protocol OpenCode Zen router with OPENCODE_API_KEY.",
			Kind:         "opencode_zen",
			BaseURL:      "https://opencode.ai/zen/v1",
			APIKeyEnv:    "OPENCODE_API_KEY",
			DefaultModel: "kimi-k2.5",
		},
		{
			ID:           "grok-bot",
			Category:     "api",
			Label:        "Grok Bot / xAI API",
			Detail:       "Native xAI Responses API (/v1/responses) with XAI_API_KEY.",
			Kind:         "xai_responses",
			BaseURL:      "https://api.x.ai",
			APIKeyEnv:    "XAI_API_KEY",
			DefaultModel: "grok-4",
		},
		{
			ID:           "gemini-api",
			Category:     "api",
			Label:        "Antigravity / Gemini API",
			Detail:       "Native Gemini generateContent + embedContent with GEMINI_API_KEY.",
			Kind:         "gemini_api",
			BaseURL:      "https://generativelanguage.googleapis.com",
			APIKeyEnv:    "GEMINI_API_KEY",
			DefaultModel: "gemini-2.5-flash",
			Embeds:       true,
		},
	}
}

// FindAIProvider looks up an option by canonical ID (case-insensitive).
func FindAIProvider(id string) (AIProviderOption, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, opt := range AIProviderOptions() {
		if opt.ID == norm {
			return opt, true
		}
	}
	return AIProviderOption{}, false
}

// IsValidAIProvider reports whether id is "" / "auto" or a known AI provider ID.
func IsValidAIProvider(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	if norm == "" || norm == "auto" {
		return true
	}
	_, ok := FindAIProvider(norm)
	return ok
}

// magnitudeResponds probes Magnitude's local OpenAI-compatible /models endpoint.
var magnitudeResponds = func(timeout time.Duration) bool {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("MAGNITUDE_URL")), "/")
	if base == "" {
		base = "http://127.0.0.1:10100/inference/v1"
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(base + "/models")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// DetectAvailableLocalAI returns "ollama" or "magnitude" when already responding locally, else "".
func DetectAvailableLocalAI(_ Runner) string {
	if ollamaResponds(time.Second) {
		return "ollama"
	}
	if magnitudeResponds(time.Second) {
		return "magnitude"
	}
	return ""
}

// ResolveAutoAIProvider selects the safest provider for unattended (--yes) installs
// without forcing local Ollama onto low-resource / no-GPU hosts.
func ResolveAutoAIProvider(cfg Config, r Runner, degraded bool) (provider string, reason string) {
	if p := strings.ToLower(strings.TrimSpace(cfg.AIProvider)); p != "" && p != "auto" {
		return p, "explicit --ai-provider"
	}
	if ollamaResponds(time.Second) && !degraded {
		return "ollama", "local Ollama responding"
	}
	if magnitudeResponds(time.Second) {
		return "magnitude", "local Magnitude responding"
	}
	if cfg.OllamaCloudAPIKey != "" {
		return "ollama-cloud", "existing ollama.cloud credential"
	}
	for _, envCheck := range []struct{ env, id string }{
		{"OLLAMA_API_KEY", "ollama-cloud"},
		{"OPENCODE_API_KEY", "opencode-api"},
		{"XAI_API_KEY", "grok-bot"},
		{"GEMINI_API_KEY", "gemini-api"},
	} {
		if strings.TrimSpace(os.Getenv(envCheck.env)) != "" {
			return envCheck.id, "detected " + envCheck.env + " in environment"
		}
	}
	if degraded || !r.LookPath("ollama") {
		for _, cli := range []struct{ bin, id string }{
			{"agy", "antigravity"},
			{"grok", "grok-build"},
			{"opencode", "opencode-cli"},
			{"claude", "claude-cli"},
		} {
			if r.LookPath(cli.bin) {
				return cli.id, "detected Harness CLI " + cli.bin
			}
		}
	}
	if !degraded {
		return "ollama", "default on capable host"
	}
	return "", "no local AI, API key, or Harness CLI detected on low-resource host"
}

// UserAIProvidersPath returns ~/.ukar/ai-providers.yaml.
func UserAIProvidersPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ukarDirName, "ai-providers.yaml"), nil
}

// WriteUserAIProvidersYAML writes a secret-free ~/.ukar/ai-providers.yaml selecting cfg.AIProvider.
// Literal API keys are NEVER written to YAML — only api_key_env variable names.
func WriteUserAIProvidersYAML(ukarDir string, cfg Config) (string, error) {
	provID := strings.ToLower(strings.TrimSpace(cfg.AIProvider))
	if provID == "" || provID == "auto" {
		return "", nil
	}
	opt, ok := FindAIProvider(provID)
	if !ok {
		return "", fmt.Errorf("unknown ai provider %q", provID)
	}
	if err := os.MkdirAll(ukarDir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", ukarDir, err)
	}
	model := strings.TrimSpace(cfg.AIModel)
	if model == "" {
		model = opt.DefaultModel
	}
	embedProvider := opt.ID
	embedModel := model
	if !opt.Embeds {
		embedProvider = "ollama"
		embedModel = "embeddinggemma-2:latest"
	}
	if opt.ID == "ollama-cloud" && strings.TrimSpace(cfg.AIModel) == "" {
		embedModel = "embeddinggemma"
	}
	if opt.ID == "gemini-api" && strings.TrimSpace(cfg.AIModel) == "" {
		embedModel = "text-embedding-004"
	}

	content := fmt.Sprintf(`# Generated by ukar-install — edit as needed.
# NEVER put literal API keys in this file; store secrets in ~/.ukar/env (0600) or OS env.

default_provider: %s

providers:
  ollama:
    kind: ollama
    base_url: "http://localhost:11434"
    keep_alive: "10m"
    timeout_sec: 120

  ollama-cloud:
    kind: ollama_cloud
    base_url: "https://ollama.com"
    api_key_env: "OLLAMA_API_KEY"
    default_model: "gemma4:31b"
    timeout_sec: 180

  magnitude:
    kind: openai_compat
    base_url: "http://127.0.0.1:10100/inference/v1"
    timeout_sec: 120

  antigravity:
    kind: cli_headless
    command: "agy"
    args: ["-p", "--output-format", "text", "--disable-slash-commands"]
    model_flag: "--model"
    prompt_mode: "stdin"
    default_model: "default"
    timeout_sec: 180

  gemini-api:
    kind: gemini_api
    base_url: "https://generativelanguage.googleapis.com"
    api_key_env: "GEMINI_API_KEY"
    default_model: "gemini-2.5-flash"
    timeout_sec: 120

  grok-build:
    kind: cli_headless
    command: "grok"
    args: ["-p", "--output-format", "plain", "--no-subagents", "--max-turns", "1"]
    model_flag: "-m"
    system_flag: "--system-prompt"
    prompt_mode: "arg"
    default_model: "grok-4"
    timeout_sec: 180

  grok-bot:
    kind: xai_responses
    base_url: "https://api.x.ai"
    api_key_env: "XAI_API_KEY"
    default_model: "grok-4"
    timeout_sec: 120

  opencode-cli:
    kind: cli_headless
    command: "opencode"
    args: ["run", "--format", "default"]
    model_flag: "--model"
    prompt_mode: "arg"
    default_model: "opencode/big-pickle"
    timeout_sec: 180

  opencode-api:
    kind: opencode_zen
    base_url: "https://opencode.ai/zen/v1"
    api_key_env: "OPENCODE_API_KEY"
    protocol: "auto"
    default_model: "kimi-k2.5"
    timeout_sec: 120

  claude-cli:
    kind: cli_headless
    command: "claude"
    args: ["-p", "--output-format", "text"]
    model_flag: "--model"
    prompt_mode: "stdin"
    default_model: "default"
    timeout_sec: 120

roles:
  simple:
    provider: %s
    model: %q
  triage:
    provider: %s
    model: %q
  file_query:
    provider: %s
    model: %q
  grooming:
    provider: %s
    model: %q
    think: false
  reasoning:
    provider: %s
    model: %q
    think: false
  summary:
    provider: %s
    model: %q
    think: false
  guide_factory:
    provider: %s
    model: %q
    think: false
  antagonist:
    provider: %s
    model: %q
    think: false
  embed:
    provider: %s
    model: %q
`,
		opt.ID,
		opt.ID, model,
		opt.ID, model,
		opt.ID, model,
		opt.ID, model,
		opt.ID, model,
		opt.ID, model,
		opt.ID, model,
		opt.ID, model,
		embedProvider, embedModel,
	)
	outPath := filepath.Join(ukarDir, "ai-providers.yaml")
	if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", outPath, err)
	}
	return outPath, nil
}
