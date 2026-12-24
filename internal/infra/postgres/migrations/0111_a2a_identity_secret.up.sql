-- 0111 (CD-1272, EP-123 W1): durable A2A identity credential.
-- The secret authenticates an identity (workspace_id, alias) — the envelope HMAC
-- key (W2) and the roster announce/iam gate. Keyed by the restart-invariant
-- identity, NOT by session_id, so a session restart reclaims the same credential
-- instead of orphaning it. Only the SHA-256 hash is stored; the plaintext is
-- returned to the owner once at issue time and never persisted at rest.
CREATE TABLE IF NOT EXISTS a2a_identity_secret (
    workspace_id TEXT        NOT NULL,
    alias        TEXT        NOT NULL,
    secret_hash  TEXT        NOT NULL,
    issued_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    rotates_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (workspace_id, alias)
);
