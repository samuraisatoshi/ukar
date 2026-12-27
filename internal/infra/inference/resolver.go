package inference

import (
	"context"
	"fmt"
	"os"
	"strings"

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

// ResolveRole resolves the configured provider and model for role using
// config/ai-providers.yaml (or $UKAR_AI_CONFIG_PATH) plus environment overrides.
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
	return buildAdapterForRole(rr)
}

// SelectRoleOrNil returns nil when role is unconfigured (for optional best-effort hooks).
func SelectRoleOrNil(role string) domaininference.LocalInference {
	rr, err := ResolveRole(role)
	if err != nil {
		return nil
	}
	return buildAdapterForRole(rr)
}

// SelectGroomer returns the backend configured for RoleGrooming.
func SelectGroomer() domaininference.LocalInference {
	return SelectRole(domaininference.RoleGrooming)
}

// buildAdapterForRole instantiates the generic adapter matching rr.Provider.Kind.
func buildAdapterForRole(rr domaininference.ResolvedRole) domaininference.LocalInference {
	switch strings.ToLower(strings.TrimSpace(rr.Provider.Kind)) {
	case domaininference.ProviderOllama:
		baseURL := strings.TrimSpace(rr.Provider.BaseURL)
		var client *ollamainfra.Client
		if baseURL != "" {
			client = ollamainfra.NewClientWithURL(baseURL)
		} else {
			client = ollamainfra.NewClient()
		}
		noThink := rr.Think != nil && !*rr.Think
		return ollamainfra.NewLocalInferenceWithOptions(client, rr.Model, rr.NumCtx, noThink)
	case domaininference.ProviderOpenAICompat:
		return NewOpenAICompatInference(rr.ProviderName, rr.Provider, rr.Model)
	case domaininference.ProviderCLIHeadless:
		return NewCLIHeadlessInference(rr.ProviderName, rr.Provider, rr.Model)
	default:
		return unconfiguredInference{err: fmt.Errorf("%w: %q for role %q", domaininference.ErrUnknownProvider, rr.Provider.Kind, rr.Role)}
	}
}

// SelectEmbedder returns an Embedder bound to the configured RoleEmbed model.
// Fails closed with ErrNotConfigured on Embed/EmbedBatch if unconfigured.
func SelectEmbedder(client *ollamainfra.Client) *ollamainfra.OllamaEmbedder {
	if m, err := ResolveRoleModel(domaininference.RoleEmbed); err == nil && m != "" {
		return ollamainfra.NewEmbedderForModel(client, m)
	}
	return ollamainfra.NewEmbedder(client)
}
