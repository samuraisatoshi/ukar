// Package inference centralizes provider selection across declarative ai-providers.yaml
// (heterogeneous per-role routing across ollama_cloud, xai_responses, opencode_zen, gemini_api,
// cli_headless, openai_compat, and ollama) and legacy environment variables
// (UKAR_AI_PROVIDER / OLLAMA_URL / MAGNITUDE_URL -> claude-cli -> noop).
package inference

import (
	"context"
	"errors"
	"os"
	"strings"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/claudecli"
	"github.com/samuraisatoshi/ukar/internal/infra/magnitude"
	ollamainfra "github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

func isRemoteOrNonOllamaRole(rr domaininference.ResolvedRole) bool {
	kind := strings.ToLower(strings.TrimSpace(rr.Provider.Kind))
	if kind != domaininference.ProviderOllama {
		return true
	}
	return strings.TrimSpace(rr.Provider.APIKeyEnv) != ""
}

func selectBackend(reasoning bool) domaininference.LocalInference {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("UKAR_AI_PROVIDER")))
	hasOllama := strings.TrimSpace(os.Getenv("OLLAMA_URL")) != ""
	hasMagnitude := strings.TrimSpace(os.Getenv("MAGNITUDE_URL")) != ""

	role := domaininference.RoleSimple
	if reasoning {
		role = domaininference.RoleReasoning
	}

	makeOllama := func() domaininference.LocalInference {
		if reasoning {
			return ollamainfra.NewReasoningInference(ollamainfra.NewClient())
		}
		return ollamainfra.NewLocalInference(ollamainfra.NewClient())
	}
	makeMagnitude := func() domaininference.LocalInference {
		if reasoning {
			return magnitude.NewReasoningInference(magnitude.NewClient())
		}
		return magnitude.NewLocalInference(magnitude.NewClient())
	}

	switch provider {
	case "magnitude":
		return makeMagnitude()
	case "ollama":
		return makeOllama()
	case "claude-cli":
		if claudecli.Available() {
			return claudecli.New()
		}
		return nil
	case "", "auto":
		// Per-role declarative routing takes precedence even if OLLAMA_URL is set for another role (e.g. embed).
		if rr, err := ResolveRole(role); err == nil && isRemoteOrNonOllamaRole(rr) {
			return BuildAdapterForRole(rr)
		}
		if !hasOllama && !hasMagnitude {
			if defName, _, ok := ActiveProviderName(); ok && !strings.EqualFold(defName, "ollama") {
				if inf := SelectRoleOrNil(role); inf != nil {
					return inf
				}
			}
		}
		switch {
		case hasOllama:
			return makeOllama()
		case hasMagnitude:
			return makeMagnitude()
		case claudecli.Available():
			return claudecli.New()
		default:
			return nil
		}
	default:
		// Any other explicit provider name resolves declaratively from ai-providers.yaml.
		return SelectRoleOrNil(role)
	}
}

// SelectCompleter returns the inference backend for short, low-effort completions.
func SelectCompleter() domaininference.LocalInference {
	if b := selectBackend(false); b != nil {
		return b
	}
	return noopCompleter{}
}

// SelectReasoner returns the inference backend for multi-step reasoning.
func SelectReasoner() domaininference.LocalInference {
	if b := selectBackend(true); b != nil {
		return b
	}
	return noopCompleter{}
}

// SelectCompleterOrNil returns nil when no inference backend is configured.
func SelectCompleterOrNil() domaininference.LocalInference {
	return selectBackend(false)
}

// SelectReasonerOrNil returns nil when no inference backend is configured.
func SelectReasonerOrNil() domaininference.LocalInference {
	return selectBackend(true)
}

// SelectCompleterOr returns fallback when no backend is configured.
func SelectCompleterOr(fallback domaininference.LocalInference) domaininference.LocalInference {
	if b := selectBackend(false); b != nil {
		return b
	}
	return fallback
}

// noopCompleter returns an error when no inference provider is configured.
type noopCompleter struct{}

func (noopCompleter) Complete(_ context.Context, _ domaininference.CompletionRequest) (string, error) {
	return "", errors.New("AI inference not configured: configure ai-providers.yaml (ukar-cli ai configure), UKAR_AI_PROVIDER, OLLAMA_URL, MAGNITUDE_URL, or install a supported CLI")
}
