---
title: "handoff domain guide"
namespace: oracle
tags: [handoff, generate, resume, latest-summary, checkpoint, session, context, query, chunk, rlm, context-rot]
domain: workflows
related_tools: [handoff_generate, handoff_resume]
search_phrases:
  - handoff generate resume latest-summary session context continuity
  - handoff checkpoint session-start context note todo session end
  - handoff workspace context restore session state next step
  - handoff query ask question relevant chunk without full content
---

## handoff-generate
`handoff.generate` saves session state in `.ukar/handoffs/`.
Parameters:
- `session_id` (required): active session identifier.
- `content`: markdown summary of session state.
- `collect_state=true`: appends `git log` output.
- `workspace_root`: root directory for git commands.

It returns `{id, path, collected}` and creates an automatic summary of about 300 characters.
Generate a handoff at the end of every session.
Without a handoff, the next session starts with no context.

## handoff-resume
`handoff.resume workspace_id="UKAR"` returns the latest workspace handoff.
The response holds `{content, summary, created_at, session_id, notes, todos, checkpoints}`.
Call it at the start of a new session to restore full context.
Skill `/resume-handoff` automates this flow.

## handoff-latest-summary
`handoff.latest-summary workspace_id="UKAR"` returns `{summary, session_id, created_at, handoff_id}`.
It returns a summary of about 300 characters without reading the full handoff.
When no handoff exists, it returns HTTP 404.
This 404 is normal; handle it with a fallback.
The session-start hook injects this summary into the initial session context.

## context-checkpoint
`context.checkpoint sessionId="<session_id>" content="completed work" currentAction="active work" planState="remaining plan"` creates a sequential checkpoint (`cp-1`, `cp-2`, and so on).
Checkpoints enrich the final handoff.
Use the parameter name `sessionId`, not `session_id`.

## fluxo-sessao-completo
Follow this full session sequence:

1. Call `context.session-start purpose="CD-XXX: title"` to get `session_id`.
2. Work on the card: edit, test, and commit.
3. Call `context.checkpoint` at each key milestone.
4. Call `context.note-add` for technical decisions.
5. Call `context.todo-add` for pending items.
6. Call `handoff.generate session_id=... content="..." collect_state=true` at session end.

Common errors:
- `handoff.generate` without `session_id` returns a validation error.
- `context.checkpoint` requires `sessionId`, not `session_id`.
- `handoff.latest-summary` with no handoffs returns a normal, non-fatal HTTP 404.

## handoff-query
`handoff.query {id?, workspace_id?, question}` queries a handoff's `Content` as data instead of returning the full document (RLM pattern to avoid context rot).
It splits `Content` in memory using 512 runes with 50-rune overlap.
It embeds all chunks in one `EmbedBatch` call and embeds `question`.
It ranks chunks by cosine similarity and returns only the top 5 chunks, never the raw `Content`.

The response holds `{handoff_id, question, chunks:[{index, text, score}], total_chunks, truncated}`.
`id` is optional and defaults to the latest workspace handoff (same lookup as `handoff.resume-latest`).
Use `handoff.query` instead of `handoff.resume` or `handoff.resume-latest` when you need one answer from a long session.
Keep `handoff.resume` and `handoff.resume-latest` when you need the full document.
Without an embedder (optional feature, nil-safe), the route returns HTTP 501.
