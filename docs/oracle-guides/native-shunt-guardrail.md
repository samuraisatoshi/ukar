# Native Multi-Harness Large-File Read Shunt

Ukar enforces a native shunt guardrail across client hooks and `ukar-core` (`POST /tools/file.read`) to cut token waste on large unbounded file reads.

Unlike vendor-locked plugins, this guardrail works across all six Ukar harnesses (`claude-code`, `opencode`, `antigravity`, `cursor`, `codex`, `grok`), remote bots, and any configured AI provider.

## Default Behavior

When a caller requests a full file read with no `offset` or `limit` and the file has more than `350` lines:

- **Client hooks (`scripts/lib/ukar-shunt.js`, `scripts/lib/ukar-policy.js`, Grok hook):** Block the call and redirect to token-efficient tools.
- **Server (`internal/domain/filemanager/shunt.go`, `POST /tools/file.read`):** Keep consultive source outlines for indexed files (HTTP `200`), and return HTTP `422` for other large unbounded reads.

## Preferred Alternatives

- `doc_summarize` (`type: "overview"`, `"sections"`, or `"fit"` with `need`) for triage on a cheap configured model role.
- `file_read-section` for headings or symbols.
- `domainmap_rag-search` to find exact file and line coordinates first.
- `file_read` with explicit `offset` and `limit` for editing or exact inspection.

## Configuration

| Environment Variable | Default | Purpose |
| --- | --- | --- |
| `UKAR_SHUNT_MODE` | `block` | `block`, `warn`, or `off`. |
| `UKAR_SHUNT_MIN_LINES` | `350` | Line count threshold for unbounded reads. |
| `UKAR_RECOVERY_MODE` | unset | Set to `1` to temporarily suspend enforcement (`off`). |
