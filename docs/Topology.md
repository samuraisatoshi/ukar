# Topology and Architecture (diagrams)

Diagrams use standard GitHub Mermaid fenced blocks. Each diagram has explanatory text after it.

## 1. Component topology

Six AI coding harnesses and optional remote agents call `ukar-core` over native Go Streamable HTTP (`/mcp/<profile>`).
`ukar-mcp` exports the embedded tool catalog at build time and stays available as a stdio fallback.
`ukar-core` uses local Ollama for inference and Postgres with pgvector for state.
GitHub hosts the repository, CI workflows, and automated releases.

```mermaid
graph TB
    H["6 Harnesses<br/>antigravity · claude-code · codex<br/>cursor · grok · opencode"] -->|Streamable HTTP /mcp/profile| CORE
    REM["Remote Agents<br/>(Tailscale + Bearer API Key)"] -->|Streamable HTTP ?tool_style=underscore| CORE
    MCP["ukar-mcp · build-time catalog exporter<br/>& stdio fallback · TypeScript · zero logic"] -.->|tool-catalog.json //go:embed| CORE
    CORE["ukar-core · Go · CGO_ENABLED=0<br/>9 MCP profiles (core: 27 tools) · ToolPolicy<br/>kanban · RAG · domain-map · iac · deploy<br/>context anti-loop · releasegov · secsurface"]
    VW["ukar-web / ukar-viewer<br/>read-only governance & board UI"] -->|HTTP /tools/*| CORE
    CORE -->|HTTP :11434| OLL["Ollama<br/>local embeddings & inference"]
    CORE -->|pgx| PG[("Postgres + pgvector<br/>vector(768)")]
    CORE -.->|release.push / preflight| GH["GitHub<br/>CI + Release Workflows"]
```

- **ukar-core** owns all business logic and serves nine native Streamable HTTP MCP profiles: `all`, `code`, `core` (`27` tools), `data`, `infra`, `kanban`, `security`, `system`, and `workspace`.
- **ukar-mcp** has zero business logic. It generates `internal/infra/mcphttp/catalog/tool-catalog.json` at build time and runs as a stdio fallback when needed. See [Multi-MCP](./Multi-MCP.md).
- **Remote agents** authenticate with Postgres-backed Bearer API keys over Tailscale and can add `?tool_style=underscore` for clients that reject dotted tool names. See [Remote-Tailscale-MCP](./Remote-Tailscale-MCP.md).
- **Anti-loop context ledger** (`internal/domain/context`, migration `0167`) tracks failed attempts and returns bounded `<= 400`-token post-compaction resumes across all six harnesses.
- **Release governance** (`releasegov` and `secsurface`) enforces `.ukar/release-policy.yaml`, `leak_guard` privacy checks, and `Author != Judge` `git patch-id --stable` stack verification before pushes and releases.
- **Ollama** is the only local inference dependency; no embeddings leave the host.
- **Postgres + pgvector** stores all state, context history, API keys, stack verdicts, and vector embeddings.

## 2. Local runtime topology

Ukar runs as a local service on the developer machine.
`ukar-core` listens on loopback port `6583` (`http://127.0.0.1:6583`).
Postgres runs in a Podman container with a persistent volume.
Ollama runs on the host.

```mermaid
graph LR
    subgraph Host["Developer machine (macOS / Windows / Linux)"]
        Ukar["ukar-core process<br/>127.0.0.1:6583 /health & /mcp/*"]
        OLL["Ollama :11434"]
        subgraph Podman["Podman"]
            PGC["container ukar-postgres<br/>pgvector/pgvector:pg16 :5432"]
            VOL[("volume ukar-pgdata<br/>persistent")]
            PGC --- VOL
        end
    end
    Ukar -->|UKAR_PG_DSN| PGC
    Ukar -->|embeddings / inference| OLL
```

- Data persists across container restarts in the named volume `ukar-pgdata`.
- `make db-down` keeps the volume. `make db-reset` deletes the volume.
- Release binaries live under `~/.ukar/releases/` with `bin/ukar-core` symlinked to the active version for instant rollback.
- Integration tests start a temporary pgvector container with `testcontainers-go` on the Podman socket.

## 3. DDD layering (ukar-core)

Dependencies point inward.
The domain layer has no knowledge of infrastructure.
Adapters in `infra` implement domain ports.
The composition root wires concrete adapters to ports.
`internal/archtest` enforces layer boundaries and file-size limits in CI.

```mermaid
graph TD
    subgraph domain["internal/domain (pure Go ports + entities)"]
        CTX["context<br/>Session · Checkpoint · Note<br/>FailedAttempt · CompactResume"]
        KB["kanban<br/>Card · Sprint · Epic · Gate<br/>StackVerdict · FSM"]
        DM["domainmap<br/>CodeEntity · Relation · Contract"]
        RG["releasegov & secsurface<br/>Policy · Preflight · leak_guard"]
        MP["mcppolicy<br/>ToolClass · Budgets"]
    end
    subgraph app["internal/app (use cases)"]
        CTXS["context.FailedAttemptService<br/>SessionService · NoteService"]
        KBS["kbapp.*Service"]
        DMS["dmapp.*Service"]
        RGS["releasegov.Service<br/>secsurface.Scanner"]
    end
    subgraph infra["internal/infra (adapters)"]
        HTTP["httpapi + mcphttp<br/>(//go:embed catalog)"]
        PG["postgres<br/>Pg*Repo + pgvector"]
        GIT["releasegov & secsurface<br/>git / gh adapters"]
        OLL["ollama"]
    end
    CTXS --> CTX
    KBS --> KB
    DMS --> DM
    RGS --> RG
    HTTP --> CTXS
    HTTP --> KBS
    HTTP --> RGS
    HTTP --> MP
    PG -.implements.-> CTX
    PG -.implements.-> KB
    PG -.implements.-> DM
    GIT -.implements.-> RG
    CR["cmd/ukar-core<br/>composition root"] --> HTTP
    CR --> PG
    CR --> OLL
```

- `domain` imports only the Go standard library (enforced by `internal/archtest`).
- `app` imports only its own `domain` package and standard library.
- Only `cmd/ukar-core` and build-tagged integration tests wire concrete adapters to ports.

## 4. RAG and domain-map pipeline

- `ragapp.Service` chunks documents, computes 768d embeddings via local Ollama, and stores payload metadata inside pgvector.
- `GoExtractor` parses source trees into `CodeEntity` and `Relation` records with idempotent FQN upserts and bounded embedding concurrency (`N=4`).
- `type_check` mode extracts `implements` and `calls` edges for recursive-CTE impact queries.

## 5. Git, Linux-kernel branches, and GitHub release flow

```mermaid
graph LR
    W["Local commit stack<br/>(card + cardtask in doing)"] --> V["Author != Judge<br/>kanban.stack-verify"]
    V --> P["release.preflight<br/>& release.push"]
    P --> M["main"]
    P --> R["release/vN & release/v(N-1)"]
    M --> CI["UKAR CI<br/>(.github/workflows/ci.yml)"]
    R --> CI
    M --> T["Immutable tag vX.Y.Z"]
    T --> REL["UKAR Release<br/>(.github/workflows/release.yml)<br/>5 OS archives + harness bundle + SHA256SUMS"]
```

- Keep `main`, `release/vN`, and `release/v(N-1)` active (`release_branch_window: 2`).
- Retire `release/v(N-2)` after `vN` is live and verified.
- Keep Git tags immutable; ship CI or release fixes as a new patch tag (`vX.Y.(Z+1)`).
- Route pushes to protected branches through `release.push` or `scripts/hooks/pre-push`.
