-- 0112 (CD-CONTRACT-A3, EP-CONTRACT-GOV): canonical contract registry.
-- contracts holds current state (upsert by id); contract_versions is an
-- append-only history (one row per published version, never updated/deleted
-- except via CASCADE) so contract.changelog (CD-CONTRACT-D3) can reconstruct
-- the full evolution without relying on git blame or memory.
-- owner_workspace_id / dependent_workspace_id are NOT FK'd to a workspaces
-- table on purpose: this registry is cross-workspace by design (a component
-- repo's workspace row does not necessarily exist in whichever ukar-core
-- instance owns this table), same posture as a2a_identity_secret (0111).
CREATE TABLE IF NOT EXISTS contracts (
    id                 TEXT        PRIMARY KEY,
    contract_type      TEXT        NOT NULL CHECK (contract_type IN ('rest-api','event-schema','grpc','sdk-package','data-taxonomy')),
    owner_workspace_id TEXT        NOT NULL,
    version_major      INT         NOT NULL CHECK (version_major >= 0),
    version_minor      INT         NOT NULL CHECK (version_minor >= 0),
    version_patch      INT         NOT NULL CHECK (version_patch >= 0),
    status             TEXT        NOT NULL CHECK (status IN ('draft','stable','deprecated','sunset')),
    content_hash       TEXT        NOT NULL,
    vault_path         TEXT        NOT NULL,
    linked_symbol_fqn  TEXT        NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL,
    updated_at         TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS contracts_owner_idx ON contracts (owner_workspace_id);
CREATE INDEX IF NOT EXISTS contracts_type_idx ON contracts (contract_type);
CREATE INDEX IF NOT EXISTS contracts_content_hash_idx ON contracts (content_hash);

-- ON DELETE RESTRICT (not CASCADE): this is an audit trail. There is no
-- Delete on ContractRepository today, so this is latent, but if one is ever
-- added it must not be able to silently wipe history (CD-CONTRACT-A3 review).
CREATE TABLE IF NOT EXISTS contract_versions (
    contract_id   TEXT        NOT NULL REFERENCES contracts (id) ON DELETE RESTRICT,
    version_major INT         NOT NULL CHECK (version_major >= 0),
    version_minor INT         NOT NULL CHECK (version_minor >= 0),
    version_patch INT         NOT NULL CHECK (version_patch >= 0),
    content_hash  TEXT        NOT NULL,
    breaking      BOOLEAN     NOT NULL DEFAULT false,
    notes         TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (contract_id, version_major, version_minor, version_patch)
);

-- contract_dependents: a workspace self-registers as depending on a contract.
-- PK is the composite pair, NOT dependent_workspace_id alone — one workspace
-- legitimately depends on many contracts.
CREATE TABLE IF NOT EXISTS contract_dependents (
    contract_id            TEXT        NOT NULL REFERENCES contracts (id) ON DELETE CASCADE,
    dependent_workspace_id TEXT        NOT NULL,
    registered_at          TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (contract_id, dependent_workspace_id)
);

CREATE INDEX IF NOT EXISTS contract_dependents_dependent_idx ON contract_dependents (dependent_workspace_id);
