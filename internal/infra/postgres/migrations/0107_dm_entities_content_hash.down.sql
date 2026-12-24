-- EP-118 / CD-1182: revert content-hash column.
ALTER TABLE dm_entities DROP COLUMN IF EXISTS content_hash;
