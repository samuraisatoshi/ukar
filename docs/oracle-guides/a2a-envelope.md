title: a2a envelope guide
namespace: oracle
tags: [a2a, envelope, HMAC, agent, message, cross-workspace, buildEnvelope, a2a-envelope, MessageEnvelope]
domain: patterns
search_phrases:
  - a2a envelope buildEnvelope HMAC-SHA256 agent message cross-workspace
  - a2a envelope hmac signing key senderSession apiToken VerifyHMAC 401
  - a2a envelope errors apiToken missing senderSession empty roster hmac invalid

## a2a-envelope
The A2A envelope is the standard message format between agents in Ukar.
`buildEnvelope()` in `a2a-envelope.js` builds a `MessageEnvelope` object with HMAC-SHA256.
This signature matches the Go `VerifyHMAC` function in the `ukar-core` server.

## build-envelope
`buildEnvelope()` accepts these required parameters: `senderSession`, `senderWorkspace`, `targetWorkspace`, `messageType`, `payload`, and `apiToken`.
It also accepts these optional parameters: `cardId`, `correlationId`, and `artifacts`.
If you omit `correlationId`, the function generates a UUID with `crypto.randomUUID()`.
The function returns a JSON-serializable `MessageEnvelope` object with the calculated `hmac` field.

## envelope-scope
The function sets `scope` automatically:
- `senderWorkspace === targetWorkspace` sets `scope: "intra"`.
- `senderWorkspace !== targetWorkspace` sets `scope: "cross"`.

The function validates cross-workspace artifacts.
A workspace mismatch returns a validation error.

## hmac-sha256
The HMAC-SHA256 algorithm matches Go `VerifyEnvelopeHMAC`.
It computes a two-stage key and signature:
- `signingKey = HMAC(sessionKey, senderSession)`
- `signature = HMAC(signingKey, canonical)`

**Session key (EP-123 W2, CD-1273):**
The signing key uses the per-session secret for the `(workspace, alias)` identity.
It does not use the shared `UKAR_API_TOKEN` by default.
This proves that this specific session signed the envelope, not just that a session knows the token.
Bootstrap over UDS issues the secret at session start and caches it with mode `0600`.
See `agent-comm` section `agent-comm-identity-trust` for details.
The single `apiToken` is a legacy fallback when no per-session credential exists.

The canonical digest contains 8 fields separated by `|`:
`sender_session|sender_workspace|scope|message_type|payload|correlation_id|artifacts|board_card_id`
- Sort `artifacts` and join them with commas.
- Set `board_card_id` to `board_context.card_id`, or `""` if empty.

Never expose the per-session secret or `apiToken` in logs or the vault.
When the gate is active, `hmacRequired=true`.
Under enforcement (CD-981/CD-1273), envelopes without a valid signature return `401` or `403`.

## send-envelope
Send an envelope with MCP using `agent_id`:

```text
agent.send agent_id="TARGET_ID" message=JSON.stringify(envelope)
```

You can also send an envelope with a `routing_token`:

```text
agent.send routing_token="token-from-agent.route" message=JSON.stringify(envelope)
```

Get the `routing_token` with `agent.route`:

```text
agent.route target="ALIAS_OR_SESSION_ID"
```

## errors-a2a-envelope
- Missing `apiToken` returns `401` when `hmacRequired=true` (CD-981).
- Empty `senderSession` returns `400` (CD-983).
- Unregistered `senderSession` in the roster returns `403` (CD-983).
- An envelope modified after signing (`scope`, `artifacts`, `board_context`) fails HMAC validation and returns `401` (CD-982/CD-984).
- A duplicate `correlationId` creates a risk of silent deduplication at the receiver.
- Cross-workspace `artifacts` with the wrong workspace fail validation during envelope construction.
- A manual `scope` value can be wrong. Always use automatic scope inference.
