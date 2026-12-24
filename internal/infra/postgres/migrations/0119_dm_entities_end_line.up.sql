-- 0119_dm_entities_end_line: adds end_line to dm_entities (CD-DOMAINMAP-ENDLINE)
-- and an index to support listing all entities in a single file efficiently —
-- the query CD-FILE-EDIT-SYMBOL-REWRITE/CD-FILE-READ-SYMBOL need to resolve a
-- symbol's precise span without a live LSP round-trip. 0 = unknown (entity
-- predates this column, or its extractor has no reliable end-of-block notion).
ALTER TABLE dm_entities ADD COLUMN IF NOT EXISTS end_line INT NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS dm_entities_workspace_file_idx
    ON dm_entities (workspace_id, file);
