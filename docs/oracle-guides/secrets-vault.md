---
title: secrets vault (pass+GnuPG) guide
namespace: oracle
tags: [secrets, pass, gnupg, gpg, vault, secret-manager, seed, rotation, DR, disaster-recovery, secret-source, secrets-seed, secret-rotate]
domain: workflows
search_phrases:
  - pass gnupg vault secret seed rotation secret manager path
  - secret-source-declared preflight fail secret without declared source
  - restore DR secrets greenfield clone vault seed runbook
  - guardrail pass show blocked agent gpg decrypt
---

## secrets-vault

The source vault for secret values is `pass(1)` with GnuPG on the human operator machine. GCP Secret Manager stays the runtime source. Ukar stores only the vault path, never the secret value.

Invariant: no secret value enters core, audit, log, rendered runbook, or agent context.

## secret-source-catalog

Declare each secret source in the workspace `iac_config` registry, one entry per `env`:

- `name`: `secret-source.<secret-name>`
- `value`: `pass:<workspace>/<env>/<secret-name>`

Command:

```
iac.config-manage action=upsert name="secret-source.db-password" env=prod value="pass:acme-api/prod/db-password" description=... owner=... justification=...
```

Path convention: `<workspace-slug>/<env>/<secret-name>`. Use lowercase for `workspace` and `env`. Keep the secret name as defined.

## preflight-check

`deploy.preflight` runs `secret-source-declared`:

- A manifest secret with no catalog source returns `fail` and shows the declaration command.
- A source path outside `[A-Za-z0-9._-]` per segment returns `fail`. The path enters rendered commands, so preflight never sanitizes it silently.
- A manifest with no secrets returns `ok`. An unconfigured catalog returns `skip`, never a false `ok`.

## seed-runbook

`secrets-seed-<env>` creates two steps for each secret:

1. `gcloud secrets describe ... || gcloud secrets create ...` (create-only).
2. `pass show '<path>' | gcloud secrets versions add '<name>' --project='<project>' --data-file=-`.

Always pass the value through stdin. Generation rejects `--data=`. Every step sets `target=local` and `confirm=true`. The vault step runs interactively with a timeout for pinentry to prevent hangs.

## rotate-runbook

`secret-rotate-<name>` runs two steps:

1. Add a new version from the vault through the same pipe.
2. Disable the previous `ENABLED` version with `versions disable`.

For rollback, run `versions enable` on the previous version.

## guardrail

Policy `security.block-vault-value-read` (`scripts/lib/ukar-policy.js`) blocks value reads in every shell tool (`Bash`, `system_bash`, `pty_*`).

- Blocked commands: `pass show|insert|edit|generate|cp|mv|rm`, `pass -c`, `gpg --decrypt|-d|--export-secret-keys`.
- Allowed commands: `pass ls`, `pass find`, `pass git`, `gpg --list-keys`.

The agent declares the path and generates the runbook. The human runs the runbook. Test command: `node scripts/hooks/vault-policy-test.mjs`.

## vault-bootstrap

`~/.password-store` holds `.gpg-id` (authorized recipients) and a private git remote in Azure DevOps (`git@ssh.dev.azure.com:v3/example-org/my-project/secrets-vault`). Never store the vault in the project repository.

State on 2026-07-31: GnuPG 2.5.20, pass 1.7.4, corporate RSA-4096 key valid until 2028-06, and one recipient in `.gpg-id`.

## dr-restore

Human steps for greenfield restore:

1. Run `git clone git@ssh.dev.azure.com:v3/example-org/my-project/secrets-vault ~/.password-store`.
2. Import the recipient private key into GnuPG from offline backup. Confirm with `pass ls`.
3. Generate the target `env` runbook (`deploy.param-ingest` for params, `secrets-seed-<env>` for secrets). Run it with `ukar-cli`.
4. Run `deploy.preflight`. A passing `secret-source-declared` check confirms that every manifest secret has a reproducible source.

Known risk: a single recipient in `.gpg-id` is a single point of failure. Full DR requires a backup key. Run `pass init <id1> <id2>` to re-encrypt the store with both keys.
