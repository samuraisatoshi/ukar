-- 0149 (CD-DOMAINMAP-RESET-SCOPED): index the foreign key so deleting vectors does not scan dm_entities.
-- Rationale and measurements: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md.
CREATE INDEX IF NOT EXISTS dm_entities_embedding_id_idx ON dm_entities (embedding_id);
