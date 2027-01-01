package inference

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

var envVarNameRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

var canonicalRolesList = []string{
	domaininference.RoleSimple,
	domaininference.RoleTriage,
	domaininference.RoleFileQuery,
	domaininference.RoleGrooming,
	domaininference.RoleReasoning,
	domaininference.RoleSummary,
	domaininference.RoleGuideFactory,
	domaininference.RoleAntagonist,
	domaininference.RoleEmbed,
}

// CanonicalRoles returns the 9 canonical Ukar task roles that can each bind
// to an independent (provider, model) pair.
func CanonicalRoles() []string {
	out := make([]string, len(canonicalRolesList))
	copy(out, canonicalRolesList)
	return out
}

// IsCanonicalRole reports whether role is one of the 9 canonical roles.
func IsCanonicalRole(role string) bool {
	norm := strings.ToLower(strings.TrimSpace(role))
	for _, r := range canonicalRolesList {
		if r == norm {
			return true
		}
	}
	return false
}

// ParseRoleSpec parses "<role>=<provider>:<model>[,think=true|false][,num_ctx=N]".
// Splits provider and model on the FIRST ":" so model tags containing colons remain intact.
func ParseRoleSpec(spec string) (string, domaininference.RoleConfig, error) {
	roleRaw, rhs, ok := strings.Cut(strings.TrimSpace(spec), "=")
	if !ok {
		return "", domaininference.RoleConfig{}, fmt.Errorf("invalid role spec %q: expected <role>=<provider>:<model>[,think=true|false][,num_ctx=N]", spec)
	}
	role := strings.ToLower(strings.TrimSpace(roleRaw))
	if !IsCanonicalRole(role) {
		return "", domaininference.RoleConfig{}, fmt.Errorf("unknown role %q (valid: %s)", role, strings.Join(canonicalRolesList, ", "))
	}
	parts := strings.Split(strings.TrimSpace(rhs), ",")
	target := strings.TrimSpace(parts[0])
	prov, model, ok := strings.Cut(target, ":")
	if !ok || strings.TrimSpace(prov) == "" || strings.TrimSpace(model) == "" {
		return "", domaininference.RoleConfig{}, fmt.Errorf("invalid role target %q for role %q: expected <provider>:<model>", target, role)
	}
	rc := domaininference.RoleConfig{
		Provider: strings.TrimSpace(prov),
		Model:    strings.TrimSpace(model),
	}
	for _, opt := range parts[1:] {
		opt = strings.TrimSpace(opt)
		if opt == "" {
			continue
		}
		k, v, ok := strings.Cut(opt, "=")
		if !ok {
			return "", domaininference.RoleConfig{}, fmt.Errorf("invalid option %q in role spec %q", opt, spec)
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "think":
			b, err := strconv.ParseBool(strings.TrimSpace(v))
			if err != nil {
				return "", domaininference.RoleConfig{}, fmt.Errorf("invalid think value %q for role %q", v, role)
			}
			rc.Think = &b
		case "num_ctx":
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 0 {
				return "", domaininference.RoleConfig{}, fmt.Errorf("invalid num_ctx value %q for role %q", v, role)
			}
			rc.NumCtx = n
		default:
			return "", domaininference.RoleConfig{}, fmt.Errorf("unknown role option %q for role %q", k, role)
		}
	}
	return role, rc, nil
}

// DefaultUserAIConfigPath returns the target path for writes:
// $UKAR_AI_PROVIDERS_PATH -> $UKAR_AI_CONFIG_PATH -> ~/.ukar/ai-providers.yaml.
func DefaultUserAIConfigPath() (string, error) {
	for _, k := range []string{"UKAR_AI_PROVIDERS_PATH", "UKAR_AI_CONFIG_PATH"} {
		if p := strings.TrimSpace(os.Getenv(k)); p != "" {
			return p, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, ".ukar", "ai-providers.yaml"), nil
}

func seedBuiltInProviders() domaininference.AIConfig {
	return domaininference.AIConfig{
		Providers: map[string]domaininference.ProviderConfig{
			"ollama":       {Kind: domaininference.ProviderOllama, BaseURL: "http://localhost:11434", KeepAlive: "10m", TimeoutSec: 120},
			"ollama-cloud": {Kind: domaininference.ProviderOllamaCloud, BaseURL: "https://ollama.com", APIKeyEnv: "OLLAMA_API_KEY", TimeoutSec: 180},
			"magnitude":    {Kind: domaininference.ProviderOpenAICompat, BaseURL: "http://127.0.0.1:10100/inference/v1", TimeoutSec: 120},
			"antigravity":  {Kind: domaininference.ProviderCLIHeadless, Command: "agy", Args: []string{"-p", "--output-format", "text", "--disable-slash-commands"}, ModelFlag: "--model", PromptMode: "stdin", TimeoutSec: 180},
			"gemini-api":   {Kind: domaininference.ProviderGeminiAPI, BaseURL: "https://generativelanguage.googleapis.com", APIKeyEnv: "GEMINI_API_KEY", TimeoutSec: 120},
			"grok-build":   {Kind: domaininference.ProviderCLIHeadless, Command: "grok", Args: []string{"-p", "--output-format", "plain", "--no-subagents", "--max-turns", "1"}, ModelFlag: "-m", SystemFlag: "--system-prompt", PromptMode: "arg", TimeoutSec: 180},
			"grok-bot":     {Kind: domaininference.ProviderXAIResponses, BaseURL: "https://api.x.ai", APIKeyEnv: "XAI_API_KEY", TimeoutSec: 120},
			"opencode-cli": {Kind: domaininference.ProviderCLIHeadless, Command: "opencode", Args: []string{"run", "--format", "default"}, ModelFlag: "--model", PromptMode: "arg", TimeoutSec: 180},
			"opencode-api": {Kind: domaininference.ProviderOpenCodeZen, BaseURL: "https://opencode.ai/zen/v1", APIKeyEnv: "OPENCODE_API_KEY", Protocol: "auto", TimeoutSec: 120},
			"openrouter":   {Kind: domaininference.ProviderOpenAICompat, BaseURL: "https://openrouter.ai/api/v1", APIKeyEnv: "OPENROUTER_API_KEY", TimeoutSec: 120},
			"claude-cli":   {Kind: domaininference.ProviderCLIHeadless, Command: "claude", Args: []string{"-p", "--output-format", "text"}, ModelFlag: "--model", PromptMode: "stdin", TimeoutSec: 120},
		},
		Roles: map[string]domaininference.RoleConfig{},
	}
}

// LoadOrSeedAIConfig loads the target YAML if it exists, otherwise seeds from
// ./config/ai-providers.yaml, $REPO_ROOT/config/ai-providers.yaml, or built-in providers.
func LoadOrSeedAIConfig(path string) (domaininference.AIConfig, string, error) {
	target := strings.TrimSpace(path)
	if target == "" {
		var err error
		target, err = DefaultUserAIConfigPath()
		if err != nil {
			return domaininference.AIConfig{}, "", err
		}
	}
	if _, err := os.Stat(target); err == nil {
		cfg, lerr := LoadAIConfig(target)
		if lerr != nil {
			return domaininference.AIConfig{}, target, lerr
		}
		if cfg.Providers == nil {
			cfg.Providers = map[string]domaininference.ProviderConfig{}
		}
		if cfg.Roles == nil {
			cfg.Roles = map[string]domaininference.RoleConfig{}
		}
		return cfg, target, nil
	}
	var candidates []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".ukar", "install", defaultAIProvidersRelPath))
	}
	candidates = append(candidates, defaultAIProvidersRelPath)
	if root := strings.TrimSpace(os.Getenv("REPO_ROOT")); root != "" {
		candidates = append(candidates, filepath.Join(root, defaultAIProvidersRelPath))
	}
	for _, cand := range candidates {
		if _, err := os.Stat(cand); err == nil {
			cfg, lerr := LoadAIConfig(cand)
			if lerr == nil {
				if cfg.Providers == nil {
					cfg.Providers = map[string]domaininference.ProviderConfig{}
				}
				if cfg.Roles == nil {
					cfg.Roles = map[string]domaininference.RoleConfig{}
				}
				return cfg, target, nil
			}
		}
	}
	return seedBuiltInProviders(), target, nil
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ukar-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// SaveAIConfig validates cfg (rejecting inline api_key, unknown kinds, bad refs),
// writes it atomically to path, and updates sibling .ukar/env with UKAR_AI_PROVIDERS_PATH.
func SaveAIConfig(path string, cfg domaininference.AIConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	header := "# Declarative AI provider and per-role routing config.\n# NEVER put literal API keys in this file — use api_key_env instead.\n\n"
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal ai config: %w", err)
	}
	if err := atomicWriteFile(path, append([]byte(header), out...), 0o644); err != nil {
		return fmt.Errorf("write ai config %s: %w", path, err)
	}
	if filepath.Base(filepath.Dir(path)) == ".ukar" {
		envPath := filepath.Join(filepath.Dir(path), "env")
		_ = upsertEnvKey(envPath, "UKAR_AI_PROVIDERS_PATH", path, true)
	}
	return nil
}

// UpsertEnvSecret atomically writes or updates a secret env var in envPath with mode 0600.
func UpsertEnvSecret(envPath, varName, secretValue string) error {
	name := strings.TrimSpace(varName)
	if !envVarNameRE.MatchString(name) {
		return fmt.Errorf("invalid env var name %q (must match ^[A-Z][A-Z0-9_]*$)", name)
	}
	val := strings.TrimSpace(secretValue)
	if val == "" {
		return fmt.Errorf("secret value for %s cannot be empty", name)
	}
	if strings.ContainsAny(val, "\r\n") {
		return fmt.Errorf("secret value for %s cannot contain newlines", name)
	}
	return upsertEnvKey(envPath, name, val, false)
}

func upsertEnvKey(envPath, key, val string, dropGlobalProvider bool) error {
	var lines []string
	if raw, err := os.ReadFile(envPath); err == nil {
		for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
			trimmed := strings.TrimSpace(line)
			if dropGlobalProvider && strings.HasPrefix(trimmed, "UKAR_AI_PROVIDER=") {
				continue
			}
			if strings.HasPrefix(trimmed, key+"=") {
				continue
			}
			lines = append(lines, line)
		}
	}
	lines = append(lines, key+"="+val)
	return atomicWriteFile(envPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

// ProviderInspect reports non-secret readiness metadata for one provider.
type ProviderInspect struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	BaseURL    string   `json:"base_url,omitempty"`
	APIKeyEnv  string   `json:"api_key_env,omitempty"`
	Command    string   `json:"command,omitempty"`
	Protocol   string   `json:"protocol,omitempty"`
	PromptMode string   `json:"prompt_mode,omitempty"`
	Args       []string `json:"args,omitempty"`
	Status     string   `json:"status"`
	Detail     string   `json:"detail"`
}

// RoleInspect reports resolved routing status for one task role.
type RoleInspect struct {
	Role     string `json:"role"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Think    *bool  `json:"think,omitempty"`
	NumCtx   int    `json:"num_ctx,omitempty"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
}

// AIConfigReport is the machine-readable JSON status returned by CLI and MCP tools.
type AIConfigReport struct {
	ConfigPath      string                     `json:"config_path"`
	DefaultProvider string                     `json:"default_provider,omitempty"`
	CanonicalRoles  []string                   `json:"canonical_roles"`
	Providers       map[string]ProviderInspect `json:"providers"`
	Roles           map[string]RoleInspect     `json:"roles"`
	Valid           bool                       `json:"valid"`
	Issues          []string                   `json:"issues"`
}

// InspectAIConfig validates and probes every provider and canonical role without exposing secrets.
func InspectAIConfig(ctx context.Context, path string) AIConfigReport {
	cfg, target, err := LoadOrSeedAIConfig(path)
	report := AIConfigReport{
		ConfigPath:     target,
		CanonicalRoles: CanonicalRoles(),
		Providers:      map[string]ProviderInspect{},
		Roles:          map[string]RoleInspect{},
		Issues:         []string{},
	}
	if err != nil {
		report.Valid = false
		report.Issues = append(report.Issues, err.Error())
		return report
	}
	report.DefaultProvider = cfg.DefaultProvider
	report.Valid = true
	if verr := cfg.Validate(); verr != nil {
		report.Valid = false
		report.Issues = append(report.Issues, verr.Error())
	}
	provNames := make([]string, 0, len(cfg.Providers))
	for n := range cfg.Providers {
		provNames = append(provNames, n)
	}
	sort.Strings(provNames)
	for _, name := range provNames {
		p := cfg.Providers[name]
		ph := probeProvider(ctx, name, p)
		report.Providers[name] = ProviderInspect{
			Name:       name,
			Kind:       p.Kind,
			BaseURL:    p.BaseURL,
			APIKeyEnv:  p.APIKeyEnv,
			Command:    p.Command,
			Protocol:   p.Protocol,
			PromptMode: p.PromptMode,
			Args:       p.Args,
			Status:     ph.Status,
			Detail:     ph.Detail,
		}
	}
	for _, role := range canonicalRolesList {
		rr, rerr := cfg.Resolve(role, os.Getenv)
		if rerr != nil {
			report.Roles[role] = RoleInspect{Role: role, Status: "error", Error: rerr.Error()}
			report.Issues = append(report.Issues, fmt.Sprintf("role %s: %v", role, rerr))
			continue
		}
		pi := report.Providers[rr.ProviderName]
		status := pi.Status
		if status == "" {
			status = "warn"
		}
		if status != "ok" {
			report.Issues = append(report.Issues, fmt.Sprintf("role %s (%s:%s): %s", role, rr.ProviderName, rr.Model, pi.Detail))
		}
		report.Roles[role] = RoleInspect{
			Role:     role,
			Provider: rr.ProviderName,
			Model:    rr.Model,
			Think:    rr.Think,
			NumCtx:   rr.NumCtx,
			Status:   status,
		}
	}
	return report
}
