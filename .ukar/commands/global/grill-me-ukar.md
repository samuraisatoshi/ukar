---
description: Runs a structured interview (grill-me) to refine a vague idea, card, or decision into a defensible decision log
---
Run a structured interview on `$ARGUMENTS` (the idea, card, or decision to refine). Continue until you produce a decision log that the user can defend point by point. If `$ARGUMENTS` is empty, ask what the user wants to refine before you start.

This command is self-contained. The Ukar `bootstrap` syncs it from `.ukar/commands/global/` in the `ukar-core` repository. Edit the source file there, never here (`CD-GRILL-ME-UKAR-GLOBAL-INSTALL`). If the session runs inside an Ukar workspace with `.ukar/commands/grill-me.md`, read it for the full protocol. Use the relative path with `mcp__ukar-code__file_read`. Otherwise, use the summary below.

## Protocol summary

- **Mechanics**: Ask questions in frontier rounds. Put all askable questions in each round. Never ask one question at a time.
- **Seven mandatory categories**: Cover UI states, error handling and edge cases, tokens and design system, accessibility, data model, NFRs, and decision dependencies. Mark any unanswered item as `PENDING` in the decision log. Never invent an answer.
- **Ungrillable questions**: Stop when a question is subjective without objective criteria. Stop also after two hesitant or contradictory answers. Mark the item as `REQUIRES PROTOTYPE`.
- **Scope guard**: Stop near 200 total questions. Recommend that the user split the card or epic.
- **grill-with-docs variant**: If the idea touches existing code, run `domainmap_query`, `domainmap_rag-search`, or `vault_search` before round one. State the findings instead of asking about known facts.
- **Conversation-only interview**: Do not call `qa_ask`, `qa_answer`, `qa_decide`, or any other MCP tool during the interview itself. Do not write `scope_doc`, card ACs, or any file during the session.
- **Final output**: Deliver a free-text decision log to the user. Use the format `CATEGORY: decision — rationale`. Add a section for consulted code context and a `PENDING:` section. The user decides the next step (for example, pasting into `kanban_auto-groom elicited_decisions`).

Start now. If `.ukar/commands/grill-me.md` exists, read and follow it in full. It contains complete examples for each section. Otherwise, follow the summary above.
