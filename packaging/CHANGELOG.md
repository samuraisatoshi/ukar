# Ukar Changelog

All notable changes to the Ukar platform are documented here.
This file is updated automatically by the Azure Pipelines release job.

<!-- releases follow below -->

## v0.2.0 — 2026-06-30

### Destaques

- **A2A Security** (CD-982–984): envelope com digest canônico, validação de sender via roster, assinatura completa de artifacts e board_context
- **Context Session Orchestrator** (CD-987): hook session-start reescrito como orquestrador de 6 fontes vivas (workspace, cards em doing, sprint goal, roadmap, handoff summary, KBs relevantes)
- **Handoff Enrichment** (CD-988–989): endpoint `handoff.latest-summary` + generate enriquecido com checkpoints, notes e todos; nova tool MCP `context.checkpoint-list`
- **KB Advisory Bash** (CD-990): lookup semântico no KB antes de executar comandos operacionais em `workspace-bash`; fail-open, threshold configurável via `KB_BASH_THRESHOLD`
- **EP-070** MCP redistribuído em 7 perfis (ukar-kanban/workspace/system/code/data/infra/security); LOC ≤ 540 por arquivo
- **EP-071** Code execution sandbox: ukar-exec + redact + recipes
- **EP-074** Workspace ID namespaces: PK global anti-colisão cross-workspace
- **EP-076/077** Governance durability: reasoning 5-passos no servidor + skills lazy-read
- **CD-967** Domainmap reset + reindex RAG: 7544 entidades, 1928 relações indexadas
- MCP bundles reconstruídos com esbuild para todos os perfis

### Artefatos

| Plataforma | Arquivo |
|---|---|
| macOS arm64 | `ukar-v0.2.0-darwin-arm64.tar.gz` |
| macOS amd64 | `ukar-v0.2.0-darwin-amd64.tar.gz` |
| Linux amd64 | `ukar-v0.2.0-linux-amd64.tar.gz` |
| Linux arm64 | `ukar-v0.2.0-linux-arm64.tar.gz` |
| Windows amd64 | `ukar-v0.2.0-windows-amd64.zip` |

