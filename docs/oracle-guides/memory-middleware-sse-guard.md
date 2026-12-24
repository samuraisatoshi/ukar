---
title: memory middleware sse guard guide
namespace: oracle
tags: [middleware, sse, http, golang, streaming, response-recorder, kb-hint]
domain: patterns
search_phrases:
  - memory middleware sse guard http flusher SSE streaming response recorder golang
  - sse guard post-only pattern KBHintMiddleware golang middleware SSE streaming
  - sse guard errors streaming empty events timeout middleware intercepting GET
---

## memory-middleware-sse-guard
Go HTTP middleware that wraps responses in a `responseRecorder` breaks Server-Sent Events (SSE) and streaming endpoints. The recorder does not implement `http.Flusher` or `http.Hijacker`. In Ukar, `KBHintMiddleware` in `internal/infra/httpapi/middleware_kb_hint.go` (package `httpapi`) injects `kb_hint` into error responses and repeat loops. Without `Flusher`, streaming stops at once and clients get zero events. GET and SSE endpoints return empty responses or time out, while normal POST calls still work. The root cause is replacing the original `http.ResponseWriter` (which implements `http.Flusher`) with `&responseRecorder{ResponseWriter: w, buf: &bytes.Buffer{}, code: http.StatusOK}`. Its `Write(b []byte)` writes only to `r.buf.Write(b)`. Its `WriteHeader(code)` stores only `r.code`. Neither method flushes data to the client.

## sse-guard-post-only-pattern
Production code uses the post-only pattern. At the start of `func (m *KBHintMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request)`, add `if r.Method != http.MethodPost { m.next.ServeHTTP(w, r); return }`. This lets GET and SSE requests reach the real handler with the original `http.ResponseWriter`. Only after that guard does the middleware create `rec := &responseRecorder{ResponseWriter: w, buf: &bytes.Buffer{}, code: http.StatusOK}`. It then calls `m.next.ServeHTTP(rec, r)` and inspects `rec.buf.Bytes()`. This invariant holds because every MCP tool call that can return an error uses POST, and every SSE endpoint uses GET. You do not need a path allowlist. The constructor `NewKBHintMiddleware(next http.Handler, rag *ragapp.Service, workspaceID, configPath string) http.Handler` fails open. It returns `next` unchanged when `next` or `rag` is nil, `configPath` is empty, YAML reading fails, or no pattern compiles.

## when-to-use-sse-guard
Use the post-only pattern for Go middleware that buffers response bodies on an SSE server. This includes logging, audit, token-counting, and enrichment middleware such as `KBHintMiddleware`. Use it when one middleware chain serves both JSON tool calls over POST and event streams over GET. In Ukar, the real SSE routes are `/tools/agent.receive` (GET) and `/a2a/tasks/{id}/stream` (GET). You do not need this guard if middleware reads only the request or if the server has no streaming routes. Rare case: if a server streams SSE over POST, check `r.Header.Get("Accept") == "text/event-stream"` instead.

## errors-sse-guard
- Empty SSE stream (client receives 0 events): middleware wraps a GET request in a `responseRecorder` without `http.Flusher`. Fix it by adding `if r.Method != http.MethodPost` at the top of `ServeHTTP`.
- Immediate SSE timeout: flushes do not reach the client because the recorder lacks `Flush()`. Apply the same guard.
- HTTP 500 on SSE endpoints: the handler runs type assertion `w.(http.Flusher)` against the recorder and fails.
- Diagnostic signature: POST calls succeed while GET streaming fails. That confirms a recorder issue on the SSE path.

## sse-guard-failed-attempts
Ukar tried and rejected two approaches (`CD-941`). First, implementing `http.Flusher` on `responseRecorder` adds complexity with no real gain. The recorder still buffers the body in `buf` before inspection, so events do not stream in real time. Second, skipping SSE routes by path prefix is fragile and breaks silently when new routes appear. The tested prefixes (`/agents/`, `/swarm/events`, `/system/bash`) missed the real SSE routes (`/tools/agent.receive` GET and `/a2a/tasks/{id}/stream` GET). Filtering by HTTP method (buffer POST, pass GET) is the only stable invariant.
