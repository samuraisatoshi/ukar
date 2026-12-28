---
title: "workspace-portability: export and import workspaces with Tipiti and NFSv3"
domain: tools
tags: [workspace, portability, export, import, tipiti, nfsv3, backup, migration, zero-extract]
related_tools: [workspace.export, workspace.import, workspace.info, workspace.list, healthcheck]
search_phrases:
  - how to export a workspace to a tipiti archive
  - how to import a workspace from a tipiti archive on another computer
  - zero-extract workspace import over nfsv3 without decompressing to disk
  - migrate ukar workspace database and vault between machines
  - export and import orchestrator and component workspaces
  - workspace.export and workspace.import parameters and errors
  - como exportar e importar um workspace entre computadores sem descomprimir em disco
  - transferir workspace ukar com tipiti e nfsv3
---

## workspace-portability
Use `workspace.export` and `workspace.import` to move a Ukar workspace (database tables and optional vault files) between computers with Tipiti compression and zero-extract NFSv3 streaming.

- **Export (`workspace.export`):** Discovers workspace tables dynamically in foreign-key topological order (with `workspaces` first), streams NDJSON rows with SHA-256 digests and vault files into a compressed `.tipiti` archive, and verifies the archive with `tipiti verify`. Secrets and embeddings are excluded by default.
- **Import (`workspace.import`):** Starts `tipiti mount <archive> --serve-only` on loopback and streams files directly over a pure-Go ONC-RPC v2 / MOUNT v3 / NFSv3 TCP client into one atomic PostgreSQL transaction. It never calls kernel `mount_nfs`, never needs root or `CAP_SYS_ADMIN`, never writes uncompressed database dumps to disk (`mount_mode: "nfsv3-ro"`, `zero_extract: true`), and unmounts cleanly on exit or error.
- **Workspace-free import:** `workspace.import` is registered as a workspace-free tool so a fresh target host can import an archive before the workspace exists locally.
- **Readiness probe:** Call `GET /tools/healthcheck` and check `components.tipiti` for `status: "ok"`. Binary lookup order is explicit path, `TIPITI_BIN`, `PATH`, `/opt/homebrew/bin/tipiti`, then `/usr/local/bin/tipiti`.
- **Orchestrator and components:** Each `workspace_id` exports to its own `.tipiti` archive. On import, always import the parent `orchestrator` workspace before any child `component` workspace.
- See `docs/Workspace-Portability.md` for full operational documentation.

## workspace-portability-parameters
Both tools are available over MCP (`workspace_export` and `workspace_import` in profile `ukar-workspace`), HTTP (`POST /tools/workspace.export`, `POST /api/workspace/export`, `POST /tools/workspace.import`, `POST /api/workspace/import`), and CLI (`ukar-cli workspace export|import`, alias `ws`).

### workspace.export
- Required:
  - `workspace_id` (string): ID of the registered workspace to export.
  - `output_path` (string): Absolute path for the destination `.tipiti` archive.
- Optional:
  - `profile` (string): Tipiti compression profile — `fast`, `balanced` (default), `max-stream`, or `archival`.
  - `recipient` (string): Public key recipient for encrypted Tipiti archive creation.
  - `passphrase_file` (string): Path to a passphrase file for symmetric Tipiti encryption.
  - `include_secrets` (bool, default `false`): Include secret rows. Pair with encryption.
  - `include_embeddings` (bool, default `false`): Include vector embedding rows.
- Response fields: `workspace_id`, `archive_path`, `profile`, `schema_version`, `tables_exported`, `vault_files`, `raw_bytes`, `compressed_bytes`, `ratio`, `sha256`.

### workspace.import
- Required:
  - `archive_path` (string): Absolute path to the `.tipiti` archive.
  - `target_dir` (string): Absolute path to the project checkout directory on the target host.
- Optional:
  - `target_workspace_id` (string): Override the imported `workspace_id`.
  - `target_git_root` (string): Override `git_root` when it differs from `target_dir`.
  - `conflict_policy` (string): Collision handling — `fail` (default) or `rename`.
  - `identity` (string): Private key identity path for decrypting an encrypted archive.
  - `passphrase_file` (string): Path to a passphrase file for decrypting an encrypted archive.
  - `buffer_size` (string): Optional Tipiti stream buffer size override.
  - `overwrite_vault` (bool, default `false`): Replace existing vault files in `target_dir`.
- Response fields: `workspace_id`, `source_workspace_id`, `target_dir`, `schema_version`, `tables_imported`, `total_rows`, `vault_files`, `mount_mode`, `zero_extract`, `unmounted`.

## workspace-portability-example
### CLI (recommended)
```bash
# Export an orchestrator workspace and its child components separately
ukar-cli workspace export --workspace my-app --out /path/to/exports/my-app.tipiti
ukar-cli workspace export --workspace my-comp --out /path/to/exports/my-comp.tipiti

# Verify integrity before transfer
tipiti verify /path/to/exports/my-app.tipiti

# Import zero-extract over NFSv3 on the destination host (parent first, then children)
ukar-cli workspace import \
  --archive /path/to/exports/my-app.tipiti \
  --target-dir /path/to/target/my-app

ukar-cli workspace import \
  --archive /path/to/exports/my-comp.tipiti \
  --target-dir /path/to/target/my-app/components/my-comp
```

### MCP (`ukar-workspace`)
```text
workspace_export workspace_id="my-app" output_path="/path/to/exports/my-app.tipiti" profile="balanced"
workspace_import archive_path="/path/to/exports/my-app.tipiti" target_dir="/path/to/target/my-app" conflict_policy="fail"
```

### HTTP (`curl`)
```bash
curl -X POST http://127.0.0.1:6583/tools/workspace.export \
  -H "Authorization: Bearer $UKAR_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"my-app","output_path":"/path/to/exports/my-app.tipiti","profile":"balanced"}'

curl -X POST http://127.0.0.1:6583/tools/workspace.import \
  -H "Authorization: Bearer $UKAR_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"archive_path":"/path/to/exports/my-app.tipiti","target_dir":"/path/to/target/my-app"}'
```

## workspace-portability-errors
- HTTP `400`: Missing required fields (`workspace_id` and `output_path` on export; `archive_path` and `target_dir` on import), or domain validation errors: `ErrInvalidProfile`, `ErrInvalidBundle`, `ErrPathTraversal`, `ErrSchemaMismatch`, `ErrVaultNotEmpty`, or `ErrDirtySchema`.
- HTTP `404`: `ErrWorkspaceNotFound` — the `workspace_id` does not exist on export.
- HTTP `409`: `ErrWorkspaceCollision` (existing `workspace_id` when `conflict_policy` is `fail`) or `ErrDirectoryConflict` (`target_dir` already belongs to another workspace).
- HTTP `422`: `ErrCorruptArchive` — Tipiti integrity verification or manifest/table SHA-256 digest mismatch.
- HTTP `503`: `ErrTipitiNotFound` (or service not configured) — install `tipiti` or set `TIPITI_BIN` and recheck `GET /tools/healthcheck`.

## workspace-portability-antipatterns
- Do not extract a `.tipiti` archive to disk before calling `workspace.import`. Zero-extract NFSv3 streaming exists specifically for low-disk target hosts.
- Do not import a `component` workspace before its parent `orchestrator` workspace.
- Do not run OS `mount_nfs` manually for Ukar imports. `ukar-core` runs `tipiti mount --serve-only` and reads through its pure-Go NFSv3 RPC client to avoid kernel mount deadlocks and root requirements.
- Do not set `include_secrets: true` unless you also encrypt the archive with `recipient` or `passphrase_file`.
- Do not pass relative paths for `output_path`, `archive_path`, or `target_dir`. Always pass absolute paths.
- Do not expect already-open MCP sessions to show `workspace_export` or `workspace_import` immediately after upgrading `ukar-core`. Restart or reconnect open MCP sessions because `tools.listChanged` is `false`.
