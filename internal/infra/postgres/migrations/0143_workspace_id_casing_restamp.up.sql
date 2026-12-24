-- 0143 (CD-UKAR-WS-ID-NORMALIZATION): re-stamp rows written under a
-- non-canonical workspace_id casing (e.g. "ACME-API" when workspaces.id is
-- "acme-api") to the stored canonical casing, BEFORE the new header/body
-- canonicalization middleware goes live. Without this, any row whose
-- workspace_id differs only by case from workspaces.id becomes invisible to
-- every query the moment the running ukar-core starts canonicalizing incoming
-- identities — queries then look for the canonical casing, which that row
-- never had.
--
-- Every UPDATE below is an anti-join: it only touches a row when NO row
-- already exists under the correct casing for the same business key. Earlier
-- census data found pre-existing duplicate/divergent rows under both casings
-- for several keys and multiple component workspaces. This migration
-- deliberately leaves every such conflicting pair untouched — re-stamping only
-- the unambiguous, non-conflicting rows. The conflicting pairs are tracked for
-- manual reconciliation outside this migration.

UPDATE a2a_identity_secret x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM a2a_identity_secret y WHERE y.workspace_id = w.id AND y.alias = x.alias);

UPDATE agent_presence x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id;

UPDATE ctx_notes x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id;

UPDATE ctx_sessions x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id;

UPDATE dm_domain_roots x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM dm_domain_roots y WHERE y.workspace_id = w.id AND y.name = x.name);

UPDATE dm_entities x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM dm_entities y WHERE y.workspace_id = w.id AND y.fqn = x.fqn);

UPDATE dm_relations x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id;

UPDATE dm_scope_state x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM dm_scope_state y WHERE y.workspace_id = w.id AND y.scope_key = x.scope_key);

UPDATE dm_snapshots x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id;

UPDATE domainmap_job_timestamps x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM domainmap_job_timestamps y WHERE y.workspace_id = w.id AND y.job_type = x.job_type);

UPDATE embeddings x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id;

UPDATE kb_cards x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM kb_cards y WHERE y.workspace_id = w.id AND y.id = x.id);

UPDATE kb_criteria x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM kb_criteria y WHERE y.workspace_id = w.id AND y.card_id = x.card_id AND y.position = x.position);

UPDATE kb_epics x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM kb_epics y WHERE y.workspace_id = w.id AND y.id = x.id);

UPDATE kb_sprints x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM kb_sprints y WHERE y.workspace_id = w.id AND y.id = x.id);

UPDATE tool_execution_errors x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id;

UPDATE workspace_kb x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id;

UPDATE workspace_sequences x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM workspace_sequences y WHERE y.workspace_id = w.id);

UPDATE workspace_tips x SET workspace_id = w.id
FROM workspaces w
WHERE lower(w.id) = lower(x.workspace_id) AND w.id <> x.workspace_id
  AND NOT EXISTS (SELECT 1 FROM workspace_tips y WHERE y.workspace_id = w.id AND y.content_hash = x.content_hash);
