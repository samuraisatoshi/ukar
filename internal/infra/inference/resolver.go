package inference

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	ollamainfra "github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// unconfiguredInference fails every Complete call closed with the exact config error.
type unconfiguredInference struct {
	err error
}

func (u unconfiguredInference) Complete(_ context.Context, _ domaininference.CompletionRequest) (string, error) {
	return "", u.err
}

// unconfiguredEmbedder fails every Embed call closed with an actionable configuration error.
type unconfiguredEmbedder struct {
	err error
}

func (u unconfiguredEmbedder) Embed(_ context.Context, _ string) ([]float32, error) {
	return nil, u.err
}

func (u unconfiguredEmbedder) EmbedBatch(_ context.Context, _ []string) ([][]float32, error) {
	return nil, u.err
}

func (u unconfiguredEmbedder) Dimensions() int { return 768 }

// ResolveRole resolves the configured provider and model for role using
// ai-providers.yaml (see ResolveAIConfigPath) plus environment overrides.
func ResolveRole(role string) (domaininference.ResolvedRole, error) {
	cfg, err := LoadAIConfig("")
	if err != nil {
		return domaininference.ResolvedRole{}, err
	}
	return cfg.Resolve(role, os.Getenv)
}

// ResolveRoleModel returns only the configured model name for role or an explicit
// fail-closed error when unconfigured.
func ResolveRoleModel(role string) (string, error) {
	rr, err := ResolveRole(role)
	if err != nil {
		return "", err
	}
	return rr.Model, nil
}

// SelectRole builds the LocalInference adapter for role from declarative config.
// When unconfigured or invalid, returns a fail-closed backend that surfaces the
// exact ErrNotConfigured / ErrInlineSecret / ErrUnknownProvider error on Complete.
func SelectRole(role string) domaininference.LocalInference {
	rr, err := ResolveRole(role)
	if err != nil {
		return unconfiguredInference{err: err}
	}
	return BuildAdapterForRole(rr)
}

// SelectRoleOrNil returns nil when role is unconfigured (for optional best-effort hooks).
func SelectRoleOrNil(role string) domaininference.LocalInference {
	rr, err := ResolveRole(role)
	if err != nil {
		return nil
	}
	return BuildAdapterForRole(rr)
}

// SelectGroomer returns the backend configured for RoleGrooming.
func SelectGroomer() domaininference.LocalInference {
	return SelectRole(domaininference.RoleGrooming)
}

// BuildAdapterForRole instantiates the protocol adapter matching rr.Provider.Kind.
func BuildAdapterForRole(rr domaininference.ResolvedRole) domaininference.LocalInference {
	noThink := rr.Think != nil && !*rr.Think
	switch strings.ToLower(strings.TrimSpace(rr.Provider.Kind)) {
	case domaininference.ProviderOllama:
		baseURL := strings.TrimSpace(rr.Provider.BaseURL)
		apiKey := ""
		if env := strings.TrimSpace(rr.Provider.APIKeyEnv); env != "" {
			apiKey = strings.TrimSpace(os.Getenv(env))
		}
		timeout := 300 * time.Second
		if rr.Provider.TimeoutSec > 0 {
			timeout = time.Duration(rr.Provider.TimeoutSec) * time.Second
		}
		var client *ollamainfra.Client
		if apiKey != "" {
			client = ollamainfra.NewClientWithAuth(baseURL, apiKey, timeout)
		} else if baseURL != "" {
			client = ollamainfra.NewClientWithURL(baseURL)
		} else {
			client = ollamainfra.NewClient()
		}
		return ollamainfra.NewLocalInferenceWithOptions(client, rr.Model, rr.NumCtx, noThink)
	case domaininference.ProviderOllamaCloud:
		return NewOllamaCloudInference(rr.ProviderName, rr.Provider, rr.Model, noThink)
	case domaininference.ProviderOpenAICompat:
		return NewOpenAICompatInference(rr.ProviderName, rr.Provider, rr.Model)
	case domaininference.ProviderXAIResponses:
		return NewXAIResponsesInference(rr.ProviderName, rr.Provider, rr.Model)
	case domaininference.ProviderOpenCodeZen:
		return NewOpenCodeZenInference(rr.ProviderName, rr.Provider, rr.Model)
	case domaininference.ProviderGeminiAPI:
		return NewGeminiAPIInference(rr.ProviderName, rr.Provider, rr.Model)
	case domaininference.ProviderCLIHeadless:
		return NewCLIHeadlessInference(rr.ProviderName, rr.Provider, rr.Model)
	default:
		return unconfiguredInference{err: fmt.Errorf("%w: %q for role %q", domaininference.ErrUnknownProvider, rr.Provider.Kind, rr.Role)}
	}
}

// SelectEmbedder returns an Embedder bound to the configured RoleEmbed provider and model.
// Supports ollama (with optional api_key_env), ollama_cloud, openai_compat, and gemini_api.
// CLI-only / non-embedding providers fail closed with an actionable ErrNotConfigured message.
func SelectEmbedder(client *ollamainfra.Client) domaininference.Embedder {
	rr, err := ResolveRole(domaininference.RoleEmbed)
	if err != nil {
		if client != nil {
			return ollamainfra.NewEmbedder(client)
		}
		return unconfiguredEmbedder{err: err}
	}
	switch strings.ToLower(strings.TrimSpace(rr.Provider.Kind)) {
	case domaininference.ProviderOllama:
		baseURL := strings.TrimSpace(rr.Provider.BaseURL)
		apiKey := ""
		if env := strings.TrimSpace(rr.Provider.APIKeyEnv); env != "" {
			apiKey = strings.TrimSpace(os.Getenv(env))
		}
		if apiKey != "" {
			timeout := 120 * time.Second
			if rr.Provider.TimeoutSec > 0 {
				timeout = time.Duration(rr.Provider.TimeoutSec) * time.Second
			}
			return ollamainfra.NewEmbedderForModel(ollamainfra.NewClientWithAuth(baseURL, apiKey, timeout), rr.Model)
		}
		if client != nil {
			return ollamainfra.NewEmbedderForModel(client, rr.Model)
		}
		return ollamainfra.NewEmbedderForModel(ollamainfra.NewClientWithURL(baseURL), rr.Model)
	case domaininference.ProviderOllamaCloud:
		return NewOllamaCloudEmbedder(rr.ProviderName, rr.Provider, rr.Model)
	case domaininference.ProviderOpenAICompat:
		return NewOpenAICompatEmbedder(rr.ProviderName, rr.Provider, rr.Model)
	case domaininference.ProviderGeminiAPI:
		return NewGeminiAPIEmbedder(rr.ProviderName, rr.Provider, rr.Model)
	default:
		return unconfiguredEmbedder{
			err: fmt.Errorf("%w: provider %q (%s) does not support embeddings; configure roles.embed on ollama, ollama_cloud, openai_compat, or gemini_api",
				domaininference.ErrNotConfigured, rr.ProviderName, rr.Provider.Kind),
		}
	}
}

