-- 0018_iac_resources: individual resources (VMs, buckets, services, …) declared
-- within an iac domain. attrs holds provider-specific attributes as JSONB.
-- Rows cascade-delete when the parent domain is removed.
CREATE TABLE IF NOT EXISTS iac_resources (
    workspace_id TEXT  NOT NULL,
    domain       TEXT  NOT NULL,
    name         TEXT  NOT NULL,
    kind         TEXT  NOT NULL,
    attrs        JSONB NOT NULL DEFAULT '{}',
    PRIMARY KEY (workspace_id, domain, name),
    FOREIGN KEY (workspace_id, domain)
        REFERENCES iac_domains (workspace_id, name)
        ON DELETE CASCADE
);
