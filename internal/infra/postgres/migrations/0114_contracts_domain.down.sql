ALTER TABLE contract_dependents DROP CONSTRAINT contract_dependents_pkey;
ALTER TABLE contract_dependents DROP COLUMN dependent_domain;
ALTER TABLE contract_dependents ADD PRIMARY KEY (contract_id, dependent_workspace_id);

DROP INDEX IF EXISTS contracts_domain_idx;
ALTER TABLE contracts DROP COLUMN owner_domain;
