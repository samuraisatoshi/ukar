-- EP-112 W3 (CD-1105): optional auto-discover before compliance eval.
ALTER TABLE icg_assessments
    ADD COLUMN IF NOT EXISTS auto_discover boolean NOT NULL DEFAULT false;
