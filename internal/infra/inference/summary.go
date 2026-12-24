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

// defaultSummaryModel is the model elected for log summarisation by the ACVC
// campaign runbook-summary-model (CD-SUMMARIZER-ACVC-MODELSEL): gemma4:31b-cloud
// was the sole Pareto-frontier variant (fastest + best fact-recall/faithfulness).
const defaultSummaryModel = "gemma4:31b-cloud"

// summaryModel resolves the summariser model: $OLLAMA_SUMMARY_MODEL when set,
// otherwise the ACVC-elected default (gemma4:31b-cloud).
func summaryModel() string {
	if m := strings.TrimSpace(os.Getenv("OLLAMA_SUMMARY_MODEL")); m != "" {
		return m
	}
	return defaultSummaryModel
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
		primary = ollamainfra.NewLocalInferenceForModel(ollamainfra.NewClient(), summaryModel())
	case provider != "claude-cli" && strings.TrimSpace(os.Getenv("MAGNITUDE_URL")) != "":
		model := strings.TrimSpace(os.Getenv("MAGNITUDE_SUMMARY_MODEL"))
		if model == "" {
			model = strings.TrimSpace(os.Getenv("MAGNITUDE_MODEL"))
		}
		primary = magnitude.NewLocalInferenceForModel(magnitude.NewClient(), model)
	}
	var haiku domaininference.LocalInference
	if claudecli.Available() {
		haiku = fixedModelInference{inner: claudecli.New(), model: "haiku"}
	}

	switch {
	case primary != nil && haiku != nil:
		return fallbackInference{primary: primary, secondary: haiku, log: logger}
	case primary != nil:
		return primary
	case haiku != nil:
		return haiku
	default:
		return noopCompleter{}
	}
}
