// Package workerfactory defines domain types and ports for dual-mode external
// worker factories (ADR-016): native harness subagents, local-auth ACP/CLI
// sessions, and pure-Go API-key SDK adapters connected to /mcp/v1/stream.
package workerfactory

import (
	"context"
	"errors"
	"strings"
)

// FactoryID identifies an execution provider family.
type FactoryID string

const (
	FactoryNative   FactoryID = "native"
	FactoryGrok     FactoryID = "grok"
	FactoryGemini   FactoryID = "gemini"
	FactoryClaude   FactoryID = "claude"
	FactoryCodex    FactoryID = "codex"
	FactoryOpenCode FactoryID = "opencode"
)

// AuthMode identifies how a factory authenticates a worker run.
type AuthMode string

const (
	AuthNone          AuthMode = "none"
	AuthACPStdio      AuthMode = "acp_stdio"
	AuthLocalHeadless AuthMode = "local_headless"
	AuthAPIKeySDK     AuthMode = "api_key_sdk"
)

// ProbeState summarizes live provider readiness without leaking credentials.
type ProbeState string

const (
	StateReadyLocalAuth ProbeState = "ready_local_auth"
	StateReadyAPIKey    ProbeState = "ready_api_key"
	StateLoginRequired  ProbeState = "login_required"
	StateCLINotFound    ProbeState = "cli_not_found"
	StateNative         ProbeState = "native"
)

// Sentinel errors for factory routing and credential management.
var (
	ErrFactoryNotFound = errors.New("workerfactory: factory not found")
	ErrNoAuthConfigured = errors.New("workerfactory: neither local auth nor API key is configured")
	ErrUnsupportedAuth = errors.New("workerfactory: unsupported auth mode")
	ErrSecretNotFound  = errors.New("workerfactory: secret not found")
)

// FactoryDescriptor declares static metadata for one worker factory.
type FactoryDescriptor struct {
	ID            FactoryID `json:"id"`
	DisplayName   string    `json:"display_name"`
	LocalCLIs     []string  `json:"local_clis,omitempty"`
	SupportsACP   bool      `json:"supports_acp"`
	SupportsSDK   bool      `json:"supports_sdk"`
	DefaultModel  string    `json:"default_model,omitempty"`
	KeyEnvVar     string    `json:"key_env_var,omitempty"`
	Extensible    bool      `json:"extensible,omitempty"`
}

// FactoryStatus is the safe read-only view exposed to ukar-web and ukar-cli.
// Raw API keys never appear in this struct.
type FactoryStatus struct {
	ID              FactoryID  `json:"id"`
	DisplayName     string     `json:"display_name"`
	State           ProbeState `json:"state"`
	HasLocalCLI     bool       `json:"has_local_cli"`
	CLIPath         string     `json:"cli_path,omitempty"`
	LocalAuthReady  bool       `json:"local_auth_ready"`
	SupportsACP     bool       `json:"supports_acp"`
	SupportsSDK     bool       `json:"supports_sdk"`
	APIKeyConfigured bool      `json:"api_key_configured"`
	KeyFingerprint  string     `json:"key_fingerprint,omitempty"`
	KeyMasked       string     `json:"key_masked,omitempty"`
	DefaultModel    string     `json:"default_model,omitempty"`
	Detail          string     `json:"detail,omitempty"`
}

// RoutingConfig stores workspace-scoped factory preferences (never global secrets).
type RoutingConfig struct {
	WorkspaceID     string            `json:"workspace_id"`
	DefaultFactory  FactoryID         `json:"default_factory"`
	ReviewerFactory FactoryID         `json:"reviewer_factory,omitempty"`
	PreferredAuth   AuthMode          `json:"preferred_auth,omitempty"`
	RoleBindings    map[string]string `json:"role_bindings,omitempty"`
}

// WorkerRequest is strictly workspace-scoped (zero boot-CWD fallback).
type WorkerRequest struct {
	WorkspaceID   string
	GitRoot       string
	RunID         string
	WorkerID      string
	Branch        string
	CardTaskID    string
	Prompt        string
	Factory       FactoryID
	PreferredAuth AuthMode
}

// ResolvedRoute captures the deterministic execution mode selected for a worker.
type ResolvedRoute struct {
	Factory  FactoryID `json:"factory"`
	AuthMode AuthMode  `json:"auth_mode"`
	Reason   string    `json:"reason"`
}

// SecretStorePort abstracts write-only API key persistence in the OS keyring.
type SecretStorePort interface {
	Get(factory FactoryID) (string, error)
	Set(factory FactoryID, apiKey string) error
	Delete(factory FactoryID) error
}

// RoutingRepository persists per-workspace factory routing preferences.
type RoutingRepository interface {
	Get(ctx context.Context, workspaceID string) (RoutingConfig, error)
	Save(ctx context.Context, cfg RoutingConfig) error
}

// MaskFingerprint returns (masked, last4Fingerprint) safely for UI/API responses.
func MaskFingerprint(secret string) (string, string) {
	s := strings.TrimSpace(secret)
	if s == "" {
		return "", ""
	}
	if len(s) <= 4 {
		return "***", "***"
	}
	return "***", "..." + s[len(s)-4:]
}
