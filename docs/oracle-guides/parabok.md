title: "parabok - Official external plugin for hypothesis exploration and Pareto frontiers"
namespace: oracle
domain: plugins
tags: [parabok, plugin, hypotheses, pareto, frontier, exploration, governance, export, refs]
related_tools: [healthcheck, context.failed-attempt-record, token.record, context.note-add, rag.oracle-search]
search_phrases:
  - "when to use parabok versus git or context.failed-attempt-record"
  - "install and register parabok official plugin in Ukar harnesses"
  - "link parabok hypotheses to Ukar cards with --ref"
  - "sync parabok rejections spends and promotions into Ukar governance"
  - "parabok doctor healthcheck and UKAR_PARABOK_BIN"
  - "run parabok mcp over Streamable HTTP"

## parabok-overview
Parabok (`>= 1.1.0`, BSD-3-Clause) is the official external hypothesis-exploration plugin for Ukar.
It stores competing code hypotheses, multi-objective measurements, and Pareto frontiers outside Git.
`ukar-core` keeps Parabok out-of-process to preserve clean license separation.
Install Parabok with `brew install samuraisatoshi/tap/parabok` (macOS/Linux) or `scoop install samuraisatoshi/parabok` (Windows).
Override PATH discovery with `UKAR_PARABOK_BIN=/absolute/path/to/parabok`.
`GET /tools/healthcheck` reports plugin status under `plugins.parabok` without failing core health when absent.

## parabok-when-to-use
- **Use Parabok** when a card involves open-ended search: multiple competing approaches, performance/accuracy trade-offs (Pareto frontier), or dead ends that should not pollute Git history.
- **Use Git directly** for deterministic bug fixes, straightforward refactors, or single-path implementations with no search space.
- **Promote one winner**: call `parabok promote --variant <id> --git <worktree>` only when the chosen hypothesis is on the frontier.

## parabok-harness-registration
Register Parabok alongside the 7 `ukar-*` servers across all 6 harnesses (`claude`, `codex`, `antigravity`, `opencode`, `cursor`, `grok`):
```bash
# Stdio transport (default)
node scripts/register-all.js --harness all --transport http --with-parabok

# Streamable HTTP sidecar transport
parabok mcp --http 127.0.0.1:6589
node scripts/register-all.js --harness all --transport http --with-parabok=http --parabok-url http://127.0.0.1:6589/mcp
```
For project-local setup from Parabok directly, run `parabok setup <runner|all> [--transport stdio|http]`.

## parabok-ukar-correlation
Attach Ukar work-item references to Parabok operations with repeatable `--ref key=value` flags (or MCP `refs` arrays).
Refs stay outside the BLAKE3 hypothesis hash, so adding tags never changes hypothesis identity.
```bash
parabok seed --path ./work --premise "baseline" --ref card=CD-123 --ref epic=EP-01
parabok record --workspace ./work --premise "use SIMD scan" --ref card=CD-123
parabok reject --variant <id> --reason "allocates per frame" --ref card=CD-123 --ref session=ses-1
parabok spend --tokens 4200 --note "bench run" --ref card=CD-123 --ref epic=EP-01
parabok promote --variant <id> --git . --ref card=CD-123
```

## parabok-governance-sync
Use `ukar-cli parabok` to check plugin health and bridge Parabok exports into Ukar governance ledgers:
```bash
ukar-cli parabok status
ukar-cli parabok doctor --repo /path/to/repo
ukar-cli parabok sync --repo /path/to/repo --workspace <id> --since 2026-01-01T00:00:00Z --dry-run
ukar-cli parabok sync --repo /path/to/repo --workspace <id>
```
`ukar-cli parabok sync` runs `parabok export --layout json` and maps:
- `rejections` -> `context.failed-attempt-record` (anti-loop memory across sessions).
- `spends` -> `token.record` (cost attribution by `card`/`epic` refs).
- `promotions` (phase `done`) -> `context.note-add` (decision audit trail).

## parabok-antipatterns
- **Open `.parabok/graph.sqlite` or `objects.log` directly:** Always use `parabok` CLI or MCP tools (`doctor`, `export`, `context`, `why`).
- **Use Parabok for every card:** Simple deterministic edits belong in Git directly.
- **Vendor Parabok inside `ukar-core`:** Keep it as an external binary (`BSD-3-Clause` vs Ukar license).
- **Skip `--ref card=...`:** Without correlation refs, `ukar-cli parabok sync` cannot attribute spends or rejections to a specific card.
- **Ignore `parabok://campaign/<name>/frontier?repo=<urlencoded>` in multi-workspace sessions:** Pass `repo` or enable MCP `roots` when serving multiple repositories.
