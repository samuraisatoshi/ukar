---
title: "contract-governance — versioned registry of canonical contracts"
domain: governance
tags: [contract, versioning, semver, ownership, a2a, notification, gate, epi-contract-gov]
related_tools: [contract_register, contract_get, contract_list, contract_subscribe, contract_unsubscribe, contract_dependents-list, contract_changelog, contract_gate-check]
search_phrases:
  - how to register a canonical contract in Ukar
  - how to version a REST API event schema gRPC or SDK package in Ukar
  - how to subscribe as a dependent of a contract in Ukar
  - how to check if a contract change breaks dependents in Ukar
  - where canonical contracts live in the vault
  - EP-CONTRACT-GOV workspace group orchestrator contracts
---

## contract-governance

`contract-governance` is the structured, versioned, idempotent registry for canonical contracts (`rest-api`, `event-schema`, `grpc`, `sdk-package`, `data-taxonomy`).
Do not confuse it with `domainmap_contract-register`.
`domainmap_contract-register` tracks Go symbol FQNs in code, while `contract-governance` tracks specification documents.

Each contract has one `owner_workspace_id`. Only the owner can publish new versions.
Any number of dependent workspaces can register themselves with `contract_subscribe`.
Dependents receive automatic A2A notifications when the contract changes.
The canonical document lives in the vault at `contracts/<domain>/<name>.md`.
When a workspace belongs to a group, the document lives in the orchestrator vault (same storage pattern as EP-117).

## contract-governance-parameters

- `contract_register`:
  - Mandatory: `owner_workspace_id`, `owner_domain`, `contract_type` (`rest-api`, `event-schema`, `grpc`, `sdk-package`, or `data-taxonomy`), `vault_path`, `content`, `declared_bump` (`major`, `minor`, or `patch`).
  - Optional: `breaking` (bool), `notes` (string), `linked_symbol_fqn`.
  - `owner_domain` is free-form and mutable in future registrations.
  - `owner_workspace_id` does not change after creation.
  - The tool is idempotent on `content_hash`. Sending identical `content` does not bump the version or send notifications.
- `contract_subscribe` and `contract_unsubscribe`:
  - Mandatory: `contract_id`, `dependent_domain` (no default; use the real consuming domain).
  - Optional: `dependent_workspace_id` (defaults to the caller workspace).
- `contract_changelog`:
  - Input: `contract_id`. Returns the full version history.
- `contract_gate-check`:
  - Input: `contract_id`. Returns `{blocked, advisory_only, evidence[], plan}`.
  - Each `evidence` entry includes `workspace:<id> domain:<domain>` per dependent.

## contract-governance-workflow

### Owner workflow

1. Edit the contract document in the vault.
2. Call `contract_register` with the real `declared_bump`. Set `breaking=true` if the change breaks compatibility.
3. If `Changed=true`, the server sends durable A2A notifications to all dependents. Offline sessions still receive the message in their inbox.

### Dependent workflow

1. Call `contract_subscribe` once for each contract you consume.
2. When you receive an A2A change notice, run `contract_gate-check` on `contract_id` before assuming compatibility.
3. If the domain map links `linked_symbol_fqn` to real usage, the gate returns `blocked=true` with evidence and a plan (new version, deprecation window).
4. Without proven correlation, the gate returns `advisory_only=true`.

## contract-governance-antipatterns

- Do not edit the contract document in the vault without calling `contract_register`. The registry updates versions, hashes, and notifications only through the tool.
- Do not use `domainmap_contract-register` for canonical specification contracts. It tracks code symbols, not specs.
- Do not skip `declared_bump=major` to avoid notifying dependents. Declare breaking changes honestly. `contract_gate-check` decides whether to block or advise.
- Do not assume zero registered dependents means a change is safe. Unregistered consumers can still exist. `linked_symbol_fqn` covers part of this risk, but every real dependent must run `contract_subscribe`.

## contract-governance-cross-repo-migration

Migrating informal contracts from another repository or workspace (for example `acme-api`) requires running tools inside that workspace.
MCP tools resolve `contract_id` and `owner_workspace_id` from the active session workspace.
A session in `UKAR` cannot register contracts on behalf of `acme-api` (`CD-CONTRACT-E2`).

Example contracts in `acme-api`:

- `contracts/api/v1/orders.md` (v1.2)
- `contracts/api/v1/inventory.md` (v1.1)
- `contracts/events/v1/order-created.md` (v1.0)

Runbook (run inside the `acme-api` workspace):

1. Read the current version from frontmatter or `contracts/CHANGELOG.md`.
   `RegistrationService.Register` always writes `1.0.0` as the first version (`registerNew`).
   For a contract already at `v1.2`, register `v1.0.0` first and then chain each bump (`patch`, `minor`, `major`) until you reach the current version.
   Alternatively, start at `1.0.0` as a new baseline and document the lost history in `notes`. Confirm that product decision before proceeding.
2. Call `contract.register` with `owner_workspace_id: "<acme-api workspace_id>"`, `contract_type`, `vault_path`, `content`, and `linked_symbol_fqn` if applicable.
3. Find known dependents (for example `acme-web`) from cards or docs referencing `contracts/...`. Call `contract.subscribe` with `contract_id` and `dependent_workspace_id` for each.
4. Mark manual `contracts/OWNERSHIP.md` and `contracts/CHANGELOG.md` files as superseded. Add a note at the top pointing to `contract.changelog`. Keep the historical content.

## contract-governance-best-practices

### Owner and dependent granularity

Granularity uses `(owner_workspace_id, owner_domain)` and `(contract_id, dependent_workspace_id, dependent_domain)` (`CD-CONTRACT-DOMAIN-REF`).

- `contract.register` requires `owner_domain` (free-form workspace vocabulary).
- `contract.subscribe` and `contract.unsubscribe` require `dependent_domain` with no default.
- One workspace can subscribe to the same contract from two or more distinct domains. Each domain counts as a real consumer, not a duplicate.
- `owner_domain` is the only ownership field you can update with `Save` or `register`.
- `owner_workspace_id` stays immutable after creation. It enforces write authority.
- Self-dependency triggers only when both workspace and domain match the owner. Another domain in the same owner workspace is a valid consumer.

### Idempotency

Idempotency on `content_hash` prevents duplicate publishes.
Always send the real `content`, never a placeholder.
Sending identical content does not bump the version or notify dependents.

### Hybrid gate before breaking changes

Run `contract_gate-check` before you publish a breaking change.
Do not wait for a dependent to react to an A2A notice.
Domain map correlation can reveal real consumers that the author did not know about.
Gate evidence includes both workspace and domain (`"workspace:<id> domain:<domain>"`).

### Recommended entry point

Use `contract-governance-agent` (domain-agent, EP-104) to operate this domain consistently.
Its system prompt enforces the guardrails: always run `contract_gate-check`, and never confuse this registry with `domainmap_contract-register`.
