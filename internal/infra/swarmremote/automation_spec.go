package swarmremote

import (
	"fmt"
	"strings"
)

// AutomationSpecConfig configures a declarative Grok Cloud automation YAML spec.
type AutomationSpecConfig struct {
	DeployKey   string
	WorkspaceID string
	WorkerID    string
	CardTaskID  string
	Branch      string
	GatewayURL  string
	Schedule    string
	Prompt      string
}

// GenerateAutomationYAML produces a deterministic YAML spec binding a cloud bot
// strictly to an isolated branch and UKAR's Streamable HTTP MCP endpoint.
// It references ${UKAR_BOT_TOKEN} instead of embedding secrets or global pins.
func GenerateAutomationYAML(cfg AutomationSpecConfig) (string, error) {
	if strings.TrimSpace(cfg.DeployKey) == "" {
		return "", fmt.Errorf("swarmremote: deploy_key is required")
	}
	if strings.TrimSpace(cfg.WorkspaceID) == "" {
		return "", fmt.Errorf("swarmremote: workspace_id is required")
	}
	if strings.TrimSpace(cfg.WorkerID) == "" {
		return "", fmt.Errorf("swarmremote: worker_id is required")
	}
	if strings.TrimSpace(cfg.GatewayURL) == "" {
		return "", fmt.Errorf("swarmremote: gateway_url is required")
	}
	branch, err := validateIsolatedBranch(cfg.Branch, "automation", cfg.WorkerID)
	if err != nil {
		return "", err
	}
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.GatewayURL), "/") + "/mcp/v1/stream"
	schedule := strings.TrimSpace(cfg.Schedule)
	if schedule == "" {
		schedule = "on-dispatch"
	}
	lines := []string{
		"version: 1",
		fmt.Sprintf("deploy_key: %q", strings.TrimSpace(cfg.DeployKey)),
		fmt.Sprintf("schedule: %q", schedule),
		"sync:",
		"  mode: pull_request",
		fmt.Sprintf("  branch: %q", branch),
		"mcp_servers:",
		"  ukar-gateway:",
		"    transport: streamable-http",
		fmt.Sprintf("    url: %q", endpoint),
		"    headers:",
		`      Authorization: "Bearer ${UKAR_BOT_TOKEN}"`,
		fmt.Sprintf("      X-Ukar-Workspace: %q", strings.TrimSpace(cfg.WorkspaceID)),
		fmt.Sprintf("      X-Ukar-Worker-ID: %q", strings.TrimSpace(cfg.WorkerID)),
	}
	if t := strings.TrimSpace(cfg.CardTaskID); t != "" {
		lines = append(lines, fmt.Sprintf("      X-Ukar-CardTask-ID: %q", t))
	}
	if p := strings.TrimSpace(cfg.Prompt); p != "" {
		lines = append(lines, fmt.Sprintf("prompt: %q", p))
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func validateIsolatedBranch(raw, runID, workerID string) (string, error) {
	b := strings.TrimSpace(raw)
	if b == "" {
		return fmt.Sprintf("ukar/%s/%s", runID, workerID), nil
	}
	lower := strings.ToLower(b)
	if lower == "main" || lower == "master" || lower == "trunk" {
		return "", fmt.Errorf("swarmremote: remote bot branch %q is protected; use an isolated branch", b)
	}
	return b, nil
}
