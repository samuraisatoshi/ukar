// Package inference centralizes the provider selection and fallback chain
// (UKAR_AI_PROVIDER / OLLAMA_URL / MAGNITUDE_URL -> claude-cli -> noop) used by
// every composition root that needs a LocalInference backend.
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

func selectBackend(reasoning bool) domaininference.LocalInference {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("UKAR_AI_PROVIDER")))
	hasOllama := strings.TrimSpace(os.Getenv("OLLAMA_URL")) != ""
	hasMagnitude := strings.TrimSpace(os.Getenv("MAGNITUDE_URL")) != ""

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
	default: // "" or "auto"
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
	}
}

// SelectCompleter returns the local inference backend for short, low-effort
// completions, honoring $UKAR_AI_PROVIDER and falling back across Ollama,
// Magnitude, claude-cli, and noopCompleter.
func SelectCompleter() domaininference.LocalInference {
	if b := selectBackend(false); b != nil {
		return b
	}
	return noopCompleter{}
}

// SelectReasoner returns the local inference backend for multi-step reasoning.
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
	return "", errors.New("local inference not configured: set OLLAMA_URL, MAGNITUDE_URL, UKAR_AI_PROVIDER, or install the claude CLI")
}
