---
title: BYO Remote PostgreSQL Setup (Neon, Supabase, Aiven, Railway, Custom)
domain: infrastructure
keywords:
  - remote postgres
  - neon
  - supabase
  - aiven
  - railway
  - split db
  - host binding
  - ukar-cli db
search_phrases:
  - how to configure remote postgres supabase neon in ukar
  - bring your own postgres or supabase for multiple computers
  - configure split db control plane and local index plane
  - bind workspace local directory paths per machine
  - como configurar banco remoto supabase neon aiven no ukar
  - compartilhar workspace entre computadores com postgres remoto
---

# BYO Remote PostgreSQL Setup

Ukar requires only standard PostgreSQL with `pgvector` and `pg_trgm`. You can run locally (default) or connect multiple machines to your own remote PostgreSQL instance (Neon, Supabase, Aiven, Railway, or any custom PostgreSQL 14+ host).

## Supported Presets

- `local` — loopback PostgreSQL (`sslmode=disable` allowed).
- `neon` — serverless PostgreSQL (`1 GB` free tier, auto-wake). Use pooled URL for `UKAR_PG_DSN` and unpooled URL for `UKAR_PG_DIRECT_DSN`.
- `supabase` — BYOS (`500 MB` free tier, pauses after 7d idle). Use Session Pooler (`:5432`) for IPv4 or supply `UKAR_PG_DIRECT_DSN` when using Transaction Pooler (`:6543`).
- `aiven` — dedicated free tier (`1 GB`, max `20` connections). Use the service URI with `sslmode=require`.
- `railway` — usage-based PostgreSQL with `pgvector` template.
- `custom` — AWS RDS, Cloud SQL, Azure Flexible Server, or VPS over TLS/Tailscale.

## Security Rules

- Remote non-loopback hosts **require TLS** (`sslmode=require` or `verify-full`). `sslmode=disable` fails closed.
- Never write DSNs or passwords into YAML or Git. Store secrets only in `~/.ukar/env` (mode `0600`) via `ukar-cli db configure --dsn-stdin` or `--dsn-env`.
- Schema migrations over transaction poolers (`:6543` or Neon `-pooler`) require `UKAR_PG_DIRECT_DSN`.

## Autonomous Agent / CLI Workflow

```bash
# 1. Inspect available presets
./bin/ukar-cli db presets

# 2. Configure remote PostgreSQL (pass DSN on stdin, never argv)
printf '%s\n' "$REMOTE_DSN" | ./bin/ukar-cli db configure \
  --provider neon \
  --dsn-stdin \
  --direct-dsn-env REMOTE_DIRECT_DSN \
  --max-conns 5

# 3. Bind this machine's local workspace path without mutating other hosts
./bin/ukar-cli db bind-workspace \
  --workspace UKAR \
  --dir /absolute/local/path/to/ukar \
  --git-root /absolute/local/path/to/ukar

# 4. Validate TLS, pooler mode, connectivity, and pgvector/pg_trgm extensions
./bin/ukar-cli db validate
```

## Optional Split DB Mode

To keep free-tier remote databases small and fast (and avoid cross-branch DomainMap collisions), set `UKAR_INDEX_PG_DSN` to a local PostgreSQL instance:

- **Control Plane (`UKAR_PG_DSN`):** workspaces, Kanban, Roadmap, Ontology, KB, Tips, A2A, governance.
- **Index Plane (`UKAR_INDEX_PG_DSN`):** DomainMap AST entities, relations, and `pgvector` embeddings.

When `UKAR_INDEX_PG_DSN` is unset, Ukar uses a single pool (default).
