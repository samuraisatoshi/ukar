CREATE TABLE workspace_kb (
    id                TEXT        PRIMARY KEY,
    workspace_id      TEXT        NOT NULL,
    problem           TEXT        NOT NULL,
    failed_approaches JSONB       NOT NULL DEFAULT '[]',
    solution          TEXT        NOT NULL,
    solution_context  TEXT        NOT NULL DEFAULT '',
    rationale         TEXT        NOT NULL DEFAULT '',
    tags              TEXT[]      NOT NULL DEFAULT '{}',
    status            TEXT        NOT NULL DEFAULT 'draft',
    content_hash      TEXT        GENERATED ALWAYS AS (encode(sha256((problem || solution)::bytea), 'hex')) STORED,
    search_vector     tsvector    GENERATED ALWAYS AS (
        to_tsvector('pg_catalog.simple', coalesce(problem,'') || ' ' || coalesce(solution,''))
    ) STORED,
    rag_indexed_at    TIMESTAMPTZ NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON workspace_kb USING GIN (search_vector);
CREATE INDEX ON workspace_kb USING GIN (tags);
CREATE INDEX ON workspace_kb (workspace_id, status);
