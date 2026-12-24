# ukar-install --doctor

`ukar-install --doctor` diagnoses a previous Ukar installation without reinstalling (`CD-INSTALLER-DOCTOR-HEADLESS-ASSIST`). It checks for `~/.ukar/env` or `~/.claude.json`. It tests the installation against each known breakage signature. It applies a fix only after you confirm.

```sh
ukar-install --doctor
```

## Steps

1. **Detect a prior install.** If neither `~/.ukar/env` nor `~/.claude.json` exists, the command prints a message and exits.
2. **Run the breakage map.** The command checks each known signature in read-only mode. It writes nothing during this step.
3. **Prompt for each match.** For each match, the command prints the description and details. It notes that a full `ukar-install` run reapplies all current defaults. Then it asks `Apply this fix now? [y/N]` before modifying anything.
4. **Offer a headless fallback.** If no signature matches or after all matches finish, the command checks for `claude` on `PATH`. It offers to send a log excerpt you select to the `claude` CLI for diagnosis. The `claude` call returns text only and has no tool access. You decide how to use the suggestion.

## Breakage map (current signatures)

| ID | Meaning | Fix |
|---|---|---|
| `dirty-migration` | Postgres `schema_migrations` has a dirty flag after an interrupted migration (Ctrl-C, power loss, or OOM). A direct read-only query detects this state. | Runs `ukar-migrate`, which repairs a dirty schema automatically (`CD-INSTALLER-MIGRATION-DIRTY-SELFHEAL`). |
| `workspace-id-hardcoded` | `~/.claude.json` contains a literal `UKAR_WORKSPACE_ID` in an MCP server `env` block from before `CD-MCP-HARDCODED-WORKSPACE-ENV`. That value overrides per-directory workspace resolution. | Runs `RegisterClaudeMCP` (same function as the TUI installer) to regenerate every MCP server config without hardcoded values. |
| `ollama-reasoning-model-missing` | `~/.ukar/env` predates `CD-INSTALLER-OLLAMA-REASONING-LOCAL-DEFAULT` and omits `OLLAMA_REASONING_MODEL`. Without Ollama Cloud credentials, `kanban.grooming-validate` returns HTTP 503 for cards with cardtasks. | Appends `OLLAMA_REASONING_MODEL=gpt-oss:20b` to `~/.ukar/env` and keeps all existing lines. |

Each fix is idempotent and safe to run. `--doctor` never applies a fix without your confirmation. If a fix finds nothing to change, it reports that result and makes no edit.

## Headless fallback limits

The headless path reuses `internal/infra/claudecli.ClaudeCLIInference`. This wrapper runs `claude -p ... --output-format json`, the same backend that the SDD/TLA classifier in `ukar-core` uses. It performs one text completion only. It sets no `--allowed-tools`, runs no agent loop, and executes no commands. The prompt includes your log excerpt and a snapshot of `~/.ukar/env`. The command masks credentials inside any DSN before sending the prompt. `--doctor` prints the reply as a suggestion and never runs actions automatically.

This command does not give an LLM tool access (`Bash`/`Edit`) to run fixes. Automated remediation would require a separate feature with scoped tools, timeouts, and confirmation for destructive steps.

## Localization

`internal/installer/i18n` externalizes every string that `--doctor` prints (`en-US`, `pt-BR`, `es`). This includes breakage map descriptions and the headless prompt. The prompt tells the LLM which language to use. That language matches the active installer locale (`--lang` or OS auto-detection).
