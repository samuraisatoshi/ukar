-- 0059_workspace_sequences: tabela de sequências por workspace para geração
-- determinística de IDs de cards (formato PREFIX-N, ex: CD-42).
--
-- nextID em pg_card_repo.go faz UPDATE ... RETURNING prefix, next_val para
-- gerar atomicamente o próximo ID. Esta migração cria a tabela e semeia
-- next_val = max(número extraído do id) + 1 para cada workspace existente,
-- garantindo que novos IDs nunca colidam com os já armazenados em kb_cards.

CREATE TABLE IF NOT EXISTS workspace_sequences (
    workspace_id TEXT   NOT NULL PRIMARY KEY,
    prefix       TEXT   NOT NULL DEFAULT 'CD',
    next_val     BIGINT NOT NULL DEFAULT 1
);

-- Seed: para cada workspace que já possui cards, inicializa next_val com
-- MAX(parte numérica do id) + 1. IDs que não seguem o padrão PREFIX-N são
-- ignorados pelo filtro regex.
INSERT INTO workspace_sequences (workspace_id, prefix, next_val)
SELECT
    workspace_id,
    SPLIT_PART(MIN(id), '-', 1)                              AS prefix,
    MAX(CAST(SPLIT_PART(id, '-', 2) AS BIGINT)) + 1         AS next_val
FROM kb_cards
WHERE id ~ '^[A-Z]+-[0-9]+$'
GROUP BY workspace_id
ON CONFLICT (workspace_id) DO NOTHING;
