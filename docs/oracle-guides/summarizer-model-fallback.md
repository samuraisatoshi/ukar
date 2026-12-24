title: "summarizer-model-fallback — log summarization model (gemma4:31b-cloud) and runtime Claude Haiku fallback"
namespace: oracle
domain: patterns
tags: [summarizer, summarization, runbook, inference, ollama, gemma4, claude-cli, haiku, fallback, inference-select, ukar-core]
related_tools: [runbook_runs, runbook_show]
search_phrases:
  - which model summarizes runbook logs in ukar
  - summarizer model gemma4 31b cloud log summarization
  - summarizer fallback when ollama is down claude haiku
  - difference between inference SelectSummarizer SelectReasoner SelectCompleter
  - how to configure summary model OLLAMA_SUMMARY_MODEL ollama.models.summary
  - why log summary does not use NewReasoningInference gpt-oss
  - cheap model summarization for large bash stdout output

## summarizer-model-fallback

`SummarizeLog` in `internal/app/runbook/logsummary.go` summarizes runbook step logs. It uses `gemma4:31b-cloud` (CD-SUMMARIZER-ACVC-MODELSEL). The ACVC campaign `runbook-summary-model` selects this cheap model as the only point on the Pareto frontier. It finishes fixtures in ~5s, compared to ~12s for `gpt-oss:20b-cloud` and ~61s for local `gpt-oss:20b`. It delivers higher fact recall and faithfulness than `gpt-oss:20b-cloud` and `llama3.2`.

`inference.SelectSummarizer(logger)` in `internal/infra/inference/summary.go` selects the model. `cmd/ukar-core/register_runbook.go` wires it into the runbook summarizer (CD-SUMMARIZER-WIRE-GEMMA-FALLBACK). This work belongs to EP-SUMMARIZATION-LAYER, an early slice of EP-071 in-environment filtering. A cheap model reads large output so only the summary enters the agent context. Current scope covers only the runbook summarizer. Future waves add `system_bash` and PTY output. `NewReasoningInference` (`gpt-oss`) and other reasoning callers do not change.

## summarizer-model-fallback-chain

`SelectSummarizer` builds a per-call runtime fallback chain. By contrast, `SelectCompleter` and `SelectReasoner` choose a backend at build time using `OLLAMA_URL`. They do not fall back to `claude-cli` when Ollama fails at runtime.

The chain works as follows:

- Primary backend: Ollama with the summary model (`gemma4:31b-cloud` by default). The `-cloud` suffix routes requests to Ollama Cloud. See the `ollama-cloud` guide.
- Secondary backend: on any primary error, the code logs `slog.Warn` and calls headless Claude CLI. It forces `Model=haiku` through `fixedModelInference` over `claudecli.ClaudeCLIInference`.
- Single backend: when only one backend exists, `SelectSummarizer` calls it directly.
- No backend: when `OLLAMA_URL` is unset and `claude` is absent from `PATH`, `noopCompleter` returns an error. `SummarizeLog` then returns a pointer to the log file and never fails the run.

Haiku serves as a rare fallback (~10-17s wall time, ~US$0.009 per call measured). Its cost and latency apply only when both local Ollama and Ollama Cloud fail.

## summarizer-model-fallback-config

The model resolves from `$OLLAMA_SUMMARY_MODEL`. If unset, the code uses `defaultSummaryModel = "gemma4:31b-cloud"` in `internal/infra/inference/summary.go`. `config/ukar.yaml` sets `ollama.models.summary: gemma4:31b-cloud` only for consistency and documentation. The constructor ignores `models.*` in YAML and uses the code default.

The Haiku fallback requires the `claude` binary in `PATH` (`claudecli.Available()`). Credentials come from the CLI login or ADC (Vertex or Bedrock). The backend removes `ANTHROPIC_API_KEY` from the environment before each call (CD-622). Cloud routing for `gemma4` uses the `ollama-cloud` gateway (`ollama.cloud` file or `ollama signin`). Embeddings stay local (`embeddinggemma`). This configuration applies only to summarization.

## summarizer-model-fallback-example

```go
// cmd/ukar-core/register_runbook.go
summarizer := inferutil.SelectSummarizer(deps.logger) // ollama(gemma4:31b-cloud) -> claude Haiku on error
svc = svc.WithSummarizer(logCompleterAdapter{inf: summarizer}, runbookapp.DefaultSummarizeOpts())
```

```bash
# Override the default gemma4:31b-cloud summary model
export OLLAMA_SUMMARY_MODEL="gpt-oss:20b-cloud"

# Test the Haiku fallback directly
claude -p "<summary prompt>" --output-format json --model haiku
```

## summarizer-model-fallback-antipatterns

- Do not rewire `NewReasoningInference` (`gpt-oss`) for log summarization. It handles slower complex reasoning and JSON tasks. Use `inference.SelectSummarizer`.
- Change the summary model with `OLLAMA_SUMMARY_MODEL`. Do not edit the reasoning constructor.
- Do not build custom summary completers for new consumers (`system_bash` or PTY). Use `SelectSummarizer` to inherit runtime fallback.
- Do not assume Ollama stays available. The Haiku fallback handles full local and cloud outages.
- Do not use Haiku as the normal path. It adds cost, latency, and ~5s cold start per call.
- Do not log `ANTHROPIC_API_KEY` or assume the backend uses it. `claude-cli` removes it and uses CLI login or ADC.
