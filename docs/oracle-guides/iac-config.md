title: iac config guide
namespace: oracle
tags: [iac, config, deploy, env, secret, shared.Env, ErrMissingContext, ErrInvalidEnv, governance, iac_config-manage]
domain: patterns
search_phrases:
  - iac config manage upsert promote parity preflight deploy env secret
  - iac_config-manage action upsert description owner justification ErrMissingContext
  - iac config shared env ErrInvalidEnv preflight problems deploy gate

## iac-config-manage
`iac_config-manage` is the canonical tool for IaC configuration.
It replaces the four shallow EP-103 tools: `iac_config-upsert`, `iac_config-promote`, `iac_config-parity`, and `iac_config-preflight`.

Set `action` to `upsert`, `promote`, `parity`, or `preflight`:
- **`upsert`**: Pass `name` (string), `env` (string, open `shared.Env`), `value` (string), `secret` (bool), `description`, `owner`, and `justification`. Do not leave `description`, `owner`, or `justification` empty or set to `"UNSET"`. Optionally pass `catalog_service` to dual-write to `iac_catalog`.
- **`promote`**: Pass `name`, `from`, and `to`. All three fields are mandatory.
- **`parity`**: Pass `envs` as an array of strings.
- **`preflight`**: Pass `env` (string, mandatory).

Return values:
- `upsert` and `promote` return `{"ack": true}`.
- `preflight` returns `{"problems": [...]}`. An empty array means no problems.
- `parity` returns a parity matrix across environments.

Errors:
- `400` `"action is required"` when you omit `action`.
- `400` `"name and env are required for upsert"` when you omit `name` or `env`.
- `422` `ErrMissingContext` when `description`, `owner`, or `justification` is empty or `"UNSET"`.

Example:
```text
iac_config-manage action="upsert" name="DATABASE_URL" env="prod" value="postgres://..." secret=false description="Postgres conn prod" owner="team-backend" justification="CD-1035 deploy"
```

Note (EP-117): Here `owner` is a free-text team label.
Storage already carries `owner_workspace_id`, `consumers`, and `platform_owned` markers on `ConfigKey` (migration `0106`).
Card `CD-1175` covers exposing and enforcing those markers in `iac_config-manage`.
Deploy manifests already enforce the `owner(1)/consumers(N)/platform_owned` model and hard owner blocks. See the `deploy-shared-governance` guide.

## iac-config-upsert-deprecated
`iac_config-upsert` is deprecated since EP-103, but it stays active for backward compatibility.
The handler (`internal/infra/httpapi/iac/iac.go:handleConfigUpsert`) injects `legacySentinel="via:iac.config-upsert(deprecated)"` into `description`, `owner`, and `justification`.
This satisfies `NewConfigKey.Validate()` without asking the caller for governance fields.

It returns `{"ack": true, "_deprecated": {"migrate_to": "iac.config-manage", "action": "upsert"}}`.
Before `CD-1032` (fixed 2026-07-10), the handler passed empty governance strings and caused `422 ErrMissingContext`.
Use `iac_config-manage` with `action="upsert"` and all three governance fields for all new callers.
`iac_config-upsert` does not write governance metadata to `iac_catalog`.

## iac-shared-env
`shared.Env` (aliased as `ConfigEnv` in `iac`) is an open string type.
`Env.Valid()` accepts any non-empty string that contains non-whitespace characters.
`WellKnownEnvs` in `internal/domain/shared/env.go` lists `dev`, `qa`, `hml`, `staging`, and `prod`.
Workspaces can also use custom environments such as `"sandbox-xyz"`, `"demo"`, or `"uat"` with no code change.

The server returns `422 ErrInvalidEnv` only when `env` is empty or contains only whitespace. It uses no allow-list.
- Pass every environment in use when you call `iac_config-manage action="parity" envs=[...]`.
- Pass the real target environment, not only `"prod"`, when you call `action="upsert"`.
- `workspace_set-active-env` uses the same `shared.Env` type for `activeEnv`.

## iac-config-preflight
`iac_config-preflight` checks for missing mandatory configuration keys before a deploy.
The canonical call is `iac_config-manage action="preflight" env="<env>"`.
It returns `{"problems": ["<name>: missing in env"]}`. An empty array means the environment is complete.

Run preflight before every deploy pipeline to prevent late failures.
Preflight errors in `prod` are hard to reverse.
The standalone `iac_config-preflight` tool stays active but is deprecated. Use `iac_config-manage action="preflight"`.
Error: `400` `"env is required for preflight"` when you omit `env`.

## errors-iac-config
Common errors in the `iac_config` family:
- `422 ErrMissingContext`: `description`, `owner`, or `justification` is empty or `"UNSET"` in `action="upsert"`. Supply real values, not placeholders such as `"TODO"` or `"N/A"`. The server rejects placeholder strings.
- `400` `"action is required"`: You omitted `action`.
- `400` `"name and env are required for upsert"`: You omitted `name` or `env`.
- `422 ErrInvalidEnv`: `env` is empty or contains only whitespace.
- `400` `"name, from and to are required for promote"`: You omitted a promote field.
- `400` `"env is required for preflight"`: You omitted `env` in preflight.
- Historical bug `CD-1032` (2026-07-10): `iac_config-upsert` returned `422` before the `legacySentinel` fix. Calls without governance fields triggered `ErrMissingContext` even on the deprecated tool.
