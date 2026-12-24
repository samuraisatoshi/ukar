# Legacy Codebase Bootstrap

This guide shows how to start work in an unfamiliar legacy codebase with large files. Do not read the entire codebase. Build a queryable map first, then read only the lines that your task requires. `domainmap` builds the map. `rag` searches by meaning. `code-execution` aggregates results without filling context. [Oracle](/Oracle) provides tool syntax without guessing.

## Core rule: map before you read

Do not read a 4,000-line file from start to finish. Use these tools in order:

1. **`domainmap_analyze`**: Run this once or after a large change. It extracts entities (functions, types, structs, classes) and relations (`calls`, `imports`, `implements`, `embeds`, `depends`, `references`) into a graph. Pass `language` (such as `go`, `typescript`, `kotlin`, `swift`) or omit it to scan all languages. The default `mode="syntax"` runs fast. Use `mode="type_check"` when you need exact `implements` and `calls` links. That mode runs slower and requires a working build.
2. **`domainmap_query`**: Search extracted entities by meaning. For example, search for code that validates a card transition instead of guessing an identifier name.
3. **`domainmap_where-is`**: After you know the FQN (from step 2 or a stack trace), fetch its exact `file:line`.
4. **`domainmap_impact`**: Before you edit code, inspect the downstream graph (`calls`, `imports`) up to N hops to find the blast radius.
5. **`rag_search`**: Search code chunks by concept when you do not know the entity name. Examples include retry backoff and auth token refresh.
6. **`rag_snippet`**: After you have a file and line range, read only that window with `context_lines` on each side.

Read a full file only when your task requires the entire file, such as a complete rewrite. Run `domainmap_impact` first to see every affected caller.

## Day-zero bootstrap on an unfamiliar repo

1. Run `domainmap_analyze workspace_id="..."` to build the graph. Large multi-language repositories take longer. Wait for completion before you run queries.
2. Run `domainmap_gate-check workspace_id="..."` to check conformance. It lists import cycles, cross-context imports, layer violations, and oversized files. Use this report to locate risk areas, not as an automatic task list.
3. Start your task with `domainmap_query`. Describe the task in plain language instead of guessing a symbol name.
4. On legacy repos without clear bounded contexts, `domainmap` can miss concepts. Fall back to `rag_search` with a concept query, then narrow with `rag_snippet`.
5. Read only the target lines with `rag_snippet` and enough `context_lines` to show the function. Edit the code. Run `domainmap_impact` on the changed symbols to check downstream impact. Run tests for real verification.

For composite questions across the repository (for example, LOC limit violations or churn by context), do not loop `domainmap_query` manually. Write a script that calls `domainmap_gate-check` or `domainmap_query`, aggregates results, and returns a summary. This `code-execution` pattern (EP-071) cuts context usage by about 99%.

## When to refactor versus keep as-is

Do not refactor code without a clear reason. Apply these gates to decide.

**Refactor during the current task only when all three conditions hold:**
- Your task already requires an edit to that file. Do not refactor unrelated files.
- `domainmap_gate-check` flags the file for a LOC violation, layer violation, or import cycle that your change would worsen.
- `domainmap_impact` shows a blast radius that you can test safely. If the fan-out is large and untested, open a separate refactor card.

**Keep the file as-is when:**
- The file works, your task does not require changing it, and your task does not depend on cleaner internals.
- The file changes often but has low complexity.
- The file has no test coverage. Refactoring untested legacy code causes regressions. Add characterization tests first in a separate step if a refactor is necessary.

**Open a separate refactor card when:**
- The file fails `domainmap_gate-check` across multiple unrelated cards. Recurring violations justify dedicated time.
- The blast radius from `domainmap_impact` is large. Separating the refactor keeps reviews, test failures, and rollbacks independent.

The size convention for this codebase is 550 LOC per file or fewer (SOLID and DDD). Conformance gates enforce this limit where required. Treat files above 550 LOC as candidates, not automatic rewrites.

## Common pitfalls

- **Reading a large file before a task needs it.** This wastes context that `domainmap_query` and `rag_search` can save.
- **Using `grep` for a guessed identifier.** Legacy code often lacks consistent naming. Use semantic search (`domainmap_query`, `rag_search`) instead.
- **Bundling opportunistic refactors with unrelated bug fixes.** Mixed diffs make review and testing hard. Follow the refactor gates above.
- **Using a stale map.** `domainmap_analyze` creates a snapshot. Run it again after large changes before trusting `domainmap_query` or `domainmap_impact`.
- **Skipping `domainmap_impact` before editing.** Check the caller graph before you change code, not after CI fails.

See also: [Dev-Best-Practices](/Dev-Best-Practices) for session rules, and [Oracle](/Oracle) for tool syntax lookup.
