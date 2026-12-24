-- 0089_icg_policies_seed_w3.down.sql
DELETE FROM icg_policies WHERE id IN ('bucket-no-legacy-project', 'sa-least-privilege');
