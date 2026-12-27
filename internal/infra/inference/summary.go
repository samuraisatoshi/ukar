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

// fixedModelInference forces req.Model when the caller left it empty, so a
// request-driven backend (claude-cli reads req.Model) can be pinned to a single
// model (e.g. "haiku") even when the caller's CompletionRequest carries no Model.
// An explicit non-empty req.Model from the caller is preserved.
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

// fallbackInference tries primary; on ANY error it logs a warning and tries
// secondary. This is a RUNTIME fallback (per-call), unlike SelectCompleter/
// SelectReasoner which only choose a backend at construction time by env
// presence — so a configured-but-unreachable Ollama (local AND cloud down)
// degrades to the secondary instead of failing the call.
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
		f.log.Warn("summary primary backend failed; falling back to claude-cli", "err", err)
	}
	return f.secondary.Complete(ctx, req)
}

// SelectSummarizer returns the summariser backend with a runtime fallback chain:
// Ollama (summary model, default gemma4:31b-cloud) → Claude CLI (Haiku) when the
// primary call errors. When only one backend is available it is used directly;
// when neither is, a noop that fails every call is returned (missing config is
// fatal per guardrails — callers surface the error rather than silent output).
//
// Scope: the runbook log summariser (EP-SUMMARIZATION, CD-SUMMARIZER-WIRE-GEMMA-
// FALLBACK). NewReasoningInference and other reasoning consumers are unchanged.
func SelectSummarizer(logger *slog.Logger) domaininference.LocalInference {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("UKAR_AI_PROVIDER")))
	var primary domaininference.LocalInference
	switch {
	case provider == "magnitude":
		model := strings.TrimSpace(os.Getenv("MAGNITUDE_SUMMARY_MODEL"))
		if model == "" {
			model = strings.TrimSpace(os.Getenv("MAGNITUDE_MODEL"))
		}
		primary = magnitude.NewLocalInferenceForModel(magnitude.NewClient(), model)
	case provider != "claude-cli" && strings.TrimSpace(os.Getenv("OLLAMA_URL")) != "":
		if m := summaryModel(); m != "" {
			primary = ollamainfra.NewLocalInferenceForModel(ollamainfra.NewClient(), m)
		}
	case provider != "claude-cli" && strings.TrimSpace(os.Getenv("MAGNITUDE_URL")) != "":
		model := strings.TrimSpace(os.Getenv("MAGNITUDE_SUMMARY_MODEL"))
		if model == "" {
			model = strings.TrimSpace(os.Getenv("MAGNITUDE_MODEL"))
		}
		primary = magnitude.NewLocalInferenceForModel(magnitude.NewClient(), model)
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
