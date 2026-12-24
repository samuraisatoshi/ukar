-- 0063_workspace_sequences_backfill (EP-074 / CD-743): every registered workspace
-- must have a workspace_sequences row so auto-id card-create works (56 of 64 were
-- missing → nextID failed). Idempotent: only inserts for workspaces lacking a row.
--
-- STOPGAP SEED while kb_cards PK is still GLOBAL (id): seed each unseeded workspace
-- in a DISJOINT band ABOVE the global max card number, so auto-id never collides
-- cross-workspace. Once kb_cards becomes (id, workspace_id) composite (CD-738), a
-- follow-up reseeds these to MAX(own)+1 (dense, collision-free per workspace).
INSERT INTO workspace_sequences (workspace_id, prefix, next_val)
SELECT
    w.id,
    'CD',
    (SELECT COALESCE(MAX(CAST(SPLIT_PART(id, '-', 2) AS BIGINT)), 0)
       FROM kb_cards
      WHERE id ~ '^CD-[0-9]+$')
    + 1000 * ROW_NUMBER() OVER (ORDER BY w.id)
FROM workspaces w
WHERE NOT EXISTS (
    SELECT 1 FROM workspace_sequences s WHERE s.workspace_id = w.id
);
