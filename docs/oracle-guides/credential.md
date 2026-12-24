---
title: "credential — status test rotation and storage of Azure credentials in Ukar (PAT/SSH/MSAL)"
domain: tools
tags: [credential, rotate, status, test, security, secrets, keychain, git, ukar-code]
related_tools: [credential_rotate, credential_status, credential_test, credential_store]
search_phrases:
  - how to rotate pat ssh or msal credentials in Ukar
  - how to check validity status of an Azure credential in Ukar
  - how to test if a credential is valid and reachable in Ukar
  - credential rotate status test type pat ssh msal keychain ukar-core
  - how git uses the UKAR-managed keychain credential
---

## credential

These `ukar-code` tools manage Azure DevOps credentials: status, test, rotation, and storage.

- `credential_status`, `credential_test`, and `credential_rotate` accept only `{type: pat|ssh|msal}`.
- They do not accept `workspaceId` or `credential_id`. The process manages one credential per type.
- `credential_status type="pat"` returns validity and a masked preview without exposing the secret.
- `credential_test type="ssh"` runs a real check (PAT: `GET /_apis/connectionData`; SSH: validates key format and fingerprint; MSAL: `GET /me` on MS Graph).
- `credential_rotate` starts rotation and never accepts the new credential as input. Behavior differs by type.
- `credential_store account="pat/{org}" value="..."` is the only tool of the four that accepts a raw secret value. It writes the value to the keychain. Use it after `credential_rotate type="pat"` returns manual instructions.

The default storage backend is the OS keychain (macOS Keychain, libsecret, or Credential Manager, service `ukar-core`).
`UKAR_CREDENTIAL_BACKEND=env` is an exception only for headless CI/CD pipelines without a keychain.

The `git` CLI does not use these four tools.
The `azure-pr-*` tools talk to Azure DevOps through `adohttp` (PAT over HTTP Basic Auth).
See `credential-example` to configure local `git` to reuse the same keychain credential.

## credential-parameters

- `credential_status`, `credential_test`, and `credential_rotate`:
  - `type` (mandatory): enum `pat`, `ssh`, or `msal`. Empty or unknown values return HTTP 400.
- `credential_status` returns `{type, valid, masked_value, message, expires_at?, scopes?}`.
  - `expires_at` and `scopes` use `omitempty`. They appear only when the provider returns them (common for MSAL, rare for PAT and SSH).
- `credential_test` returns `{type, ok, latency_ms, org_name?, user_name?, message}`.
- `credential_rotate` returns `{type, message, verification_uri?, public_key?, expires_in_sec?}`.
  - **PAT**: Azure DevOps has no API for automatic PAT rotation. The tool returns manual instructions with `https://dev.azure.com/{org}/_usersSettings/tokens`. Paste the new PAT using `credential_store`.
  - **SSH**: Generates a new ED25519 key pair. Writes the private key to `UKAR_SSH_KEY_PATH` (mode `0600`) and returns `public_key`. Register `public_key` manually in ADO User Settings -> SSH Keys.
  - **MSAL**: Starts an OAuth2 device flow. Returns `verification_uri`, `user_code`, and `expires_in_sec`. The token arrives through the device flow callback, not this synchronous call.
- `credential_store`:
  - `account` (mandatory): free-form string (for example `"pat/example-org"` or `"ssh/example-org"`).
  - `value` (mandatory): raw credential value to store.
  - Returns `{account, masked_value}`. Never echoes `value`. Empty `account` or `value` returns HTTP 400.

## credential-example

```
# Check PAT status
credential_status type="pat"
# Returns: {type:"pat", valid:true, masked_value:"2Gqp***1Enm", message:"valid — authenticated as: <name>"}

# Check SSH key status
credential_status type="ssh"
# Returns: {type:"ssh", valid:true, masked_value:"SHA256:...", message:"RSA key found: SHA256:..."}

# Test real PAT connectivity against ADO
credential_test type="pat"
# Returns: {type:"pat", ok:true, latency_ms:142, org_name:"example-org", message:"ADO connection successful"}

# Rotate SSH (generates a new key pair and returns the public key for manual ADO registration)
credential_rotate type="ssh"
# Returns: {type:"ssh", public_key:"ssh-ed25519 AAAA...", message:"Register the public_key above in ADO org ..."}

# Store a new PAT after generating it manually (for example after credential_rotate type="pat")
credential_store account="pat/example-org" value="<new-pat>"
# Returns: {account:"pat/example-org", masked_value:"2Gqp***1Enm"}
```

To make the `git` CLI reuse the same `ukar-core` keychain credential (`pat/{org}` and `ssh/{org}`), use two local scripts in `~/.ukar/` (outside the repo, not versioned):

```
# SSH: resolve the key path and set core.sshCommand (local scope, this repo only)
git config core.sshCommand 'ssh -i "$(~/.ukar/ssh-identity-ukar.sh example-org)" -o IdentitiesOnly=yes'

# PAT: host-scoped credential helper (does not overwrite global credential.helper)
git config credential.https://dev.azure.com.helper '!~/.ukar/git-credential-ukar-pat.sh'
```

Full design decision (including scripts): `workspace_kb` entry `edf38c36-d2d4-433a-96f4-ed6f58a11806`.

## credential-errors

- Missing or invalid `type` returns HTTP 400: `"type is required (pat | ssh | msal)"` or `"unknown type: X; valid values: pat, ssh, msal"`.
- Unconfigured credentials in `credential_status` or `credential_test` return HTTP 200 with `valid:false` or `ok:false` and an explanation in `message`. Check `valid` or `ok`, not only the HTTP status code.
- Connectivity failures during `credential_test` also return HTTP 200 with `ok:false` and the error in `message`.
- Domain errors map to HTTP status codes: `ErrUnknownType` and `ErrInvalidFormat` -> 400; `ErrNotConfigured` -> 428 Precondition Required; `ErrConnectivity` -> 503.
- Empty `account` or `value` in `credential_store` returns HTTP 400: `"account is required"` or `"value is required"`.

## credential-antipatterns

- Do not pass `workspaceId` or `credential_id`. The tools accept `type` (status, test, rotate) or `account` and `value` (store). They manage one credential per type or account per process.
- Do not assume env vars are the default backend. The OS keychain (`ukar-core`) is the default. Env vars apply only when `UKAR_CREDENTIAL_BACKEND=env` for headless CI.
- Do not call `credential_test` in a health-check loop. It sends live requests to ADO or MS Graph and can trigger abuse detection.
- Do not expect `credential_rotate` for PAT or MSAL to return a new secret. PAT requires manual entry via `credential_store`. MSAL completes through an async device flow. SSH returns only `public_key`, never the private key.
- Do not confuse `credential_store` with the other three tools. Only `credential_store` accepts a raw secret value as input.
- On macOS, do not read raw `ukar-core` keychain entries with `security find-generic-password -w`. `go-keyring` adds the prefix `go-keyring-base64:` and base64-encodes the value. Raw output breaks silently (for example, `ssh -i` fails with `"Identity file ... not accessible"` and falls back to ambient keys). Strip the prefix and run `base64 -d` first.
