---
title: "system-bash-monitor: LLM analysis of bash command output in Ukar"
domain: tools
tags: [bash, analyze, monitor, diagnosis, llm, output, ukar-system]
related_tools: [bash-analyze]
search_phrases:
  - how to analyze bash command output with LLM in Ukar
  - how to diagnose build or test errors automatically in Ukar
  - how to interpret stdout and stderr with bash-analyze
  - how to get automated fix suggestions for shell errors in Ukar
  - when to use bash-analyze instead of reading output directly
  - how to run semantic analysis on command output in Ukar
---

## system-bash-monitor

`bash-analyze` in `ukar-system` analyzes shell command output with an LLM. Pass output from `system_bash` or `system_bash-output`. It returns a structured diagnosis, root cause, and fix suggestions.

Use it when output is long, ambiguous, or hard to read. The LLM adds context from the workspace and Ukar tech stack.

## system-bash-monitor-parameters

- `workspaceId`: required string.
- `command`: optional string, recommended. Provides context for the LLM.
- `stdout` and `stderr`: output strings. Provide at least one.
- `exit_code`: optional integer. Indicates command success or failure.

Response format:

```json
{
  "diagnosis": "string",
  "root_cause": "string",
  "suggestions": [{"action": "string", "priority": "high|medium|low"}],
  "severity": "error|warning|info"
}
```

## system-bash-monitor-example

```text
# Run a build command
system_bash workspaceId="UKAR" command="go build ./..."
Output: {stdout:"", stderr:"# github.com/ukar/ukar/internal/...\n./handler.go:42:9: undefined: SomeType\n", exit_code:1}

# Analyze the failure with bash-analyze
bash-analyze workspaceId="UKAR" command="go build ./..." stdout="" stderr="# github.com/ukar/ukar/internal/...\n./handler.go:42:9: undefined: SomeType\n" exit_code=1
Output:
{
  "diagnosis": "Build failed with compile error: undefined type SomeType at handler.go:42",
  "root_cause": "A recent change likely deleted or renamed SomeType",
  "suggestions": [
    {"action": "Search for renamed SomeType with domainmap_where-is", "priority": "high"},
    {"action": "Check that the required import exists in handler.go", "priority": "high"}
  ],
  "severity": "error"
}

# Analyze failing test output
bash-analyze workspaceId="UKAR" command="go test ./..." stdout="--- FAIL: TestIntegration (0.43s)\n    integration_test.go:89: expected 200, got 422\nFAIL\n" stderr="" exit_code=1
```

## system-bash-monitor-errors

- Missing both `stdout` and `stderr` returns 400 (`"output required"`).
- Output above the LLM context limit returns 422 (`"output too large — truncate before analysis"`).
- Internal LLM failure returns 503 (`"LLM unavailable"`).
- Invalid `workspaceId` returns 404.

## system-bash-monitor-antipatterns

- Do not call `bash-analyze` for trivial output such as `exit_code: 0`. Read simple output directly.
- Do not omit `command`. Without command context, the LLM gives generic suggestions.
- Do not treat `bash-analyze` output as ground truth on critical paths. Check suggestions before you apply changes.
- Filter very long build logs with `grep -E "error|FAIL"` before you call `bash-analyze`.
