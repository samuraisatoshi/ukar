-- 0154 down: the two v2 policies go back on and the v3 policy is deleted.
-- It does not know if a v2 policy was off before the up. It turns both on.
UPDATE icg_policies SET active = true WHERE id IN ('service-must-use-sa-v2', 'service-must-use-dedicated-sa-v2');
DELETE FROM icg_policies WHERE id = 'service-must-use-dedicated-sa-v3';
