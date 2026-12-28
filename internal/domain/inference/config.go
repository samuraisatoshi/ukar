package inference

import (
	"errors"
	"fmt"
	"strings"
)

// Provider kinds supported generically without hardcoding vendor model names.
const (
	ProviderOllama       = "ollama"
	ProviderOllamaCloud  = "ollama_cloud"
	ProviderOpenAICompat = "openai_compat"
	ProviderXAIResponses = "xai_responses"
	ProviderOpenCodeZen  = "opencode_zen"
	ProviderGeminiAPI    = "gemini_api"
	ProviderCLIHeadless  = "cli_headless"
)

// Canonical inference roles routed through config/ai-providers.yaml.
const (
	RoleSimple       = "simple"
	RoleReasoning    = "reasoning"
	RoleGrooming     = "grooming"
	RoleSummary      = "summary"
	RoleTriage       = "triage"
	RoleAntagonist   = "antagonist"
	RoleGuideFactory = "guide_factory"
	RoleFileQuery    = "file_query"
	RoleEmbed        = "embed"
)

var (
	// ErrNotConfigured is returned when a role/model/provider is not configured.
	// Callers must fail closed and instruct the operator what to configure; never fall back to a hardcoded model.
	ErrNotConfigured = errors.New("inference: not configured")
	// ErrInlineSecret is returned when a config file embeds a literal API key instead of api_key_env.
	ErrInlineSecret = errors.New("inference: inline api_key is forbidden; use api_key_env")
	// ErrUnknownProvider is returned when a role references an undefined or unsupported provider.
	ErrUnknownProvider = errors.New("inference: unknown provider")
)

// ProviderConfig defines one generic AI provider backend.
type ProviderConfig struct {
	Kind            string   `yaml:"kind" json:"kind"`
	BaseURL         string   `yaml:"base_url,omitempty" json:"base_url,omitempty"`
	APIKeyEnv       string   `yaml:"api_key_env,omitempty" json:"api_key_env,omitempty"`
	APIKey          string   `yaml:"api_key,omitempty" json:"api_key,omitempty"` // rejected by Validate(); never allowed inline
	Protocol        string   `yaml:"protocol,omitempty" json:"protocol,omitempty"`
	Command         string   `yaml:"command,omitempty" json:"command,omitempty"`
	Args            []string `yaml:"args,omitempty" json:"args,omitempty"`
	ModelFlag       string   `yaml:"model_flag,omitempty" json:"model_flag,omitempty"`
	SystemFlag      string   `yaml:"system_flag,omitempty" json:"system_flag,omitempty"`
	PromptMode      string   `yaml:"prompt_mode,omitempty" json:"prompt_mode,omitempty"`
	DefaultModel    string   `yaml:"default_model,omitempty" json:"default_model,omitempty"`
	KeepAlive       string   `yaml:"keep_alive,omitempty" json:"keep_alive,omitempty"`
	TimeoutSec      int      `yaml:"timeout_sec,omitempty" json:"timeout_sec,omitempty"`
	ReasoningEffort string   `yaml:"reasoning_effort,omitempty" json:"reasoning_effort,omitempty"`
}

// RoleConfig maps one logical task role to a provider, explicit model ID, and options.
type RoleConfig struct {
	Provider string `yaml:"provider,omitempty" json:"provider,omitempty"`
	Model    string `yaml:"model,omitempty" json:"model,omitempty"`
	Think    *bool  `yaml:"think,omitempty" json:"think,omitempty"`
	NumCtx   int    `yaml:"num_ctx,omitempty" json:"num_ctx,omitempty"`
}

// AIConfig is the declarative AI provider and role-model configuration.
type AIConfig struct {
	DefaultProvider string                    `yaml:"default_provider,omitempty" json:"default_provider,omitempty"`
	Providers       map[string]ProviderConfig `yaml:"providers,omitempty" json:"providers,omitempty"`
	Roles           map[string]RoleConfig     `yaml:"roles,omitempty" json:"roles,omitempty"`
}

// ResolvedRole is the validated, ready-to-invoke configuration for one role.
type ResolvedRole struct {
	Role         string
	ProviderName string
	Provider     ProviderConfig
	Model        string
	Think        *bool
	NumCtx       int
}

// Validate checks structural integrity and forbids inline secrets and unknown providers.
func (c AIConfig) Validate() error {
	for name, p := range c.Providers {
		if strings.TrimSpace(p.APIKey) != "" {
			return fmt.Errorf("%w: provider %q", ErrInlineSecret, name)
		}
		kind := strings.ToLower(strings.TrimSpace(p.Kind))
		switch kind {
		case ProviderOllama, ProviderOllamaCloud, ProviderOpenAICompat,
			ProviderXAIResponses, ProviderOpenCodeZen, ProviderGeminiAPI, ProviderCLIHeadless:
		default:
			return fmt.Errorf("%w: provider %q has invalid kind %q", ErrUnknownProvider, name, p.Kind)
		}
		if kind == ProviderCLIHeadless {
			if strings.TrimSpace(p.Command) == "" {
				return fmt.Errorf("%w: cli_headless provider %q requires command", ErrNotConfigured, name)
			}
			switch strings.ToLower(strings.TrimSpace(p.PromptMode)) {
			case "", "stdin", "arg":
			default:
				return fmt.Errorf("%w: cli_headless provider %q has invalid prompt_mode %q", ErrNotConfigured, name, p.PromptMode)
			}
		}
		if kind == ProviderOpenCodeZen {
			switch strings.ToLower(strings.TrimSpace(p.Protocol)) {
			case "", "auto", "openai_compat", "openai_responses", "anthropic_messages", "gemini_api":
			default:
				return fmt.Errorf("%w: opencode_zen provider %q has invalid protocol %q", ErrUnknownProvider, name, p.Protocol)
			}
		}
	}
	if def := strings.TrimSpace(c.DefaultProvider); def != "" {
		if _, ok := c.Providers[def]; !ok {
			return fmt.Errorf("%w: default_provider %q is not defined", ErrUnknownProvider, def)
		}
	}
	for role, rc := range c.Roles {
		if pn := strings.TrimSpace(rc.Provider); pn != "" {
			if _, ok := c.Providers[pn]; !ok {
				return fmt.Errorf("%w: role %q references undefined provider %q", ErrUnknownProvider, role, pn)
			}
		}
	}
	return nil
}

// Resolve computes the provider and model for role from env overrides and YAML.
// Never invents a hardcoded model: empty model or undefined provider fails closed.
func (c AIConfig) Resolve(role string, getenv func(string) string) (ResolvedRole, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	roleKey := strings.ToLower(strings.TrimSpace(role))
	roleEnv := strings.ToUpper(strings.ReplaceAll(roleKey, "-", "_"))
	rc := c.Roles[roleKey]

	// 1. Resolve provider name: role env -> global env -> role YAML -> default_provider.
	providerName := firstNonEmpty(
		strings.TrimSpace(getenv("UKAR_AI_ROLE_"+roleEnv+"_PROVIDER")),
		strings.TrimSpace(getenv("UKAR_AI_PROVIDER")),
		strings.TrimSpace(rc.Provider),
		strings.TrimSpace(c.DefaultProvider),
	)
	if providerName == "" || strings.EqualFold(providerName, "auto") {
		providerName = strings.TrimSpace(rc.Provider)
		if providerName == "" {
			providerName = strings.TrimSpace(c.DefaultProvider)
		}
	}
	if providerName == "" {
		return ResolvedRole{}, fmt.Errorf("%w: role %q has no provider (set default_provider in config/ai-providers.yaml or UKAR_AI_PROVIDER)", ErrNotConfigured, roleKey)
	}
	prov, ok := c.Providers[providerName]
	if !ok {
		return ResolvedRole{}, fmt.Errorf("%w: %q for role %q (define it in config/ai-providers.yaml)", ErrUnknownProvider, providerName, roleKey)
	}

	// 2. Resolve model: role env -> legacy provider-specific env -> role YAML (when provider matches) -> provider default_model.
	// When UKAR_AI_PROVIDER switches away from rc.Provider, prefer prov.DefaultModel so we never send
	// a local Ollama tag to a remote protocol endpoint.
	roleProvider := strings.TrimSpace(rc.Provider)
	roleModel := strings.TrimSpace(rc.Model)
	provDefault := strings.TrimSpace(prov.DefaultModel)
	switchedProvider := roleProvider != "" && !strings.EqualFold(roleProvider, providerName)
	var fallbackModel string
	if switchedProvider {
		fallbackModel = firstNonEmpty(provDefault, roleModel)
	} else {
		fallbackModel = firstNonEmpty(roleModel, provDefault)
	}
	model := firstNonEmpty(
		strings.TrimSpace(getenv("UKAR_AI_ROLE_"+roleEnv+"_MODEL")),
		legacyEnvModel(roleKey, prov.Kind, getenv),
		fallbackModel,
	)
	if model == "" {
		return ResolvedRole{}, fmt.Errorf("%w: role %q has no model (set roles.%s.model in config/ai-providers.yaml or UKAR_AI_ROLE_%s_MODEL)", ErrNotConfigured, roleKey, roleKey, roleEnv)
	}

	// 3. Resolve optional think override.
	think := rc.Think
	if raw := strings.ToLower(strings.TrimSpace(getenv("UKAR_AI_ROLE_" + roleEnv + "_THINK"))); raw != "" {
		switch raw {
		case "false", "0", "off", "no":
			v := false
			think = &v
		case "true", "1", "on", "yes":
			v := true
			think = &v
		}
	}

	// 4. Optional base URL override for standard Ollama / Ollama Cloud / Magnitude env vars.
	switch strings.ToLower(strings.TrimSpace(prov.Kind)) {
	case ProviderOllama:
		if u := strings.TrimSpace(getenv("OLLAMA_URL")); u != "" {
			prov.BaseURL = u
		}
		if ka := strings.TrimSpace(getenv("OLLAMA_KEEP_ALIVE")); ka != "" {
			prov.KeepAlive = ka
		}
	case ProviderOllamaCloud:
		if u := firstNonEmpty(strings.TrimSpace(getenv("OLLAMA_CLOUD_URL")), strings.TrimSpace(getenv("UKAR_OLLAMA_CLOUD_URL"))); u != "" {
			prov.BaseURL = u
		}
	case ProviderOpenAICompat:
		if strings.EqualFold(providerName, "magnitude") {
			if u := strings.TrimSpace(getenv("MAGNITUDE_URL")); u != "" {
				prov.BaseURL = u
			}
			if eff := strings.TrimSpace(getenv("MAGNITUDE_REASONING_EFFORT")); eff != "" {
				prov.ReasoningEffort = eff
			}
		}
	}

	return ResolvedRole{
		Role:         roleKey,
		ProviderName: providerName,
		Provider:     prov,
		Model:        model,
		Think:        think,
		NumCtx:       rc.NumCtx,
	}, nil
}

func legacyEnvModel(role, kind string, getenv func(string) string) string {
	switch kind {
	case ProviderOllama:
		switch role {
		case RoleSimple:
			return strings.TrimSpace(getenv("OLLAMA_SIMPLE_MODEL"))
		case RoleReasoning:
			return strings.TrimSpace(getenv("OLLAMA_REASONING_MODEL"))
		case RoleGrooming:
			return firstNonEmpty(strings.TrimSpace(getenv("OLLAMA_GROOMING_MODEL")), strings.TrimSpace(getenv("OLLAMA_REASONING_MODEL")))
		case RoleSummary:
			return strings.TrimSpace(getenv("OLLAMA_SUMMARY_MODEL"))
		case RoleTriage:
			return strings.TrimSpace(getenv("OLLAMA_DEDUP_TRIAGE_MODEL"))
		case RoleAntagonist:
			return strings.TrimSpace(getenv("UKAR_ANTAGONIST_OLLAMA_MODEL"))
		case RoleEmbed:
			return strings.TrimSpace(getenv("OLLAMA_EMBED_MODEL"))
		}
	case ProviderOpenAICompat:
		switch role {
		case RoleSimple:
			return firstNonEmpty(strings.TrimSpace(getenv("MAGNITUDE_SIMPLE_MODEL")), strings.TrimSpace(getenv("MAGNITUDE_MODEL")))
		case RoleReasoning, RoleGrooming:
			return firstNonEmpty(strings.TrimSpace(getenv("MAGNITUDE_REASONING_MODEL")), strings.TrimSpace(getenv("MAGNITUDE_MODEL")))
		case RoleSummary:
			return firstNonEmpty(strings.TrimSpace(getenv("MAGNITUDE_SUMMARY_MODEL")), strings.TrimSpace(getenv("MAGNITUDE_MODEL")))
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
