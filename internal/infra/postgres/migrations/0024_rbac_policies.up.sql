-- 0024_rbac_policies: role-based access control policies binding a subject to a
-- set of permitted actions on a resource within a workspace. actions is a JSONB
-- array of action strings (e.g. ["read","write"]). Enforced by the application
-- layer; rows are upserted on policy change.
CREATE TABLE IF NOT EXISTS rbac_policies (
    workspace_id TEXT  NOT NULL,
    subject      TEXT  NOT NULL,
    resource     TEXT  NOT NULL,
    actions      JSONB NOT NULL DEFAULT '[]',
    PRIMARY KEY (workspace_id, subject, resource)
);
