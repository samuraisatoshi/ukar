# Oracle

Ukar exposes several hundred tools across seven MCP servers (see [Multi-MCP](/Multi-MCP)).
Reading every JSON schema up front fills the context window before work begins.
The **Oracle** solves this problem.
It provides a semantic search index of **tool-usage guides**, separate from tool registration.

## How it works

`rag_oracle-search` embeds your query and returns the top-k matching chunks from usage guides.
Each guide is a markdown file for one tool or a small tool group.
Guides list syntax, parameters, examples, and common pitfalls.
This index stays separate from code search:

| Tool | Index | Question it answers |
|---|---|---|
| `rag_search` / `rag_snippet` | Source code (and vault docs via `doc_class`) | Where is this code, and what does it do? |
| `rag_oracle-search` | Tool-usage guides (`docs/oracle-guides/*.md`) | Which tool fits, and how do I call it? |

Filter by `domain`:
- `tools` — syntax, parameters, and examples
- `governance` — policies, gates, and guardrails
- `workflows` — multi-step procedures
- `patterns` — architecture patterns
- `quick_reference` — checklists

## Why use the Oracle

Without the Oracle, agents either guess parameters and hit repeated validation errors, or load dozens of schemas up front.
With the Oracle, agents load schemas only when needed.
Run a short natural-language query to find the right tool and get current usage notes.
The guide-factory pipeline builds and updates guides from the real registered schema, not from memory or old changelogs.

This follows the [Legacy-Codebase-Bootstrap](/Legacy-Codebase-Bootstrap) rule: map and search before reading full files.
Apply that rule to tools just as you apply it to code.

## Self-auditing

The Oracle checks its own coverage instead of assuming completeness:

- `oracle_coverage-audit` compares exposed tools (MCP registration call sites) against tools with indexed guides.
  The last run reported **642 tools total, 639 documented (99.53%)**, and 3 tools without guides.
  A few guides referenced renamed or removed tools (`related_tools_mortos`).
  Re-run this audit for current counts, because totals change every sprint.
- `oracle_gaps-report` lists real query clusters that score below the match threshold.
  Cross-workspace queries share this index, so results include some noise.
  Even so, this report shows where agents miss matches during real work.
- `oracle_stale-report` and `oracle_stale-resolve` flag guides whose tool or parameter names do not match the live schema.
  See `tool-reference/audits/` in the vault for a live example of a stale guide.

## How to use the Oracle

1. Run `rag_oracle-search query="<your task>" domain="tools"` when a tool is unfamiliar or arguments fail validation.
2. Set `domain="governance"` when you need the right policy or gate.
3. Set `domain="workflows"` for multi-step procedures, such as a card lifecycle or deploy pipeline.
4. Set `domain="patterns"` for architecture pattern names and conventions.
5. If a real query finds no match, read the live tool schema (`ToolSearch` for deferred tools, or the tool description).
6. For Ukar maintainers: feed real gaps into `oracle_guide-factory-run` instead of working around them repeatedly.
