title: kb when to capture guide
namespace: oracle
tags: [kb, capture-triggers, kb-search, kb-hint-middleware, workspace-kb-add, oracle-search, adhoc, path-tag]
domain: governance
search_phrases:
  - kb when to capture triggers bug resolved design decision recurring error session end
  - kb capture trigger KBHintMiddleware workspace_kb-add publish session finish
  - kb exclusions what not to capture code paths changelogs ephemeral state vault
  - kb capture trigger ad-hoc script pipeline path tag inventory semantic dedup skillforge candidate


## kb-when-to-capture
Before any implementation, run this mandatory lookup sequence. First, call `workspace_kb-search` with `workspace_id`, `query`, and optional `k` to check for an existing solution. Next, call `workspace_tip-search`, then `rag_oracle-search`. Start implementation only after all three checks. Agents often fix bugs, make design choices, and hit failure patterns without recording them. `KBHintMiddleware` (`CD-1003`) reinforces capture after POST responses. When a response body matches a known error regex from `config/kb-error-patterns.yaml`, it injects a `kb_hint` field. That middleware runs an asynchronous `kb_search` with a 100ms timeout. It also tracks repeats by `X-Ukar-Session-ID`. When an agent calls the same mutating tool 3 or more times in 5 minutes, it injects `kb_hint` into the 200 response. Five triggers require a `workspace_kb-add` call. Each call returns `{id, status}` for later use.

## kb-capture-trigger-bug-resolved
This trigger fires when an agent tries two or more approaches before finding a working fix. Call `workspace_kb-add`. Map the observed symptom to `problem` and the working fix to `solution`. Map each failed attempt to `failed_approaches` as `{description, reason}`, focusing on non-obvious facts. Put the root cause in `rationale` and the scope limit in `solution_context`. This structured list of dead ends saves time for future sessions via `workspace_kb-search`. A good time to capture is when you close a card whose scope doc lists the attempts. Keep `problem` within 2000 characters and `solution` within 3000 characters. Distill facts instead of pasting raw logs.

## kb-capture-trigger-design-decision
This trigger fires when an agent selects one architectural or implementation option from two or more choices. Record the choice with `workspace_kb-add`. Do not write it into card `description` or `notes` fields, because RAG does not index card fields. Map the dilemma to `problem`, the decision to `solution`, trade-offs to `rationale`, and rejected options to `failed_approaches`. Good examples include choosing `gpt-oss` over `claude-haiku` for distillation. Other examples include noting that `file_*` tools accept absolute paths via `workspace.Directory` fallback. Another example is preferring `launchctl kickstart` over `start-ukar.sh` to avoid dropping active sessions. Publish with `workspace_kb-publish kb_id="<id>"` to index the two RAG documents.

## kb-capture-trigger-recurring-error
This trigger fires when the same error or failure pattern occurs two or more times in one session. `KBHintMiddleware` reinforces this by injecting `kb_hint` after the third repeated call to a mutating tool in 5 minutes (`CD-1003`). Stop blind retries. Run `workspace_kb-search` with the observed error in `query`. If a matching entry exists, apply its solution. If no entry exists, fix the error and call `workspace_kb-add`. Describe how to identify the pattern in `problem` and how to avoid it in `solution`. Repetition shows the capture cost pays off, because an error that appears twice often appears again in another session.

## kb-capture-trigger-session-end
This trigger fires when a session solves or discovers a non-obvious fact that can help future sessions. At session close (`context_session-finish` or `/context-checkpoint-ukar`), check whether any lesson lacks a KB entry. Capture missing lessons with `workspace_kb-add` and then `workspace_kb-publish`. Focus on insights that required investigation or contradicted initial expectations. Skip trivial summaries of completed steps. Draft entries do not appear in `workspace_kb-search`, which searches only published entries. Publish every entry you want future sessions to find. This trigger serves as a safety net for findings that the other triggers miss.

## kb-capture-trigger-adhoc-script
This trigger fires when an agent writes a one-off script outside product code. Examples include cleaning corrupt cache or bypassing a local infrastructure bug. Before writing the script, call `workspace_kb-search` with `tags:["adhoc"]` and search by problem. Do not search by filename, because the filename changes across sessions. If an equivalent `adhoc` entry exists, call `workspace_kb-update` on the canonical entry. Append `"path:<relative-path>"` to `tags`, and do not create a new entry. If no entry exists, call `workspace_kb-add` with `tags:["adhoc","path:<relative-path>"]`, then call `workspace_kb-publish`. The `path:` tag builds an inventory of known implementations across sessions. It is never a deduplication key. Always deduplicate by semantic `problem` search, not by filename. On publish, `CandidateDetectionService` (`skillforge`) compares the new entry against other `adhoc` entries. If manual search misses a semantic duplicate, it creates a `SkillCandidate` for review via `skillforge_candidate-list`.


## kb-capture-exclusions
Do not put every artifact into the KB. Wrong entries pollute the semantic index. Product source code already lives in git, so do not duplicate it in an entry. Git history tracks commit changelogs. File paths and line numbers change and make entries stale. Ephemeral runtime state has no lasting semantic value. Put journey narratives and scope docs in the episodic Vault via `vault_*` tools, which index automatically. Put progress status and blockers in kanban card fields. Put agent workflow preferences in `MEMORY.md`. Reserve the KB for curated problem/solution distillation created through `workspace_kb-add` and `workspace_kb-publish`. Keep `problem` at 2000 characters or fewer and `solution` at 3000 characters or fewer.
