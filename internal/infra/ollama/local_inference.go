package ollama

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const (
	defaultKeepAlive = "10m"
)

// OllamaLocalInference implements inference.LocalInference via /api/generate.
// It runs token-heavy, low-complexity tasks on a local model to save tokens.
type OllamaLocalInference struct {
	client *Client
	model  string
	numCtx int // 0 = model default; >0 caps num_ctx (see NewLocalInferenceForModelWithCtx)
	// noThink sends "think": false (see NewLocalInferenceForModelNoThink).
	noThink bool
}

var _ inference.LocalInference = (*OllamaLocalInference)(nil)

// NewLocalInference builds an OllamaLocalInference for summarisation and
// classification tasks from $OLLAMA_SIMPLE_MODEL. If empty, Complete fails
// closed with inference.ErrNotConfigured (never falls back to a hardcoded model).
func NewLocalInference(client *Client) *OllamaLocalInference {
	return &OllamaLocalInference{client: client, model: strings.TrimSpace(os.Getenv("OLLAMA_SIMPLE_MODEL"))}
}

// NewReasoningInference builds an OllamaLocalInference for structured reasoning
// tasks from $OLLAMA_REASONING_MODEL. If empty, Complete fails closed with
// inference.ErrNotConfigured (never falls back to a hardcoded model).
func NewReasoningInference(client *Client) *OllamaLocalInference {
	return &OllamaLocalInference{client: client, model: strings.TrimSpace(os.Getenv("OLLAMA_REASONING_MODEL"))}
}

// NewLocalInferenceWithOptions builds an OllamaLocalInference pinned to an
// explicit model with optional num_ctx cap and think-off mode.
func NewLocalInferenceWithOptions(client *Client, model string, numCtx int, noThink bool) *OllamaLocalInference {
	li := &OllamaLocalInference{client: client, model: strings.TrimSpace(model), noThink: noThink}
	if numCtx > 0 {
		li.numCtx = numCtx
	}
	return li
}

// NewLocalInferenceForModel builds an OllamaLocalInference pinned to an
// explicit model, bypassing the two fixed-purpose env-var lookups above
// (NewLocalInference/NewReasoningInference) — for callers needing a third,
// distinct model (e.g. CD-VAULT-DEDUP-TOOL's fast triage pass, separate from
// both the default simple and reasoning models).
func NewLocalInferenceForModel(client *Client, model string) *OllamaLocalInference {
	return &OllamaLocalInference{client: client, model: model}
}

// NewLocalInferenceForModelWithCtx is NewLocalInferenceForModel plus an explicit
// num_ctx cap applied to every Complete call — for short-prompt classification
// judges where a small context window sharply reduces resident KV-cache memory
// (CD-RUNBOOKFORGE-FUZZY-ENABLE). numCtx<=0 keeps the model default.
func NewLocalInferenceForModelWithCtx(client *Client, model string, numCtx int) *OllamaLocalInference {
	li := &OllamaLocalInference{client: client, model: model}
	if numCtx > 0 {
		li.numCtx = numCtx
	}
	return li
}

// NewLocalInferenceForModelNoThink is NewLocalInferenceForModel with the reasoning of the model turned off ("think": false).
// A thinking model spends tokens on reasoning first. For a short structured answer the reasoning costs about 2 minutes
// and the whole budget, with no gain on the checks of doc_summarize (live check, CD-DOC-SUMMARIZE-TOOL-D1).
// The other constructors send no think field, so no other caller changes.
func NewLocalInferenceForModelNoThink(client *Client, model string) *OllamaLocalInference {
	return &OllamaLocalInference{client: client, model: model, noThink: true}
}

type generateOptions struct {
	NumPredict int `json:"num_predict,omitempty"`
	// NumCtx caps the context window (Ollama num_ctx). 0 = model default. A small
	// value sharply cuts resident KV-cache memory for short-prompt classification
	// judges (CD-RUNBOOKFORGE-FUZZY-ENABLE).
	NumCtx int `json:"num_ctx,omitempty"`
	// Temperature/Seed pin determinism for classification tasks (CD-770).
	// Pointers + omitempty so an explicit temperature=0 is still sent (a bare
	// float64 0 would be dropped by omitempty).
	Temperature *float64 `json:"temperature,omitempty"`
	Seed        *int     `json:"seed,omitempty"`
	// TopP and TopK limit the sampling pool. Pointers, so that an unset value is not sent.
	TopP *float64 `json:"top_p,omitempty"`
	TopK *int     `json:"top_k,omitempty"`
}

type generateRequest struct {
	Model     string           `json:"model"`
	Prompt    string           `json:"prompt"`
	System    string           `json:"system,omitempty"`
	Stream    bool             `json:"stream"`
	Options   *generateOptions `json:"options,omitempty"`
	KeepAlive string           `json:"keep_alive,omitempty"`
	// Think false turns the reasoning of a thinking model off. A pointer, so that an explicit false is still sent.
	Think *bool `json:"think,omitempty"`
}

// resolveKeepAlive returns the value for the keep_alive field: $OLLAMA_KEEP_ALIVE
// when set, otherwise defaultKeepAlive ("10m"). This keeps models warm during
// active use while letting Ollama unload them when idle.
func resolveKeepAlive() string {
	if v := os.Getenv("OLLAMA_KEEP_ALIVE"); v != "" {
		return v
	}
	return defaultKeepAlive
}

type generateResponse struct {
	Response string `json:"response"`
	// Thinking holds the reasoning of a thinking model. It counts against num_predict, and the adapter never returns it.
	Thinking   string `json:"thinking"`
	DoneReason string `json:"done_reason"`
}

// Complete returns the model completion for req. Models suffixed "-cloud"
// route to Ollama Cloud when the ollama.cloud credential file is configured
// (CD-OLLAMA-CLOUD-GATEWAY); everything else runs on the local server.
func (l *OllamaLocalInference) Complete(ctx context.Context, req inference.CompletionRequest) (string, error) {
	if req.Prompt == "" {
		return "", inference.ErrEmptyInput
	}
	targetModel := strings.TrimSpace(req.Model)
	if targetModel == "" {
		targetModel = strings.TrimSpace(l.model)
	}
	if targetModel == "" {
		return "", fmt.Errorf("%w: ollama model is not configured (set roles.<role>.model in config/ai-providers.yaml or OLLAMA_SIMPLE_MODEL/OLLAMA_REASONING_MODEL)", inference.ErrNotConfigured)
	}
	client, model, err := l.client.ForModel(targetModel)
	if err != nil {
		return "", err
	}
	gr := generateRequest{Model: model, Prompt: req.Prompt, System: req.System, Stream: false, KeepAlive: resolveKeepAlive()}
	if l.noThink {
		off := false
		gr.Think = &off
	}
	if req.MaxTokens > 0 || req.Temperature != nil || req.Seed != nil || req.TopP != nil || req.TopK != nil || l.numCtx > 0 {
		gr.Options = &generateOptions{
			NumPredict:  req.MaxTokens,
			NumCtx:      l.numCtx,
			Temperature: req.Temperature,
			Seed:        req.Seed,
			TopP:        req.TopP,
			TopK:        req.TopK,
		}
	}
	var out generateResponse
	if err := client.postJSON(ctx, "/api/generate", gr, &out); err != nil {
		// Ollama Cloud usage limit (free tier: cooldown 4h/1w): park the cloud
		// and retry ONCE on the local server with the fallback model — loud,
		// never silent. Any other error keeps the original no-fallback rule.
		if cooldown, isLimit := AsLimitError(err); isLimit && client.IsCloud() {
			client.StartCooldown(cooldown)
			fb := client.localFallback(model)
			slog.Warn("ollama cloud atingiu limite de uso — fallback para o local",
				"cloud_model", model, "fallback_model", fb, "cooldown", cooldown.String())
			gr.Model = fb
			if err := l.client.postJSON(ctx, "/api/generate", gr, &out); err != nil {
				return "", fmt.Errorf("ollama: cloud em limite e fallback local %q falhou: %w", fb, err)
			}
		} else {
			return "", err
		}
	}
	if strings.TrimSpace(out.Response) == "" {
		if out.DoneReason == "length" {
			// A thinking model spends tokens on reasoning first. The budget ended before the answer began.
			return "", fmt.Errorf("ollama: model %s used the whole token budget (%d tokens) before it wrote an answer: it wrote %d characters of reasoning and none of answer",
				l.model, req.MaxTokens, len(out.Thinking))
		}
		return "", fmt.Errorf("ollama: model %s returned empty response", l.model)
	}
	return out.Response, nil
}
