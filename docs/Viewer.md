# Viewer (EP-007)

`ukar-viewer` is a Next.js (App Router) app that gives a live, read-only view of `ukar-core`.
The browser sends **tRPC** requests to an in-app BFF.
The BFF forwards requests to a running `ukar-core` over its `/tools/*` HTTP API.
The viewer has **no business logic** and **never changes the Go core**. It acts as a BFF only.

> The viewer lives in `viewer/`. It is a separate Node package from `ukar-mcp` and is not part of the Go binary.

## Architecture

```
browser ──tRPC──▶ Next server (BFF) ──HTTP /tools/*──▶ ukar-core
```

- **Server-only core client** (`src/server/coreClient.ts`): Reads `UKAR_CORE_URL` (default `http://127.0.0.1:8080`) and sends POST requests to `/tools/<suffix>`. Throws a typed `CoreError` on non-2xx or transport errors. Fails fast on an invalid `UKAR_CORE_URL` and uses no fake fallback. Never logs secrets. Error messages include only the HTTP status and the sanitized text from `ukar-core`.
- **tRPC BFF** (`src/server/trpc.ts`, `routers/*`): Creates a per-request context that holds the core client. Routers convert PascalCase payloads from `ukar-core` into stable camelCase DTOs. They convert core errors into typed tRPC errors with `coreErrorToTRPC`: `404` -> `NOT_FOUND`, `422` -> `BAD_REQUEST`, transport or `5xx` -> `INTERNAL_SERVER_ERROR`. The Next fetch adapter exposes the BFF at `/api/trpc`.
- **Browser client** (`src/lib/trpc.ts`, `src/app/providers.tsx`): Shares only the `AppRouter` type with the client. Uses `react-query`, `httpBatchLink`, and `superjson`.

## board.view sequence

::: mermaid
sequenceDiagram
    participant B as Browser (react-query)
    participant N as Next BFF (tRPC)
    participant C as ukar-core
    B->>N: board.view({ includeDone })
    N->>C: POST /tools/kanban.board-view
    C-->>N: BoardView (PascalCase)
    Note over N: zod-validate → camelCase DTO (workspace/columns/cards + WIP count)
    N-->>B: BoardDTO
    loop every BOARD_POLL_MS (paused on error)
        B->>N: board.view (refetch)
    end
:::

## Routers

- **`board.*`**: `board.view({ includeDone })` calls `kanban.board-view`. It returns `{ workspace, columns[{ status, title, limit, count, cards[] }] }`.
- **`deploy.*` (read-only)**: `deploy.pipeline({ id })` combines `deploy.pipeline-status` and `deploy.gate-list`. It returns `{ id, service, env, status, stage, version, history[], gates[] }`. `deploy.manifests({ env? })` calls `deploy.manifest-list` and returns slim `{ service, env }` references. It exposes **no deploy mutations** (no promote, rollback, or gate actions).

## Real-time

Real-time updates use **client-side polling** (`react-query` `refetchInterval` set to `BOARD_POLL_MS`, default `3s`).
The Go core needs no change and the BFF stays stateless.
Polling stops while a query is in error state so the client does not overload a down `ukar-core`.
Polling starts again when `ukar-core` recovers.
A future change could add SSE or server push to `ukar-core`.

## Pages

- **`/`**: Live kanban board. Shows one column for each status with WIP `count/limit` and card badges (priority, epic, sprint, agent). Includes a `"live · updated Ns ago"` indicator and a manual Refresh button.
- **`/deploy`**: Accepts a pipeline ID (or `?id=` query parameter). Shows live status, stage, version, a gate list with status colors, and a history timeline.

Both pages define explicit **loading**, **empty**, and **error** states.
When `ukar-core` fails, the page shows the core message (`role="alert"`).
It never shows a blank page or fake board or pipeline data.

## Security

- Store no secrets in the repository or environment. `UKAR_CORE_URL` is the only config value and holds no credentials.
- The core client runs on the server only. It never logs request bodies.
- `ukar-core` masks deploy secrets.
- The viewer maps only safe manifest fields (`service` and `env`). It never requests or renders environment variable values or secret values.
- Use Azure DevOps only. Do not use GitHub.

## Develop

```bash
cd viewer
npm install
UKAR_CORE_URL=http://127.0.0.1:8080 npm run dev   # http://localhost:3000
npm run typecheck   # tsc --noEmit
npm run test        # vitest (offline, fetch / coreClient mocked)
npm run build       # Next production build
```
