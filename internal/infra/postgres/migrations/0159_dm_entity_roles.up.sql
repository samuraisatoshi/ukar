-- 0159 (CD-DOMAINMAP-SECURITY-ROLES): security roles of code entities, as an overlay. No existing row changes.
-- Rules: obsidian-vault/12-Scope-Docs/CD-DOMAINMAP-SECURITY-ROLES.md.
CREATE TABLE IF NOT EXISTS dm_entity_roles (
    workspace_id TEXT    NOT NULL,
    fqn          TEXT    NOT NULL,
    role         TEXT    NOT NULL,
    rule_id      TEXT    NOT NULL,
    line         INTEGER NOT NULL,
    PRIMARY KEY (workspace_id, fqn, rule_id),
    FOREIGN KEY (workspace_id, fqn) REFERENCES dm_entities (workspace_id, fqn) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS dm_entity_roles_role_idx ON dm_entity_roles (workspace_id, role);

-- The matches of the last run of a scope that no entity span holds. They are not "no role".
CREATE TABLE IF NOT EXISTS dm_scope_role_coverage (
    workspace_id     TEXT        NOT NULL,
    scope_key        TEXT        NOT NULL,
    unplaced_matches INTEGER     NOT NULL,
    no_span_entities INTEGER     NOT NULL,
    large_files      INTEGER     NOT NULL,
    outside_root     INTEGER     NOT NULL,
    unreadable_files INTEGER     NOT NULL,
    rules_hash       TEXT        NOT NULL,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, scope_key),
    FOREIGN KEY (workspace_id, scope_key) REFERENCES dm_scope_state (workspace_id, scope_key) ON DELETE CASCADE
);
