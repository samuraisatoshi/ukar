# Development

## Prerequisites

- **Go** 1.26.3 or newer (`CGO_ENABLED=0`). `go.mod` specifies `go 1.26.3` as the language minimum and `toolchain go1.27.4` for standard-library fixes. With the default `GOTOOLCHAIN=auto`, Go downloads that toolchain on first use and checks it against the checksum database. Releases do not rely on `GOTOOLCHAIN=auto`. `scripts/package.sh` checks `go version <binary>` and stops if it differs from the `toolchain` line. Azure Pipelines installs Go 1.27.4 and builds with `GOTOOLCHAIN=local`. When a newer stable Go releases (`go.dev/dl`), update the `toolchain` line and the `GoTool` version in `azure-pipelines.yml` together. Run `bash scripts/lib/go-toolchain.test.sh` to verify the check. Run `go version -m dist/ukar-core` to inspect the toolchain version of a binary.
- **Podman** as the local container runtime. Do not use Docker because of licensing. A `docker` shim forwards commands to Podman. `DOCKER_HOST` points to the Podman socket.
- **Ollama** running locally at `http://localhost:11434` with models `embeddinggemma`, `llama3.2`, and `gpt-oss`.

## Build

```bash
make build        # build host binary to dist/ukar-core
make build-all    # cross-compile all targets with build.sh
make release      # run build-all and create macOS universal binary (lipo)
```

Targets: `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `linux/amd64`, `linux/arm64`. Every target builds with `CGO_ENABLED=0 -trimpath -ldflags "-s -w -X main.version"`.

## Local database (Postgres + pgvector)

Local Postgres acts as production for now. It uses the persistent named volume `ukar-pgdata`.

```bash
make db-up        # start pgvector container with persistent volume
make db-migrate   # apply migrations (cmd/ukar-migrate)
make db-down      # stop and remove container; keep the data volume
make db-reset     # remove container and volume (DESTRUCTIVE)
```

Use `UKAR_PG_DSN` to override the default DSN (`postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable`).

## Tests

```bash
make test                                   # run unit tests
go vet ./...
# integration tests (need Podman + Ollama; use testcontainers):
TESTCONTAINERS_RYUK_DISABLED=true \
  go test -tags=integration ./...
```

Integration tests start `pgvector/pgvector:pg16` through `testcontainers-go` on the Podman socket without Dagger. They skip cleanly if Podman or Ollama is unavailable. The `-tags=integration` tests cover the domain-map Postgres repositories (`internal/infra/postgres`) and the RAG store. Plain unit tests cover the Go extractor (`internal/infra/extractor`) using a `testdata` fixture module.

## Git flow (binding)

```
feature/*  ──►  dev  ──(PR)──►  staging  ──(release)──►  main
```

- Do not push directly to `main`. That branch accepts releases only.
- Push routine feature work to `dev`.
- Promote `dev` to `staging` through a PR.
- Release from `staging` to `main`.
- The remote `ado` points to Azure DevOps `samuraisatoshi/ukar`. Configure your preferred Git remote. Push uses an `az` CLI bearer token.

## Governance (UKAR)

Every code change uses a kanban card: `backlog → grooming → ready → doing → review → tested → done`. Each card requires a scope doc in the vault (`12-Scope-Docs/CD-XXX-*.md`), at least two acceptance criteria, and per-phase quality gates. Sonnet teammates work in parallel inside git worktrees. The orchestrator grooms, reviews, and integrates changes into `dev`.
