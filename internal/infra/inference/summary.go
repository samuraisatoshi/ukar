package inference

import (
	"context"
	"log/slog"
	"os"
	"strings"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/claudecli"
	"github.com/samuraisatoshi/ukar/internal/infra/magnitude"
	ollamainfra "github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// summaryModel resolves the summariser model strictly from config/env (fail-closed if empty).
func summaryModel() string {
	if m := strings.TrimSpace(os.Getenv("OLLAMA_SUMMARY_MODEL")); m != "" {
		return m
	}
	if m, err := ResolveRoleModel(domaininference.RoleSummary); err == nil {
		return m
	}
	return ""
}

// fixedModelInference forces req.Model when the caller left it empty.
type fixedModelInference struct {
	inner domaininference.LocalInference
	model string
}

func (f fixedModelInference) Complete(ctx context.Context, req domaininference.CompletionRequest) (string, error) {
	if req.Model == "" {
		req.Model = f.model
	}
	return f.inner.Complete(ctx, req)
}

// fallbackInference tries primary; on ANY error it logs a warning and tries secondary.
type fallbackInference struct {
	primary   domaininference.LocalInference
	secondary domaininference.LocalInference
	log       *slog.Logger
}

func (f fallbackInference) Complete(ctx context.Context, req domaininference.CompletionRequest) (string, error) {
	out, err := f.primary.Complete(ctx, req)
	if err == nil {
		return out, nil
	}
	if f.log != nil {
		f.log.Warn("summary primary backend failed; falling back to secondary", "err", err)
	}
	return f.secondary.Complete(ctx, req)
}

// SelectSummarizer returns the summariser backend honoring heterogeneous per-role routing in
// ai-providers.yaml as well as legacy Ollama/Magnitude/Claude CLI paths.
func SelectSummarizer(logger *slog.Logger) domaininference.LocalInference {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("UKAR_AI_PROVIDER")))
	hasOllama := strings.TrimSpace(os.Getenv("OLLAMA_URL")) != ""
	hasMagnitude := strings.TrimSpace(os.Getenv("MAGNITUDE_URL")) != ""

	var primary domaininference.LocalInference
	switch {
	case provider != "" && provider != "auto" && provider != "ollama" && provider != "magnitude" && provider != "claude-cli":
		primary = SelectRoleOrNil(domaininference.RoleSummary)
	case provider == "" || provider == "auto":
		if rr, err := ResolveRole(domaininference.RoleSummary); err == nil && isRemoteOrNonOllamaRole(rr) {
			primary = BuildAdapterForRole(rr)
		} else if !hasOllama && !hasMagnitude {
			if defName, _, ok := ActiveProviderName(); ok && !strings.EqualFold(defName, "ollama") {
				primary = SelectRoleOrNil(domaininference.RoleSummary)
			}
		} else if hasOllama {
			if m := summaryModel(); m != "" {
				primary = ollamainfra.NewLocalInferenceForModel(ollamainfra.NewClient(), m)
			}
		} else if hasMagnitude {
			model := strings.TrimSpace(os.Getenv("MAGNITUDE_SUMMARY_MODEL"))
			if model == "" {
				model = strings.TrimSpace(os.Getenv("MAGNITUDE_MODEL"))
			}
			primary = magnitude.NewLocalInferenceForModel(magnitude.NewClient(), model)
		}
	case provider == "magnitude":
		model := strings.TrimSpace(os.Getenv("MAGNITUDE_SUMMARY_MODEL"))
		if model == "" {
			model = strings.TrimSpace(os.Getenv("MAGNITUDE_MODEL"))
		}
		primary = magnitude.NewLocalInferenceForModel(magnitude.NewClient(), model)
	case provider == "ollama" && hasOllama:
		if m := summaryModel(); m != "" {
			primary = ollamainfra.NewLocalInferenceForModel(ollamainfra.NewClient(), m)
		}
	}
	var secondary domaininference.LocalInference
	if claudecli.Available() {
		if model := strings.TrimSpace(os.Getenv("UKAR_AI_SUMMARY_FALLBACK_MODEL")); model != "" {
			secondary = fixedModelInference{inner: claudecli.New(), model: model}
		} else {
			secondary = claudecli.New()
		}
	}

	switch {
	case primary != nil && secondary != nil:
		return fallbackInference{primary: primary, secondary: secondary, log: logger}
	case primary != nil:
		return primary
	case secondary != nil:
		return secondary
	default:
		return noopCompleter{}
	}
}
