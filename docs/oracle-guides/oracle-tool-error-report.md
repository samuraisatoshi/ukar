title: "oracle.tool-error-report - frequency-ranked queue of recorded tool-execution errors"
namespace: oracle
domain: tools
tags: [oracle, tool-error, diagnostics, middleware, queue]
related_tools: [oracle.tool-error-report, oracle.gaps-report, oracle.stale-report]
search_phrases:
  - "which MCP tools are failing the most right now"
  - "aggregate tool execution errors by status code"
  - "oracle.tool-error-report example"
  - "diagnose repeated 500/404 errors across tools"

## oracle-tool-error-report

`oracle.tool-error-report` aggregates errors recorded by `ToolErrorMiddleware` (every `/tools/*` request returning a non-2xx status). It groups results by `(tool_name, status_code)` and sorts by `count` descending.

This read-only queue shows what fails most often right now. It matches the role of `oracle.gaps-report` for search misses (`CD-ORACLE-ERROR-CONSULT`).

The Go handler (`internal/infra/httpapi/oracle/handler_tool_error_report.go`, `POST /tools/oracle.tool-error-report`) existed from the original card. `CD-ORACLE-STALE-BACKLOG-CLEANUP` later wired it into `ukar-mcp/src/tools`. Before that fix, callers reached it only via raw HTTP, not MCP.

## oracle-tool-error-report-parameters

None. The handler ignores the request body (`{}`).

## oracle-tool-error-report-example

```bash
curl -X POST http://127.0.0.1:6583/tools/oracle.tool-error-report -d '{}'
# -> 200 {"total_errors":5000,"groups":[{"tool_name":"agent.receive","status_code":500,"count":4944}, ...]}
```

## oracle-tool-error-report-errors

Returns `500 Internal Server Error` when `toolerror.ReportService.Report` fails (for example, when Postgres is unavailable). No input validation exists, so no other error path exists.

## oracle-tool-error-report-antipatterns

- Do not assume a high count for one `tool_name` proves a broken Go handler. Check `status_code` first. A `4xx` spike (such as `400` or `404`) usually means callers send bad or stale requests. Only a `5xx` spike points to the handler or a dependency.
- Do not poll this tool on every turn. Use it only to investigate a suspected regression. Use `healthcheck` for routine health checks.
