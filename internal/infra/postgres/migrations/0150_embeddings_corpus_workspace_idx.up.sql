-- Workspace-scoped search over the domain-map corpus (CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER).
-- Rules: 12-Scope-Docs/CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER.md (Decisions 2, 9, 16); builds on 0149.
CREATE INDEX IF NOT EXISTS embeddings_corpus_ws_idx
    ON embeddings ((metadata->>'workspace_id'))
    WHERE namespace = 'code' AND metadata->>'domain_map' = 'true';
