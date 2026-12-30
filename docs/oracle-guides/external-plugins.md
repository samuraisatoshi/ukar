title: "external-plugins - Generic external plugin contract consumer and governance bridge"
namespace: oracle
domain: patterns
tags: [plugins, contracts, external, extplugin, healthcheck, sync, registration, parabok]
related_tools: [healthcheck, contract.subscribe, contract.list, context.failed-attempt-record, token.record, context.note-add]
search_phrases:
  - "register an official external plugin across all 6 harnesses"
  - "configure config/external-plugins.yaml"
  - "sync external plugin export into UKAR governance ledgers"
  - "external plugin healthcheck cache and contract subscriptions"
  - "parabok reference external plugin integration"

## overview
Ukar integrates external tools strictly out-of-process through canonical contracts and the generic `extplugin` bounded context (`internal/domain/extplugin`, `internal/infra/extplugin`).
`ukar-core` never vendors external plugin source code and never couples core handlers to concrete plugin structs.
Official plugins are declared in `config/external-plugins.yaml` with binary name, optional env override, semver floor, required capabilities, MCP args/URL, and subscribed canonical contract IDs.

## healthcheck-and-caching
`GET /tools/healthcheck` accepts an `extplugin.ProbePort` implementation backed by `CachedProber` (`60s` TTL by default).
Missing or outdated optional plugins appear under `plugins.<name>` as `not_installed` or `outdated` without failing core system health.
Subprocess probes never spawn synchronously on every healthcheck request.

## cli-bridge-and-safety
Use `ukar-cli plugin` to inspect and bridge any declared external plugin:
```bash
ukar-cli plugin list
ukar-cli plugin status [--plugin <name>]
ukar-cli plugin doctor --plugin <name> [--repo <path>]
ukar-cli plugin sync --plugin <name> --workspace <id> [--repo <path>] [--campaign <slug>] [--since <ms|ISO-8601>] [--ref k=v] [--dry-run]
```
Safety invariants on `ukar-cli plugin sync`:
- `--workspace <id>` must be passed explicitly on live runs (never inferred from `UKAR_WORKSPACE_ID`).
- `--repo` is resolved through `workspace.resolve-path` and must match `--workspace` before export or ingestion runs.
- Synced record keys are stored in `<repo>/.ukar/plugin-sync-state.json` so repeated syncs skip previously ingested rejections, spends, and promotions idempotently.

## harness-registration
Register any declared plugin alongside the `ukar-*` MCP servers across all 6 harnesses (`claude`, `codex`, `antigravity`, `opencode`, `cursor`, `grok`):
```bash
# Stdio transport (default)
node scripts/register-all.js --harness all --transport http --with-plugin parabok

# Streamable HTTP sidecar transport
node scripts/register-all.js --harness all --transport http --with-plugin parabok:http --plugin-url http://127.0.0.1:6589/mcp
```
Non-`ukar-*` plugin URLs do not receive `?tool_style=underscore` in Antigravity configs, and shared harness configs never pin a global workspace ID.

## reference-plugin
Parabok (`>= 1.1.0`, `BSD-3-Clause`) is the reference external plugin implementing Ukar's three subscribed canonical contracts under `owner_workspace_id: "parabok"`:
- `docs/contracts/plugin-cli-contract.md` (`dependent_domain: "extplugin"`)
- `docs/contracts/mcp-transport-and-workspace-contract.md` (`dependent_domain: "harness-registrar"`)
- `docs/contracts/governance-export-and-refs-contract.md` (`dependent_domain: "governance-sync"`)
