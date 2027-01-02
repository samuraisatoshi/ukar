# Context Memory Economy — Stop Compacting, Work by Session

One of the biggest hidden costs of AI-assisted coding is **context rot**: keeping one giant chat open through repeated auto-compactions.

When you let a chat compact again and again:
- Detailed constraints, file paths, and tool-routing rules get summarized away.
- The agent re-reads files it already checked and repeats failed ideas.
- Every turn pays to re-send bloated history, burning tokens and lowering accuracy.

**The better way:** Keep live state **outside** the chat (in the **Kanban board**, **Vault docs**, and **context sessions**), and open a **fresh chat for each sprint or card**.

---

## The Core Workflow: One Fresh Chat per Sprint (or Card)

```mermaid
flowchart LR
  A["New Chat<br/>(Sprint SP-12)"] --> B["Start Context Session<br/>(context_session-start)"]
  B --> C["Work on Active Card<br/>(Kanban + Vault SSOT)"]
  C --> D["Mid-Sprint Checkpoint<br/>(context_checkpoint)"]
  D --> E["Finish Session & Handoff<br/>(context_session-finish + handoff_generate)"]
  E --> F["Fresh New Chat<br/>(Sprint SP-13 or Next Card)"]
  F --> G["Resume Cleanly<br/>(handoff_resume-latest + kanban_board-view)"]
  G --> B
```

Instead of starting your next task at **85% context full of lossy summaries**, you start at **~5% context** with exact, database-backed truth.

### Prompts to Run at Each Step

You do not need to remember tool names — use plain language:

1. **Start of sprint / card:**
   > *"mcp ukar start a context session for sprint SP-12 and check the active card status"*
2. **During long work (every major milestone or before stopping):**
   > *"mcp ukar save a checkpoint in the current session with what passed, what failed, and the exact next step"*
3. **End of sprint / card (before closing the chat):**
   > *"mcp ukar finish the current context session with a concise summary and generate a handoff for the next chat"*
4. **In the brand-new chat:**
   > *"mcp ukar resume the latest handoff, check the live Kanban board status, and continue from the next valid step"*

> [!TIP]
> If a single sprint has several large cards, open one fresh chat **per card** rather than keeping one chat open for the entire sprint.

---

## How the Kanban Board Saves Context Memory

Chat history is a poor database. Ukar's **Kanban board** lives in PostgreSQL and acts as your live source of truth:

- **Mutable state lives on cards, not in chat:** Sprints, columns (`backlog → grooming → ready → doing → review → tested → done`), acceptance criteria, assignees, blockers, and `CardTasks` persist across chats and crashes.
- **Compact reads on demand:** `kanban_next-step` and `kanban_card-brief` return just the current state and next valid action — a few dozen tokens instead of scrolling through 500 messages.
- **No re-explaining progress:** When you open a new chat, the agent asks the board *"where are we?"* instead of asking you to summarize yesterday's work.

---

## How Vault Docs (SSOT) Save Context Memory

Pasting huge specs, architecture notes, or checklists into cards or chat wastes context on every turn.

- **Cards stay short:** Ukar's card policy caps descriptions (`≤ 1,000` chars) and criteria (`≤ 400` chars, `≤ 6` items).
- **Long truth lives in Vault docs (Single Source of Truth):** Put detailed specifications, design decisions, ADRs, runbooks, and investigation notes in Markdown Vault documents attached to the card.
- **Read only one heading at a time:** When an agent needs one section of a 400-line spec, `vault_read-section` fetches **only that heading** — leaving the other 350 lines out of context.

---

## 7 Concrete Context-Saving Techniques

| # | Technique | Why It Saves Tokens & Mistakes | How to Trigger It |
| --- | --- | --- | --- |
| 1 | **Context session per sprint/card + handoff** | Replaces lossy auto-compaction with clean restarts from exact DB truth | *"mcp ukar finish this session and generate a handoff"* |
| 2 | **Search before read** | Avoids dumping entire directories and 1,000-line files into chat | *"mcp ukar locate `<symbol>` and read only the relevant line range"* |
| 3 | **Right-sized MCP profiles** | Fewer registered tools = smaller turn-0 schema overhead and better tool selection | Use `core` (`ukar-core-lean`) or only the profiles you need (see [Harness-Setup.md](Harness-Setup.md)) |
| 4 | **Section-level Vault reads** | Reads one heading from a spec instead of loading the entire document | *"mcp ukar read only the API Contract section of the scope doc"* |
| 5 | **Compact Ontology briefs** | Auto-injects `≤ 500` tokens of active rules, invariants, and drift warnings | Automatic during card work (see [Ontology-Memory-and-Drift.md](Ontology-Memory-and-Drift.md)) |
| 6 | **Aggregate scripts over raw dumps** | Summarizes large audits or lists in code instead of returning 10,000 raw lines | *"mcp ukar run a summary script and return only counts and anomalies"* |
| 7 | **Optional MANS episodic memory** | Recalls durable decisions, discarded hypotheses, and past failure causes across sessions | Enabled via `UKAR_EPISODIC_MEMORY_PLUGIN=mans` (see rule below) |

> [!IMPORTANT]
> **Separation of responsibility (when using MANS episodic memory):**
> - **Mutable live card state** (which column a card is in, which criteria are met) **ALWAYS** comes from the **Kanban board** — never from episodic memory.
> - **Durable knowledge** (why an approach was rejected, root causes of failures, architectural decisions, exact stop point) goes into **context sessions, Vault docs, and optional MANS**.

---

## Native Multi-Harness Large-File Read Shunt

Ukar enforces a built-in shunt guardrail (default: `350` lines) across client hooks and `ukar-core` (`POST /tools/file.read`):

- Full reads of files over `350` lines with no `offset` or `limit` are blocked by default (`UKAR_SHUNT_MODE=block`).
- Indexed source files still return a consultive outline (HTTP `200`).
- Other large unbounded reads return HTTP `422` (or a hook block) redirecting to `doc_summarize` (`overview`, `sections`, or `fit` with `need`), `file_read-section`, `domainmap_rag-search`, or `file_read` with explicit `offset` and `limit`.
- Configure with `UKAR_SHUNT_MODE` (`block` | `warn` | `off`) and `UKAR_SHUNT_MIN_LINES` (default `350`). `UKAR_RECOVERY_MODE=1` disables enforcement temporarily.

---

## Daily Low-Token Checklist

- [ ] One chat = one project folder + one sprint (or one card).
- [ ] Start every chat by resuming the latest handoff and reading the live Kanban card brief.
- [ ] Put long plans and specs in Vault docs, not in chat messages or huge card descriptions.
- [ ] Ask for short bullet summaries (`"bullets only, no long report"`).
- [ ] Save a checkpoint before stepping away; finish the session + generate a handoff **before** your chat hits auto-compaction.
- [ ] Trim unused MCP profiles in repos that only need a subset of tools.

---

## Related Guides

- [User-Best-Practices.md](User-Best-Practices.md) — Natural-language `"mcp ukar ..."` prompt cookbook
- [Harness-Setup.md](Harness-Setup.md) — Configuring `split` vs. `core` MCP profiles safely
- [Ontology-Memory-and-Drift.md](Ontology-Memory-and-Drift.md) — How `≤ 500`-token ontology briefs work
- [oracle-guides/context-session.md](oracle-guides/context-session.md) — Reference for `context_session-*` and `context_checkpoint`
- [oracle-guides/mans-episodic-memory.md](oracle-guides/mans-episodic-memory.md) — Optional MANS sidecar setup and collective memory protocol
