# Workspace Portability — Export and Import with Tipiti and NFSv3

Use workspace portability (`EP-WS-PORTABILITY-01`) to move a Ukar workspace between computers.
Export writes a compressed, verified `.tipiti` archive.
Import reads that archive directly over loopback NFSv3 and loads it into PostgreSQL without extracting uncompressed database dumps to disk.

## How zero-extract import works

On low-disk destination machines, decompressing a database backup next to a live PostgreSQL cluster can double required disk space.
Ukar avoids that extra copy:

1. `ukar-core` verifies the `.tipiti` archive and starts `tipiti mount <archive> --serve-only` on `127.0.0.1`.
2. A pure-Go ONC-RPC v2 / MOUNT v3 / NFSv3 TCP client (`internal/infra/tipiti/nfs3_client.go`) reads the manifest, NDJSON table streams, and vault files directly from the archive.
3. Table rows stream inside one atomic PostgreSQL transaction.
4. `ukar-core` terminates the `tipiti` server process on completion or error.

This design calls zero kernel `mount_nfs` syscalls, needs zero root or `CAP_SYS_ADMIN` privileges, leaves zero stuck OS kernel mounts, and reports `mount_mode: "nfsv3-ro"` with `zero_extract: true`.

## Prerequisites

- `ukar-core` `v1.19.0` or later.
- `tipiti` CLI installed on both source and destination machines.
  [Tipiti](https://github.com/samuraisatoshi/tipiti) is a newly released companion archival container by the same author that compresses by content type and serves read-only loopback NFSv3 mounts without unpacking to disk.
  Install via `brew install samuraisatoshi/tap/tipiti` or from [Tipiti Releases](https://github.com/samuraisatoshi/tipiti/releases/latest).
  Ukar searches in this order:
  1. Explicit configured path
  2. `TIPITI_BIN` environment variable
  3. `PATH`
  4. `/opt/homebrew/bin/tipiti`
  5. `/usr/local/bin/tipiti`
- Matching database schema version between source and destination.

Check readiness with `GET /tools/healthcheck`:

```bash
curl -sS http://127.0.0.1:6583/tools/healthcheck
```

Confirm `components.tipiti.status` is `"ok"`.

> After upgrading `ukar-core` from an older release, restart or reconnect any already-open MCP sessions so they reload `workspace_export` and `workspace_import` from `tools/list`.

## Export a workspace

Export discovers workspace tables dynamically in foreign-key topological order (with `workspaces` first), streams rows as NDJSON with SHA-256 digests, includes vault files, and excludes secrets and embeddings by default.

### CLI

```bash
ukar-cli workspace export \
  --workspace my-project \
  --out /path/to/exports/my-project.tipiti \
  --profile balanced
```

Optional CLI flags:

- `--profile`: `fast`, `balanced` (default), `max-stream`, or `archival`
- `--recipient <key>`: encrypt archive for a public key recipient
- `--passphrase-file <path>`: encrypt archive with a passphrase file
- `--include-secrets`: include secret rows (always combine with encryption)
- `--include-embeddings`: include vector embedding rows

Verify the generated archive before transferring it:

```bash
tipiti verify /path/to/exports/my-project.tipiti
```

### MCP (`ukar-workspace`)

```text
workspace_export workspace_id="my-project" output_path="/path/to/exports/my-project.tipiti" profile="balanced"
```

### HTTP

```bash
curl -X POST http://127.0.0.1:6583/tools/workspace.export \
  -H "Authorization: Bearer $UKAR_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"my-project","output_path":"/path/to/exports/my-project.tipiti","profile":"balanced"}'
```

Alias route: `POST /api/workspace/export`.

Response fields: `workspace_id`, `archive_path`, `profile`, `schema_version`, `tables_exported`, `vault_files`, `raw_bytes`, `compressed_bytes`, `ratio`, `sha256`.

## Import a workspace

`workspace.import` is a workspace-free tool, so you can call it on a fresh target host before any workspace exists locally.

### CLI

```bash
ukar-cli workspace import \
  --archive /path/to/exports/my-project.tipiti \
  --target-dir /path/to/target/my-project
```

Optional CLI flags:

- `--target-workspace-id <id>`: import under a new workspace ID
- `--target-git-root <path>`: override `git_root` when it differs from `--target-dir`
- `--conflict <fail|rename>`: collision policy when `workspace_id` already exists (default `fail`)
- `--identity <path>`: private key path for decrypting an encrypted archive
- `--passphrase-file <path>`: passphrase file for decrypting an encrypted archive
- `--buffer-size <size>`: optional Tipiti stream buffer size override
- `--overwrite-vault`: allow replacing existing vault files inside `--target-dir`

### MCP (`ukar-workspace`)

```text
workspace_import archive_path="/path/to/exports/my-project.tipiti" target_dir="/path/to/target/my-project" conflict_policy="fail"
```

### HTTP

```bash
curl -X POST http://127.0.0.1:6583/tools/workspace.import \
  -H "Authorization: Bearer $UKAR_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"archive_path":"/path/to/exports/my-project.tipiti","target_dir":"/path/to/target/my-project"}'
```

Alias route: `POST /api/workspace/import`.

Response fields: `workspace_id`, `source_workspace_id`, `target_dir`, `schema_version`, `tables_imported`, `total_rows`, `vault_files`, `mount_mode`, `zero_extract`, `unmounted`.

## Orchestrator and component workspaces

Each `workspace_id` exports into its own `.tipiti` archive.
For an `orchestrator` workspace with child `component` workspaces:

1. Export the parent orchestrator and each child component separately.
2. On the target host, always import the parent `orchestrator` **first**, then each `component`.

```bash
# Export on source host
ukar-cli workspace export --workspace my-app --out /path/to/exports/my-app.tipiti
ukar-cli workspace export --workspace my-comp --out /path/to/exports/my-comp.tipiti

# Import on target host (parent first)
ukar-cli workspace import --archive /path/to/exports/my-app.tipiti --target-dir /path/to/target/my-app
ukar-cli workspace import --archive /path/to/exports/my-comp.tipiti --target-dir /path/to/target/my-app/components/my-comp
```

## Error reference

| HTTP | Meaning | Action |
|---:|---|---|
| `400` | Missing required fields, `ErrInvalidProfile`, `ErrInvalidBundle`, `ErrPathTraversal`, `ErrSchemaMismatch`, `ErrVaultNotEmpty`, or `ErrDirtySchema` | Fix request fields, use an allowed profile, ensure matching schema version, or pass `overwrite_vault: true` only when replacing vault files is intended. |
| `404` | `ErrWorkspaceNotFound` | Check `workspace_list` for the exact case-sensitive `workspace_id`. |
| `409` | `ErrWorkspaceCollision` or `ErrDirectoryConflict` | Pick a new `target_workspace_id` (or `conflict_policy: "rename"`) and ensure `target_dir` is not bound to another workspace. |
| `422` | `ErrCorruptArchive` | Re-export or re-transfer the archive and verify with `tipiti verify`. |
| `503` | `ErrTipitiNotFound` or service unavailable | Install `tipiti` (or set `TIPITI_BIN`) and verify `components.tipiti` in `GET /tools/healthcheck`. |
