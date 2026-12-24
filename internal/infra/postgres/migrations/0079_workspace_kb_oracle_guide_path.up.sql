-- CD-934: oracle_guide_path stores the vault-relative path of the escalated
-- oracle guide (docs/oracle-guides/{slug}.md). NULL when not yet escalated.
ALTER TABLE workspace_kb ADD COLUMN oracle_guide_path TEXT;
