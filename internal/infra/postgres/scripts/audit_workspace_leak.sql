-- audit_workspace_leak.sql
-- Propósito: identificar cards cujo workspace_id difere de target_workspace_id.
-- Esses registros indicam possível vazamento de dados entre workspaces —
-- o card foi criado/movido em um workspace mas aponta para outro como destino.
-- Este script é SOMENTE LEITURA. Nunca executa UPDATE/DELETE.

-- 1. Listagem dos cards com divergência de workspace
SELECT
    id,
    title,
    workspace_id,
    target_workspace_id
FROM kb_cards
WHERE
    target_workspace_id IS NOT NULL
    AND target_workspace_id <> ''
    AND workspace_id <> target_workspace_id
ORDER BY workspace_id, id;

-- 2. Contagem de cards divergentes agrupados por workspace_id incorreto
SELECT
    workspace_id         AS workspace_id_atual,
    target_workspace_id  AS workspace_id_correto,
    COUNT(*)             AS total_cards_divergentes
FROM kb_cards
WHERE
    target_workspace_id IS NOT NULL
    AND target_workspace_id <> ''
    AND workspace_id <> target_workspace_id
GROUP BY workspace_id, target_workspace_id
ORDER BY total_cards_divergentes DESC;
