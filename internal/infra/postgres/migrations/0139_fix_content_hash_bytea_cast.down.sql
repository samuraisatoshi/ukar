ALTER TABLE workspace_kb DROP COLUMN content_hash;
ALTER TABLE workspace_kb ADD COLUMN content_hash TEXT
    GENERATED ALWAYS AS (encode(sha256((problem || solution)::bytea), 'hex')) STORED;

ALTER TABLE workspace_tips DROP CONSTRAINT workspace_tips_workspace_id_content_hash_key;
ALTER TABLE workspace_tips DROP COLUMN content_hash;
ALTER TABLE workspace_tips ADD COLUMN content_hash TEXT
    GENERATED ALWAYS AS (encode(sha256(content::bytea), 'hex')) STORED;
ALTER TABLE workspace_tips ADD CONSTRAINT workspace_tips_workspace_id_content_hash_key UNIQUE (workspace_id, content_hash);
