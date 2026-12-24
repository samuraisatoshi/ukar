CREATE TABLE IF NOT EXISTS icg_templates (
    entity_type   TEXT PRIMARY KEY,
    template_body TEXT        NOT NULL,
    description   TEXT        NOT NULL DEFAULT '',
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
