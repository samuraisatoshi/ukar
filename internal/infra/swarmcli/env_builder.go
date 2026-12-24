// Package swarmcli runs headless streaming CLI workers (local Claude Code,
// Grok Build single-shot, and local OpenCode) behind swarmapp.WorkerSessions
// with zero-key local inference env injection and bounded semaphore control.
package swarmcli

import (
	"strings"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
)

// RunnerKind identifies the CLI executable backing a headless worker.
type RunnerKind string

const (
	RunnerClaude   RunnerKind = "claude"
	RunnerGrok     RunnerKind = "grok"
	RunnerOpenCode RunnerKind = "opencode"
)

// LocalEndpointConfig supplies zero-key local Magnitude and Ollama endpoints.
type LocalEndpointConfig struct {
	MagnitudeURL          string
	MagnitudeAnthropicURL string
	OllamaURL             string
	CoreURL               string
	WorkspaceID           string
}

// NormalizeRunner maps provider/model hints to a supported RunnerKind.
func NormalizeRunner(raw string) RunnerKind {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(v, "claude"):
		return RunnerClaude
	case strings.Contains(v, "opencode"):
		return RunnerOpenCode
	default:
		return RunnerGrok
	}
}

// DeriveAnthropicURL converts an OpenAI-compatible Magnitude base URL
// (.../inference/v1) into its Anthropic-compatible counterpart (.../inference/anthropic).
func DeriveAnthropicURL(magnitudeOpenAIURL string) string {
	u := strings.TrimRight(strings.TrimSpace(magnitudeOpenAIURL), "/")
	if u == "" {
		return ""
	}
	if strings.HasSuffix(u, "/inference/v1") {
		return strings.TrimSuffix(u, "/v1") + "/anthropic"
	}
	return u
}

// BuildZeroKeyEnv returns scoped process environment overrides routing local
// Claude Code, OpenCode, and Grok workers without external paid API keys.
func BuildZeroKeyEnv(runner RunnerKind, providerID string, cfg LocalEndpointConfig, tag swarmapp.SessionTag, sandbox string, extra map[string]string) map[string]string {
	env := make(map[string]string, len(extra)+10)
	for k, v := range extra {
		env[k] = v
	}
	p := strings.ToLower(strings.TrimSpace(providerID))
	magOpenAI := strings.TrimRight(strings.TrimSpace(cfg.MagnitudeURL), "/")
	magAnth := strings.TrimRight(strings.TrimSpace(cfg.MagnitudeAnthropicURL), "/")
	if magAnth == "" {
		magAnth = DeriveAnthropicURL(magOpenAI)
	}
	ollama := strings.TrimRight(strings.TrimSpace(cfg.OllamaURL), "/")

	switch runner {
	case RunnerClaude:
		if p == "ollama" && ollama != "" {
			env["ANTHROPIC_BASE_URL"] = ollama
			env["ANTHROPIC_AUTH_TOKEN"] = "ollama"
			env["ANTHROPIC_API_KEY"] = ""
			env["CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"] = "1"
		} else if (p == "magnitude" || p == "" || p == "local") && magAnth != "" {
			env["ANTHROPIC_BASE_URL"] = magAnth
			env["ANTHROPIC_AUTH_TOKEN"] = "ukar-local-magnitude"
			env["ANTHROPIC_API_KEY"] = ""
			env["CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"] = "1"
		}
	case RunnerOpenCode:
		if p == "ollama" && ollama != "" {
			env["OPENAI_BASE_URL"] = ollama + "/v1"
			env["OPENAI_API_KEY"] = "ukar-local-zero-key"
		} else if (p == "magnitude" || p == "" || p == "local") && magOpenAI != "" {
			env["OPENAI_BASE_URL"] = magOpenAI
			env["OPENAI_API_KEY"] = "ukar-local-zero-key"
		}
	case RunnerGrok:
		if strings.TrimSpace(sandbox) != "" {
			env["GROK_SANDBOX"] = strings.TrimSpace(sandbox)
		}
	}

	env["UKAR_WORKER_ID"] = tag.WorkerID
	env["UKAR_RUN_ID"] = tag.RunID
	if cfg.CoreURL != "" {
		env["UKAR_CORE_URL"] = cfg.CoreURL
	}
	if cfg.WorkspaceID != "" {
		env["UKAR_WORKSPACE_ID"] = cfg.WorkspaceID
	}
	return env
}
