package reflexion

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/prompts"
	domain "github.com/samuraisatoshi/ukar/internal/domain/reflexion"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// reflexionMaxTokens caps producer/reviewer completions. Thinking models
// (gpt-oss:20b and siblings) can exhaust a small num_predict budget inside
// their internal reasoning before ever emitting the JSON body, truncating the
// response mid-object — the previous unset budget was the root cause of
// "unexpected end of JSON input" failures in production (CD-REFLEXION-OLLAMA-RELIABILITY).
// 5000 mirrors the margin already proven sufficient for gpt-oss:20b in
// SddTlaClassifier (CD-652).
const reflexionMaxTokens = 5000

// OllamaProducer implements domain.ProducerPort via the shared ollama.Client —
// inheriting its Cloud/local routing ("-cloud" model suffix), usage-limit
// cooldown fallback, and num_predict-aware Complete — instead of a hand-rolled
// HTTP client with no token budget and a fixed local-only endpoint
// (CD-REFLEXION-OLLAMA-RELIABILITY).
type OllamaProducer struct {
	client *ollama.Client
}

// NewOllamaProducer creates an OllamaProducer backed by client.
func NewOllamaProducer(client *ollama.Client) *OllamaProducer {
	return &OllamaProducer{client: client}
}

// resolveInference picks the LocalInference serving model: the reasoning
// default (gpt-oss:20b-cloud, or $OLLAMA_REASONING_MODEL) when the caller
// leaves model empty, otherwise the caller's explicit choice — e.g. a local
// model name for offline use, or another "-cloud" model.
func resolveInference(client *ollama.Client, model string) inference.LocalInference {
	if model == "" {
		return ollama.NewReasoningInference(client)
	}
	return ollama.NewLocalInferenceForModel(client, model)
}

// Produce calls Ollama with a JSON-schema-enforcing prompt and parses the result.
func (p *OllamaProducer) Produce(ctx context.Context, question string, enrichment map[string]string, model string) (*domain.ThinkResult, error) {
	vars := map[string]any{"Question": question}
	if len(enrichment) > 0 {
		var sb strings.Builder
		for k, v := range enrichment {
			fmt.Fprintf(&sb, "  %s: %s\n", k, v)
		}
		vars["Context"] = sb.String()
	}
	rendered, err := prompts.DefaultRegistry.Render("reflexion/producer", vars)
	if err != nil {
		return nil, fmt.Errorf("prompts: reflexion/producer: %w", err)
	}
	// reflexion/producer.prompt has no "---" delimiter, so Render puts the
	// entire templated text in System and leaves User empty (parsePromptFile,
	// registry.go) — concatenate exactly as the pre-CD-REFLEXION-OLLAMA-RELIABILITY
	// hand-rolled client did, rather than sending an empty Prompt (rejected by
	// inference.LocalInference.Complete's ErrEmptyInput guard).
	prompt := rendered.User
	if rendered.System != "" {
		prompt = rendered.System + "\n\n" + rendered.User
	}

	raw, err := resolveInference(p.client, model).Complete(ctx, inference.CompletionRequest{
		Prompt:    prompt,
		MaxTokens: reflexionMaxTokens,
	})
	if err != nil {
		return nil, fmt.Errorf("ollama producer call failed: %w", err)
	}

	result, err := parseThinkResult(raw)
	if err != nil {
		return nil, fmt.Errorf("producer response parse failed: %w\nraw excerpt: %.200s", err, raw)
	}
	return result, nil
}

// ── internal ─────────────────────────────────────────────────────────────────

func extractJSONBlock(text string) string {
	text = strings.TrimSpace(text)

	// Strip markdown fences
	if idx := strings.Index(text, "```json"); idx != -1 {
		start := idx + len("```json")
		end := strings.Index(text[start:], "```")
		if end != -1 {
			return strings.TrimSpace(text[start : start+end])
		}
		return strings.TrimSpace(text[start:])
	}
	if idx := strings.Index(text, "```"); idx != -1 {
		start := idx + 3
		end := strings.Index(text[start:], "```")
		if end != -1 {
			candidate := strings.TrimSpace(text[start : start+end])
			if strings.HasPrefix(candidate, "{") {
				return candidate
			}
		}
	}

	// For thinking-style models: find last complete { ... } block
	lastClose := strings.LastIndex(text, "}")
	if lastClose == -1 {
		return text
	}
	depth := 0
	for i := lastClose; i >= 0; i-- {
		switch text[i] {
		case '}':
			depth++
		case '{':
			depth--
		}
		if depth == 0 {
			return text[i : lastClose+1]
		}
	}
	return text
}

func parseThinkResult(raw string) (*domain.ThinkResult, error) {
	jsonStr := extractJSONBlock(raw)
	var result domain.ThinkResult
	if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
		return nil, err
	}
	if result.Analysis == "" {
		return nil, fmt.Errorf("missing required field: analysis")
	}
	return &result, nil
}
