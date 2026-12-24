-- 0114 (CD-CONTRACT-DOMAIN-REF): domain as a dimension of contract identity,
-- alongside (not replacing) workspace_id. The real dependency being modeled
-- is feature/domain -> contract, not workspace -> contract: two domains in
-- the same workspace are distinct producers/consumers.
--
-- owner_domain: NOT NULL DEFAULT '' so existing rows (contracts registered
-- before this column existed) get a recognisable sentinel, not NULL. New
-- writes always supply a real value (enforced in Go, contract.ErrEmptyOwnerDomain)
-- — this migration does not, and cannot, invent a domain for pre-existing
-- contracts it has no information about.
ALTER TABLE contracts ADD COLUMN IF NOT EXISTS owner_domain TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS contracts_domain_idx ON contracts (owner_domain);

-- dependent_domain joins the PK: a workspace may legitimately subscribe to
-- the same contract from more than one domain (each a distinct consumer with
-- its own notification needs). The PK swap itself is safe regardless of row
-- count (DEFAULT '' is still unique per existing (contract_id,
-- dependent_workspace_id) pair, so no collision is possible on backfill) —
-- but any row backfilled to dependent_domain='' would be permanently
-- un-removable via contract.unsubscribe, which rejects an empty
-- dependent_domain (ErrEmptyDependentDomain, no "caller's own domain" to
-- default from). That dead-row risk is what actually depends on the table
-- being empty as of this migration (confirmed zero rows in every known
-- deployment — subscriptions were deliberately withheld pending this schema,
-- per CD-CONTRACT-DOMAIN-REF) — verify this still holds before applying to
-- any deployment where contract.subscribe may already have been called.
ALTER TABLE contract_dependents ADD COLUMN IF NOT EXISTS dependent_domain TEXT NOT NULL DEFAULT '';
ALTER TABLE contract_dependents DROP CONSTRAINT contract_dependents_pkey;
ALTER TABLE contract_dependents ADD PRIMARY KEY (contract_id, dependent_workspace_id, dependent_domain);
