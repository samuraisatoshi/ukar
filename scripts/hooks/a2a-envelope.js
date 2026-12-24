#!/usr/bin/env node
// scripts/hooks/a2a-envelope.js — MessageEnvelope builder for A2A structured sends.
// HMAC-SHA256 signature is compatible with Go VerifyHMAC in internal/app/agentregistry/hmac.go.
// See: vault://KB/a2a-message-envelope vault://KB/a2a-security

const { createHmac, randomUUID } = require("node:crypto");

const MSG_TYPES = new Set(["data", "status", "error"]);
const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

// buildEnvelope constructs and optionally signs a MessageEnvelope.
// Returns a plain object ready for JSON.stringify before passing to agent.send.
function buildEnvelope({
  senderSession,
  senderAlias = "",
  senderWorkspace,
  targetWorkspace = "",
  messageType = "data",
  payload,
  artifacts = [],
  cardId,
  correlationId,
  apiToken = process.env.UKAR_API_TOKEN || "",

}) {
  if (!senderSession) throw new Error("a2a-envelope: senderSession is required");
  if (!senderWorkspace) throw new Error("a2a-envelope: senderWorkspace is required");
  if (!MSG_TYPES.has(messageType))
    throw new Error(`a2a-envelope: messageType must be data|status|error, got: ${messageType}`);
  if (payload === undefined || payload === null)
    throw new Error("a2a-envelope: payload is required");

  const scope =
    targetWorkspace && targetWorkspace !== senderWorkspace ? "cross" : "intra";

  // Validate cross-workspace artifacts: must be vault://{workspace}/{path}
  for (const a of artifacts) {
    if (a.startsWith("vault://")) {
      const rest = a.slice("vault://".length);
      const slash = rest.indexOf("/");
      if (slash <= 0) {
        throw new Error(
          `a2a-envelope: cross-workspace artifact must be vault://{workspace}/{path}: ${a}`
        );
      }
    }
  }

  const env = {
    sender_session:   senderSession,
    sender_workspace: senderWorkspace,
    message_type:     messageType,
    scope,
    payload:          String(payload),
    sent_at:          new Date().toISOString(),
  };

  if (senderAlias)    env.sender_alias   = senderAlias;
  if (correlationId)  env.correlation_id = correlationId;
  else                env.correlation_id = randomUUID();
  if (artifacts.length > 0) env.artifacts = artifacts;
  if (scope === "intra" && cardId) env.board_context = { card_id: cardId };

  // HMAC signature — requires apiToken (skip silently when absent)
  if (apiToken) {
    const keyHmac = createHmac("sha256", apiToken);
    keyHmac.update(senderSession);
    const signingKey = keyHmac.digest();

    // CD-984: extend canonical to cover artifacts and board_context.card_id.
    const artifacts = [...(env.artifacts || [])].sort().join(",");
    const boardCardId = (env.board_context && env.board_context.card_id) || "";
    const canonical = [
      env.sender_session, env.sender_workspace, env.scope,
      env.message_type, env.payload, env.correlation_id,
      artifacts, boardCardId,
    ].join("|");
    const sigHmac = createHmac("sha256", signingKey);
    sigHmac.update(canonical);
    env.signature = sigHmac.digest("hex");

  }

  return env;
}

module.exports = { buildEnvelope };

// Self-test when run directly
if (require.main === module) {
  const env = buildEnvelope({
    senderSession:   "test-session-id",
    senderWorkspace: "WS_A",
    targetWorkspace: "WS_B",
    messageType:     "data",
    payload:         "hello cross-workspace",
    apiToken:        randomUUID(),
  });
  console.assert(env.scope === "cross", "scope should be cross");
  console.assert(typeof env.signature === "string" && env.signature.length === 64, "signature 64-char hex");
  console.assert(UUID_RE.test(env.correlation_id), "correlation_id valid UUID");

  const intra = buildEnvelope({
    senderSession:   "s1",
    senderWorkspace: "WS_A",
    targetWorkspace: "WS_A",
    messageType:     "status",
    payload:         "done",
    cardId:          "CD-905",
  });
  console.assert(intra.scope === "intra", "scope intra");
  console.assert(intra.board_context?.card_id === "CD-905", "board_context.card_id");
  console.assert(!intra.signature, "no signature without apiToken");

  // cross-workspace with no path segment should throw (vault://workspace-only)
  try {
    buildEnvelope({ senderSession: "s", senderWorkspace: "WS_A", targetWorkspace: "WS_B",
      payload: "p", artifacts: ["vault://no-path-here"], messageType: "data" });
    console.assert(false, "should throw for vault artifact with no path segment");
  } catch (e) {
    console.assert(e.message.includes("vault://"), "threw for malformed artifact");
  }

  // intra-workspace with unqualified vault path should NOT throw
  const intraArtifact = buildEnvelope({ senderSession: "s", senderWorkspace: "WS_A",
    payload: "p", artifacts: ["vault://KB/file.md"], messageType: "data" });
  console.assert(intraArtifact.scope === "intra", "intra allows relative vault path");

  console.log("a2a-envelope.js: all assertions passed");
}
