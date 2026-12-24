---
title: "context-ownership — claim release and list context ownership in Ukar"
domain: tools
tags: [context, ownership, claim, release, concurrency, ukar-data]
related_tools: [context_ownership-claim, context_ownership-release, context_ownership-list]
search_phrases:
  - how to claim ownership of a context resource in Ukar to prevent conflicts
  - how to release ownership of a context resource after use
  - how to list who owns which context resources in a workspace
  - how to prevent write conflicts on shared context resources in Ukar
  - what context ownership is in Ukar and when to use it
  - how to ensure exclusive access to a context resource in Ukar
---

## context-ownership

`context_ownership` provides exclusive locks for shared context resources in Ukar.
It works like a distributed mutex.
Use it when multiple agents edit the same resource concurrently (for example, a workspace KB, card, or session).

- `context_ownership-claim`: claims exclusive ownership of a context resource. Returns `{claimed: bool, owner: sid}`. If another session owns the resource, it returns `claimed=false` and the current `owner`.
- `context_ownership-release`: releases ownership of a resource. Only the owner session can release it.
- `context_ownership-list`: lists all active ownership claims in the workspace with owner and claim timestamp.

## context-ownership-parameters

- `context_ownership-claim`:
  - `workspaceId` (mandatory): workspace identifier.
  - `resource` (mandatory): resource identifier string (for example `"card:CD-1089"` or `"kb:arch-decisions"`).
  - `sessionId` (mandatory): caller session identifier.
  - `ttl_seconds` (optional): automatic release after N seconds if no explicit release occurs. Default: no expiration.
- `context_ownership-release`:
  - `workspaceId` (mandatory): workspace identifier.
  - `resource` (mandatory): resource identifier string.
  - `sessionId` (mandatory): owner session identifier.
- `context_ownership-list`:
  - `workspaceId` (mandatory): workspace identifier.
  - `resource_prefix` (optional): filters results by prefix (for example `"card:"` lists only card claims).

## context-ownership-example

```
# Claim ownership of a card to prevent concurrent edits
context_ownership-claim workspaceId="UKAR" resource="card:CD-1089" sessionId="fd3c82a7-c012-4c95-b6b9-54d55e1e7b2f" ttl_seconds=300
# Returns: {claimed: true, owner: "fd3c82a7-..."} — lock acquired

# Attempt to claim a resource that another agent already owns
context_ownership-claim workspaceId="UKAR" resource="card:CD-1089" sessionId="other-session"
# Returns: {claimed: false, owner: "fd3c82a7-..."} — blocked; returns current owner

# List all active claims
context_ownership-list workspaceId="UKAR"
# Returns: [{resource:"card:CD-1089", owner:"fd3c82a7-...", claimed_at:"...", ttl:300}, ...]

# Filter only card claims
context_ownership-list workspaceId="UKAR" resource_prefix="card:"

# Release ownership when finished
context_ownership-release workspaceId="UKAR" resource="card:CD-1089" sessionId="fd3c82a7-c012-4c95-b6b9-54d55e1e7b2f"
# Returns: {released: true}
```

## context-ownership-errors

- `context_ownership-release` by a non-owner session returns HTTP 403: `"not the owner"`.
- `context_ownership-release` on a resource with no active claim returns HTTP 404.
- `context_ownership-claim` with an empty `resource` returns HTTP 400.
- `context_ownership-list` in a workspace with no claims returns an empty list (no error).

## context-ownership-antipatterns

- Do not use `context_ownership` to replace the kanban FSM. The card FSM already enforces state uniqueness. Use `context_ownership` for resources outside kanban (KB, files, sessions).
- Always run `context_ownership-release` when you finish. Do not rely only on `ttl_seconds`. Claims without a TTL stay locked indefinitely.
- Do not set a very short `ttl_seconds` for long operations. If the TTL expires during a write, another agent can claim the resource and cause a conflict.
- Do not treat `claimed: false` as an error. It is the expected response when another agent holds the lock. Retry after `ttl_seconds` or wait for the owner to run `context_ownership-release`.
