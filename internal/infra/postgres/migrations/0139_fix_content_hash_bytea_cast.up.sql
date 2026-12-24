-- 0139_fix_content_hash_bytea_cast.up.sql
-- CD-KB-TIPS-BYTEA-CAST-BACKSLASH: text::bytea parses the text as bytea
-- "escape format" (byteain()) instead of taking its raw UTF-8 bytes — a
-- backslash not forming a valid \\ or \NNN escape (e.g. "scripts\start-ukar.bat",
-- Windows paths, regex) fails the INSERT with "invalid input syntax for type
-- bytea" (SQLSTATE 22P02).
--
-- convert_to(text, 'UTF8') would be the obvious fix but is STABLE, not
-- IMMUTABLE, so Postgres rejects it in a GENERATED column ("generation
-- expression is not immutable", confirmed against a real instance before
-- settling on this approach). Instead, doubling every backslash first makes
-- bytea's escape-format parser treat each original backslash as a valid \\
-- escape (-> one backslash byte) — replace() is IMMUTABLE, and this produces
-- byte-identical output to convert_to(...,'UTF8') for backslash-containing
-- text, and byte-identical output to the old bare ::bytea cast for text with
-- no backslash at all (verified against a real instance) — no change in hash
-- value for any previously-working content.

ALTER TABLE workspace_kb DROP COLUMN content_hash;
ALTER TABLE workspace_kb ADD COLUMN content_hash TEXT
    GENERATED ALWAYS AS (encode(sha256(replace(problem || solution, E'\\', E'\\\\')::bytea), 'hex')) STORED;

ALTER TABLE workspace_tips DROP CONSTRAINT workspace_tips_workspace_id_content_hash_key;
ALTER TABLE workspace_tips DROP COLUMN content_hash;
ALTER TABLE workspace_tips ADD COLUMN content_hash TEXT
    GENERATED ALWAYS AS (encode(sha256(replace(content, E'\\', E'\\\\')::bytea), 'hex')) STORED;
ALTER TABLE workspace_tips ADD CONSTRAINT workspace_tips_workspace_id_content_hash_key UNIQUE (workspace_id, content_hash);
