title: rag vault reindex guide
namespace: oracle
tags: [rag, vault, reindex, rag_vault-index, rag_oracle-index, indexing, KB, content_type, rag vault reindex]
related_tools: [rag_vault-reindex, rag_oracle-index, rag_oracle-search, rag_status, rag_metadata-search]
domain: workflows
search_phrases:
  - rag vault reindex oracle index pgvector KB scope-doc content-type directory
  - rag_vault-index rag_oracle-index delta full reindex review gate unblock
  - rag vault diagnose guide missing from search oracle chunker H2 format

## rag-vault-reindex
The RAG vault indexes Obsidian vault documents (scope docs, KB entries, patterns, workflows) in pgvector for semantic search. The `rag_vault-index` MCP tool reindexes the vault. It supports a full reindex with no parameters or a delta reindex with `files=[...]`.

## rag.vault-index
Run `rag_vault-index` with no parameters for a full vault reindex. Run `rag_vault-index files=["obsidian-vault/KB/topic.md"]` for a delta reindex of changed files. After commits that add new `.md` files, run a delta reindex to clear the review gate.

## rag.oracle-index
Use `rag_oracle-index` to index Oracle guides manually: `rag_oracle-index documents=[{id:"oracle-guide-X", text:"...", source:"docs/oracle-guides/X.md"}]`. The handler automatically sets `namespace="oracle"`. `OracleChunker` requires H2 headings in lowercase-hyphen tool-name format with no spaces. Use `rag_oracle-search query="<term>"` to search indexed guides.

## content-type-by-dir
Directory to `content_type` mapping is fixed. `12-Scope-Docs/` maps to `scope-doc`. `KB/` maps to `kb-entry` (CD-909 fix: `contentTypeByDir["KB"]="kb-entry"`). `patterns/` maps to `pattern`. `workflows/` maps to `workflow`. `governance/` maps to `governance`. `tool-reference/` maps to `tool-reference`. `quick_reference/` maps to `quick-reference`.

## rag-status
`rag_status` returns `store_type` and health, such as `{store_type:"pgvector", status:"ok"}`. Run `rag_status` first when you debug search failures.

## diagnose-rag-vault
When a guide does not appear in search, run these steps:
1. Run `rag_status` to check store health.
2. Run `rag_metadata-search query="oracle guide" filters={namespace:"oracle"}` to list indexed documents.
3. If the guide is absent, run `rag_oracle-index` to index it manually.
4. If the source file does not exist, create it in `docs/oracle-guides/` with valid H2 headings first.
5. Check the heading format. `OracleChunker` drops any H2 section that does not match `[a-z][a-z0-9-]*`.

## errors-rag-vault
- KB entries lack `content_type=kb-entry`: set `contentTypeByDir["KB"] = "kb-entry"`.
- Oracle guide is indexed but absent from search: `OracleChunker` dropped sections with invalid headings.
- `rag_vault-index` runs with no `files` parameter: it triggers a slow full reindex. Use it only when needed.
- Review gate blocks the move: run `domainmap_analyze` and `rag_vault-index` after the latest commit.

## oracle-artifact-format
Canonical Oracle guides require H2 headings `## slug` where `slug` matches `^[a-z][a-z0-9-]*$` (lowercase, hyphens, no underscores, no uppercase, no spaces). Write dense English text under each heading. By content rule (EP-120/CD-1235, hybrid token-saving style), `-example` sections should use one compact code block with real calls. Code saves tokens and gives exact syntax, and `-example` chunks rarely win top retrieval over overview chunks. All other sections (overview, `-parameters`, `-errors`, `-antipatterns`) use one dense paragraph of 3 to 6 lines. Do not use bullets, ALL CAPS labels with colons, code blocks, or multiple paragraphs in those sections. Include the tool name, inline parameters (type and required status), expected return, and common errors with HTTP code and literal message. Put frontmatter at the top with `title:`, `namespace: oracle` (or `domain:`), `tags: [...]`, `related_tools: [...]`, and `search_phrases:`. `OracleChunker` ignores optional `---` delimiters. Store files in `docs/oracle-guides/`. `OracleChunker` splits on `^## ` and drops non-matching headings. Use `rag_oracle-index` for ad-hoc global indexing (`workspace_id=""`). Use `oracle.reindex` for a full disk rebuild. Run `/oracle-artifact-add` before you write a new section to enforce lint, template, `oracle.audit`, and `rag_oracle-index`.

## rag.oracle-search
`rag.oracle-search` (also exposed as `rag_oracle-search`) runs semantic search over indexed Oracle guides. It requires `query` and accepts optional `top_k` (default 5) and optional `domain`. The response always includes `results` (raw score ranking). Since `CD-ORACLE-SEARCH-SYNTHESIS`, it also includes `synthesis`, a deterministic grouping of the same `results` by `OracleChunker` `chunk_type`. The four buckets are `o_que_e_para_que_serve` (overview), `como_usar` (parameters and example), `boas_praticas` (errors and antipatterns), and `outros` (missing or unknown `chunk_type`). The grouping preserves the original score order and never calls a second search or an LLM. `ukar-cli help "<text>"` (EP-116) calls this tool and prints the formatted buckets instead of raw JSON.
