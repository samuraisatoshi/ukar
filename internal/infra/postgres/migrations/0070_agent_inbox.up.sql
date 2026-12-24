-- 0070_agent_inbox (CD-753): inbox durável A2A. Os topics do broker são
-- in-memory (ring buffer, TTL ~10min) — se o destinatário não está assinando, a
-- mensagem some. agent_send passa a PERSISTIR aqui + publicar no broker; o
-- destinatário drena os pendentes (acked_at IS NULL) ao assinar (SSE) ou via o
-- hook PreToolUse (CD-754). Drain é atômico (UPDATE ... RETURNING) — drains
-- concorrentes nunca retornam a mesma mensagem duas vezes.
CREATE TABLE IF NOT EXISTS agent_inbox (
    id           TEXT PRIMARY KEY,
    instance_id  TEXT NOT NULL,
    seq          BIGINT NOT NULL,
    payload      TEXT NOT NULL,
    sender       TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    acked_at     TIMESTAMPTZ
);

-- Pendentes por instância em ordem de seq (suporta o drain).
CREATE INDEX IF NOT EXISTS agent_inbox_pending_idx
    ON agent_inbox (instance_id, seq) WHERE acked_at IS NULL;
