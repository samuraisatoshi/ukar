---
title: ollama reasoning for json extraction guide
namespace: oracle
tags: [ollama, reasoning, json-extraction, gpt-oss, llama3, inference, local-llm]
domain: patterns
search_phrases:
  - ollama reasoning json extraction gpt-oss llama3 local inference schema complex
  - ollama reasoning NewReasoningInference NewLocalInference when to use JSON
  - ollama reasoning errors empty input empty response model not found timeout
---

## ollama-reasoning-json-extraction
Structured JSON extraction from free text fails often with `llama3.2` on complex schemas. Nested arrays, interdependent optional fields, more than 5 fields, or conditional enums cause hallucinated fields, swapped types, and dropped optionals. In Ukar, switch the local inference constructor. Call `ollama.NewReasoningInference(client)` instead of `ollama.NewLocalInference(client)` when a task needs reliable JSON. Both constructors live in `internal/infra/ollama/local_inference.go` (package `ollama`, import `ukar-core/internal/infra/ollama`). Both return `*OllamaLocalInference`, which implements `inference.LocalInference` in `ukar-core/internal/domain/inference`. The default reasoning model is `gpt-oss:20b`. The default simple model is `llama3.2`.

## ollama-reasoning-inference-setup
Create the client with `client := ollama.NewClient()`. Then create the engine with `llm := ollama.NewReasoningInference(client)`. The signature `NewReasoningInference(client *Client) *OllamaLocalInference` takes no schema and no model name. It reads `$OLLAMA_REASONING_MODEL` and falls back to `defaultReasoningModel = "gpt-oss:20b"`. The simple constructor reads `$OLLAMA_SIMPLE_MODEL` and falls back to `llama3.2`. Extraction calls `Complete(ctx context.Context, req inference.CompletionRequest) (string, error)`. `CompletionRequest` has fields `Prompt` (required), `System`, `MaxTokens`, `Temperature *float64`, and `Seed *int`. For deterministic JSON, pass both `Temperature` and `Seed` (`CD-770`). The backend has no JSON schema enforcement. Put the schema in the prompt or system text, then parse the returned string in the caller. Models stay warm via `keep_alive` (`$OLLAMA_KEEP_ALIVE`, default `"10m"`).

## when-to-use-ollama-reasoning
Use `NewReasoningInference` (`gpt-oss:20b`) for complex schemas with nested arrays or more than 5 fields. Also use it for interdependent optional fields or ambiguous text. Typical cases include formal analysis, spec generation, SDD+TLA classification, and distilling scope docs into KB entries (`failed_attempts`, `context`, `counter_conditions`). Use `NewLocalInference` (`llama3.2`) for simple schemas with fewer than 5 fields and no nesting. It also fits yes/no classification, numeric scores, and short completions, and runs much faster. When latency is critical and the JSON schema is simple, test `llama3.2` first.

## errors-ollama-reasoning
- `Complete` returns `inference.ErrEmptyInput` (`"inference: empty input"`) when `req.Prompt` is empty. Validate input before calling.
- It returns `"ollama: model %s returned empty response"` when the model returns an empty string. This indicates an unloaded model or a degenerate prompt.
- Ollama transport error `model not found`: fix it with `ollama pull gpt-oss:20b`.
- Persistent malformed JSON means the schema is too complex for one call. Split it into two sequential `Complete` calls with smaller schemas.
- `context.Context` controls inference timeouts; the backend sets no fixed timeout. Increase the context deadline (for example, 30s) because `gpt-oss:20b` internal reasoning takes longer.

## ollama-reasoning-cost
`gpt-oss:20b` runs locally through Ollama with zero API cost ($0). However, it runs about 3 to 8 times slower than `llama3.2`. A typical call takes 3 to 8 seconds instead of 0.5 to 1 second. `NewReasoningInference` uses roughly 800 to 1500 tokens per call, while `NewLocalInference` uses 400 to 800 tokens. The default `keep_alive` of `"10m"` keeps the model warm during active use and cuts reload cost between nearby calls. You trade higher latency and token count for reliable structured JSON. Use reasoning only when the schema requires it.
