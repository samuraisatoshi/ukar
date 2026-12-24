# ukar-viewer

A live viewer for **ukar-core**: a Next.js (App Router) app that consumes the
core over a **tRPC BFF**. The browser speaks tRPC to the Next server; the
server forwards to a running `ukar-core` instance via its `/tools/*` HTTP API.
The viewer holds **no business logic** — it is a thin, read-only window onto
the core's state (kanban board now; deploy/drift next).

> Part of EP-007. The Go core is **not** modified by the viewer (BFF-only).

## Architecture

```
browser ──tRPC──▶ Next server (BFF) ──HTTP /tools/*──▶ ukar-core
```

- `src/server/coreClient.ts` — server-only typed HTTP client for ukar-core.
  Reads `UKAR_CORE_URL` (default `http://127.0.0.1:8080`); tool failures throw
  a typed `CoreError`. Fail-fast on an invalid `UKAR_CORE_URL`.
- tRPC server + `board` router — added in CD-076.
- tRPC client + read-only board page — added in CD-077.

## Develop

```bash
cd viewer
npm install
UKAR_CORE_URL=http://127.0.0.1:8080 npm run dev   # http://localhost:3000
npm run typecheck   # tsc --noEmit
npm run test        # vitest (offline, fetch mocked)
npm run build       # Next production build
```

## Security

- No secrets in the repo or env files; `UKAR_CORE_URL` is the only config and
  carries no credentials. Error messages surface only HTTP status + the core's
  own sanitised message — request bodies are never echoed.
