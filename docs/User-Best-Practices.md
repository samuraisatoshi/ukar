# User Best Practices & Prompt Cookbook

You do **not** need to memorize Ukar tool names, parameters, or MCP profiles.
Open your project folder, talk in plain language, and start requests with **`mcp ukar <request>`** (for example: *"mcp ukar map this codebase"*).

Ukar's thin frontdoor skill and **Oracle** automatically translate your intent into the right governed workflow.

---

## The Golden Rule: Just Say `mcp ukar <request>`

| Instead of memorizing… | Just type… |
| --- | --- |
| `workspace_register` + `domainmap_analyze` + `rag_index` | `"mcp ukar register this project as a workspace and map the codebase"` |
| `kanban_next-step` + `kanban_card-move` | `"mcp ukar check where we stopped and continue the next valid step"` |
| `domainmap_where-is` + `file_read-section` | `"mcp ukar find where webhook signatures are verified and explain how it works"` |
| `workspace_kb-search` + `context_search` | `"mcp ukar search our KB and past notes for this database timeout error"` |
| `ai-config.set-role` / `ukar-cli ai configure` | `"mcp ukar configure opencode-api for reasoning, grok-bot as antagonist, and ollama-cloud for embeddings"` |

You can write requests in **English, Portuguese, or any language your LLM understands**.

---

## Copy-Paste Prompt Cookbook

### 1. Start a New Project or Onboard a Legacy Repo
- `"mcp ukar register this folder as a standalone workspace and analyze the domain map"`
- `"mcp ukar give me a short architecture summary of the main modules and entry points"`
- `"mcp ukar ask the Oracle how to bootstrap a legacy codebase with large files"`

### 2. Plan Work on the Kanban Board
- `"mcp ukar create a sprint for v1.2, add 3 cards for user authentication with clear acceptance criteria, and show what is ready"`
- `"mcp ukar break card CD-101 into atomic tasks and check for file conflicts before starting"`
- `"mcp ukar show a concise status summary of the current sprint — bullets only, no long report"`

### 3. Deliver a Feature or Bug Fix Safely
- `"mcp ukar start the next ready card, check any linked business rules first, implement with tests, and validate"`
- `"mcp ukar fix the bug described in issue #42 using a clean card, focused edits, and regression tests"`
- `"mcp ukar check if the current changes drift from any ontology rule or formal spec before moving to done"`

### 4. Debug & Reuse Past Lessons
- `"mcp ukar search the workspace KB, tips, and failed attempts for this error before changing code"`
- `"mcp ukar record the root cause and fix for this bug in the workspace KB so we never repeat it"`
- `"mcp ukar run a doctor check on my local setup and tell me the exact fix"`

### 5. Manage Context & Start Fresh Chats
- `"mcp ukar start a context session for sprint SP-12"`
- `"mcp ukar save a checkpoint of where we are, what passed, and what remains"`
- `"mcp ukar finish this session and generate a handoff so I can open a fresh chat"`
- `"mcp ukar resume the latest handoff and show the active Kanban card status"`

*(See [Context-Memory-Economy.md](Context-Memory-Economy.md) for why fresh chats per sprint save massive context memory.)*

### 6. Configure Heterogeneous AI Providers (No Local GPU Required)
- `"mcp ukar inspect available AI providers and suggest a setup for a laptop with no GPU"`
- `"mcp ukar use opencode-api with a fast model for simple and triage tasks, a stronger model for reasoning, grok-bot for antagonist review, and ollama-cloud for embeddings"`
- `"mcp ukar validate my AI provider configuration and check every role"`

### 7. Run Parallel Agents (Swarm)
- `"mcp ukar check which tasks in sprint SP-12 touch disjoint files and can run in parallel"`
- `"mcp ukar launch isolated worktree workers for CT-1 and CT-2 using our local pool cap"`
- `"mcp ukar show swarm run status and summarize which workers finished or failed"`

### 8. Export & Import Between Machines
- `"mcp ukar export this workspace to a .tipiti archive"`
- `"mcp ukar import /path/to/my-app.tipiti into ~/projects/my-app"`

---

## Daily Habits That Give You the Best Results

1. **Ask for concise summaries:** Add *"bullets only, short summary"* whenever you want fast status updates without burning output tokens.
2. **Work on one active card per chat:** Mixing unrelated features in one chat confuses the agent and pollutes context.
3. **Always let Ukar check before editing:** Mapping symbols and checking the KB takes seconds and stops agents from rewriting existing helpers or repeating failed attempts.
4. **Verify with real tests:** Treat *"looks right"* as a guess. Ask the agent to run the real build and test suite before closing a card.
5. **Close the loop:** Record non-obvious findings in the workspace KB so future chats and teammates inherit them automatically.
6. **Start fresh per sprint or card:** Do not push a single chat through 5 auto-compactions. Save a handoff and open a new chat (see [Context-Memory-Economy.md](Context-Memory-Economy.md)).

---

## Anti-Patterns to Avoid

| Avoid | Do This Instead |
| --- | --- |
| Trying to remember exact MCP tool names | Say `"mcp ukar <what you want>"` in plain language |
| Pasting entire 1,000-line files into chat | Ask `"mcp ukar locate <symbol> and read only the relevant lines"` |
| Staying in one endless compacted chat | Use a context session per sprint/card and resume via handoff in a fresh chat |
| Asking the agent to bypass the Kanban card gate | Open a quick card so edits, criteria, and tests stay tracked |
| Requesting edits in Repo B from a chat opened in Repo A | Open a fresh chat inside Repo B's folder (see [Harness-Setup.md](Harness-Setup.md)) |
| Asking for giant prose reports after every run | Ask for short bullet summaries and drill down only on items you care about |

---

## Related Guides

- [Context-Memory-Economy.md](Context-Memory-Economy.md) — Save context tokens and avoid compaction drift
- [Harness-Setup.md](Harness-Setup.md) — Global vs. project MCP config and workspace leak prevention
- [Agent-Swarms-Guide.md](Agent-Swarms-Guide.md) — Running swarms across headless CLIs, Grok Bots, Ollama, and cloud APIs
- [Dev-Best-Practices.md](Dev-Best-Practices.md) — Guardrail rules enforced inside Ukar-governed repositories
- [Oracle.md](Oracle.md) — How Ukar resolves natural-language requests to tool guides
- [oracle-guides/entry-exit-skills.md](oracle-guides/entry-exit-skills.md) — Lightweight `ukar-frame` (pre-grooming) and `ukar-unslop` (pre-review) prompts
