# Ukar and `pstack` — A Technical Comparison of Two Approaches

`pstack` (by Lauren Tan) and **Ukar** solve related problems in AI-assisted software engineering, but they work at different layers.

- **`pstack`** lives **inside the prompt layer** as modular Markdown skills, principles, and playbooks (`poteto-mode`, `/how`, `/why`, `/architect`, `/arena`, `/tdd`, `/interrogate`, `/unslop`, `/prove-it-works`). It is fast to install and helps an interactive developer think carefully in the editor.
- **Ukar** lives **outside the prompt** as a deterministic control plane (`ukar-core` static Go binary + PostgreSQL/pgvector + MCP + hooks/gateway). Rules, state transitions, architecture checks, and permissions run on the server, not only in the model's context window.

This page does not argue against `pstack`. It compares techniques so teams can see why Ukar implements these ideas differently — especially for autonomous bots such as **Grok Bots** and multi-agent swarms.

---

## Side-by-Side Comparison (8 Pillars)

| Pillar | `pstack` (prompt-layer skills) | Ukar (deterministic control plane) | Why Ukar takes this path |
| --- | --- | --- | --- |
| **1. Work sequence & hierarchy** | Session-scoped tasks and playbooks inside the active chat | Persistent FSM hierarchy: `Roadmap → Release → Roadmap Item → Epic → Sprint → Card → CardTask` with grooming and grooming validation | Bots do not lose state on restart, and `kanban_next-step` blocks writes without an active `doing` task. |
| **2. Closed-loop ontology & drift** | Static Markdown docs that agents must remember to read | Live TBox **Domain Ontology** ([Ontology-Memory-and-Drift.md](Ontology-Memory-and-Drift.md)): auto-injected `≤ 500`-token `ontology.brief`, diff-scoped `ResolveBusinessImpact`, and SHA-256 `edges-verify` | Stops bots from forgetting existing capabilities, repeating rejected decisions, or silently breaking old rules. |
| **3. Formal specifications** | Textual plans and design review in chat | Mandatory `spec/*.spock` / TLA+ models for critical flows plus a `review → tested` SHA-256 drift gate | Passing a shallow unit test is not enough; core invariants are checked against code drift automatically. |
| **4. Architecture as an agent multiplier** | Relies on codebase patterns as found | Enforces **DDD + Hexagonal Architecture** and a strict **`≤ 540` LOC per file** limit (`internal/archtest`) | Small, isolated files cut token waste, speed up unit feedback, and keep parallel swarm workers from colliding. |
| **5. Playbooks & principles** | Principles and playbooks loaded as Markdown skills in context | `< 150`-token MCP front door plus on-demand resources (`ukar://playbooks/{type}`, `ukar://principles/{id}`) injected per card column | Keeps initial context tiny and delivers only the checklist for the current step (`playbook_strict` optional). |
| **6. Hypothesis testing (`/arena`)** | Ephemeral `/arena` comparison of competing approaches in chat | **Parabok** ([`samuraisatoshi/parabok`](https://github.com/samuraisatoshi/parabok)) — durable hypothesis graph + Pareto frontier outside Git, synced via `ukar-cli plugin sync` | Hypotheses (`H1..Hn`) are measured, compared by Pareto dominance, and archived so bots never burn tokens repeating rejected paths. |
| **7. Adversarial review & proof** | Prompt-driven subagent reviews (`/interrogate`, `/prove-it-works`) | Server-side **`Author != Judge`** cross-vendor review + **Attack-the-Premise** lock after 2 consecutive failures requiring `measured` evidence | A model cannot approve its own output or loop blindly on a wrong premise; the server blocks the state transition. |
| **8. Swarms & autonomous bots** | Local session-oriented `/swarm` | Multi-runtime `RuntimeRouter` (`native`, `cli`, `opencode`, `acp`, `remote`), isolated `git worktree`, `LocalPoolSemaphore`, `/mcp/v1/stream`, ephemeral `ukar_bot_*` RBAC tokens, and [Tipiti](https://github.com/samuraisatoshi/tipiti)/NFSv3 portability *(optional companion archive tool by the same author)* | Lets local zero-key models and remote **Grok Bots** run safely in parallel with strict per-task permissions and zero disk explosion on migration. |

---

## 1. Governed Work Sequence (`Roadmap → CardTask`)

Prompt-based workflows guide what happens inside one conversation.
In a team or bot factory, work spans days, branches, machines, and multiple agents.

Ukar enforces one durable chain backed by a finite-state machine (FSM) in PostgreSQL:

```text
Roadmap → Release → Roadmap Item → Epic → Sprint → Card → CardTask
```

- **Grooming and validation (`grooming → ready`):** A bot cannot start coding from a vague sentence. Cards are refined, decomposed into atomic `CardTasks` with concrete acceptance criteria, and validated before moving to `ready`.
- **Conflict-aware sprints (`sprint-conflict-detect`):** The scheduler detects overlapping targets so parallel swarm workers run without stepping on each other's files.
- **Deterministic next step (`kanban_next-step` + `doing` gate):** The server tells each agent the exact next valid action and rejects file edits when no active `CardTask` is in `doing`.
- **Traceable cost and delivery:** Token spend and completion roll up from `CardTask → Card → Sprint → Epic → Roadmap / Release`.

---

## 2. Mandatory Formal Specifications & Drift Gates

For state machines, concurrency, permissions, and data-safety flows, unit tests alone can miss rare edge cases.
Ukar treats formal specifications (`spec/*.spock`, `tlc-rs` / TLA+) as first-class artifacts:

- Critical invariants are modeled and checked before implementation completes.
- A SHA-256 **formal drift gate** blocks `review → tested` when implementation changes diverge from verified spec hashes.

---

## 3. Why DDD + Hexagonal + `≤ 540` LOC Matters for Agents and Swarms

Clean architecture is often dismissed as academic overhead.
With LLM agents and parallel swarms, it directly improves **token cost**, **speed**, and **reliability**:

1. **Lower token burn:** A 3,000-line "god file" forces every agent edit to read thousands of irrelevant tokens, increasing cost and *lost-in-the-middle* mistakes. With **`≤ 540` lines per file** (`internal/archtest`) and **DomainMap** (*search-before-read*), agents read only the exact symbol they need.
2. **Parallel swarms without domino failures:** Because `domain/` has zero infrastructure imports and bounded contexts are isolated by `internal/archtest`, two bots can build different adapters (for example `infra/tipiti` and `infra/httpapi`) against the same domain port at the same time — with zero merge collisions and zero cross-context leakage.
3. **Millisecond feedback loops:** Pure domain logic and interface-backed use cases test in milliseconds with fakes, catching mistakes before expensive integration runs.
4. **Stronger results on smaller local models:** Short files, single responsibility, and mechanical boundary checks reduce hallucinations — making zero-key local models (Ollama/Magnitude) practical inside the factory.

---

## 4. Hypothesis Management: `/arena` vs. **Parabok**

Both ecosystems recognize that the first idea is not always the best one.
The difference is **durability and measurement**:

- **`/arena`** explores competing solutions inside a chat session — great for quick interactive ideation, but the reasoning fades when the session closes.
- **Parabok** (`samuraisatoshi/parabok`, integrated as an official Ukar plugin in `config/external-plugins.yaml`) maintains a **durable hypothesis graph and Pareto frontier outside Git**.
- Real campaigns recorded in [docs/Decisions.md](Decisions.md) demonstrate the workflow:
  - **`a2a-compact-remote` (ADR-017):** Evaluated 5 wire-format hypotheses (`H0..H4`). Winner `H4` (escaped positional TSV `UAP/1`) proved **`-67.5%` tokens** vs. prose while preserving `100%` exact round-trip and `100%` spoof blocking. `H1` was explicitly rejected and logged.
  - **`swarm-multi-factory` (ADR-016):** Evaluated 4 runtime architectures (`H0..H3`) across startup latency, dual-auth coverage, dependencies, and complexity before choosing hybrid `H3`.
- Rejected hypotheses, token spend, and promotions sync back to Ukar via `ukar-cli plugin sync`, so future bots never waste tokens re-testing a failed approach.

---

## 5. Why This Matters for Autonomous Bots (Such as Grok Bots)

A human sitting in an IDE notices immediately when an agent skips a rule written in Markdown.
An autonomous remote bot running in a loop has no human watching every step.

Ukar gives **Grok Bots** hard server-side guardrails:

- **Scoped ephemeral tokens (`ukar_bot_*`):** Bound to one `workspace_id`, `worker_id`, and `card_task_id`. Out-of-scope calls fail with HTTP `403`, and tokens revoke atomically.
- **Oracle discovery:** Bots query `oracle_consult` to find the exact tool and schema instead of loading hundreds of tool definitions into their prompt.
- **Crash-safe handoffs:** State lives in PostgreSQL, so if a bot times out or switches model, the next worker resumes from the exact checkpoint.
- **Loop circuit breaker (*Attack-the-Premise*):** After 2 consecutive failures, the server locks the task until the agent records a new `measured` premise instead of retrying blindly.

---

## 6. Convergence: Architecture as the Harness

Recent shifts in prompt-first workflows show strong convergence around one principle: **move deterministic and empirical enforcement out of Markdown playbooks and let the architecture act as the harness**.

In practice, multi-agent setups — including Lauren Tan's recent `Grok @build` projects and independent community analyses of `pstack` — increasingly keep skills light and push invariants into mechanical enforcement and extreme Shift Left checks.

This creates a clean three-zone split where lightweight prompt skills and Ukar complement each other:

| Zone | Best Owned By | Concrete Examples |
| --- | --- | --- |
| **Human Entry** *(framing and domain vocabulary)* | Lightweight cognitive skills | Restating intent, reframing a problem with precise technical terms, and sharpening requirements before work starts |
| **Deterministic & Empirical Middle** *(architecture as harness)* | **Ukar control plane** (`ukar-core`) | Persistent Kanban FSM, claim-first ownership, `DomainMap` codebase maps (*Feature Map*), native TLA+/Spock formal specs, `≤ 540` LOC hexagonal boundaries, and `Author != Judge` gates |
| **Human Exit** *(taste, prose hygiene, and reflection)* | Lightweight review skills + Ukar gates | Polishing prose, removing unnecessary comments, reflecting on decisions, and confirming outcomes with `measured` evidence |

Notice why this matters outside "infinite token" environments:

- When the **middle** lives in server-side architecture instead of large prose playbooks, **lighter or local zero-key models** can navigate the codebase, obey invariants, and avoid drift with far fewer prompt tokens.
- Teams that already use formal verification in their architecture (`spec/*.spock` / TLC) do not have to ask an LLM to re-invent formal verification skills in chat.

---

## 7. What `pstack` Does Well That Ukar Does Not Copy

To be honest and fair, two strengths of `pstack` are intentionally outside Ukar's scope:

- **Zero-infrastructure Markdown install (`npx skills add`):** For a quick solo experiment where running PostgreSQL and a local daemon is overkill, pure Markdown skills are unbeatable. Ukar accepts local infrastructure on purpose to deliver durable memory, isolation, RBAC, and multi-machine portability.
- **Theatrical prompt personas (such as "Comment Sicko"):** Playful personas are engaging for humans in interactive sessions, yet behave inconsistently across different model vendors. Ukar favors objective, vendor-neutral contracts (`ASD-STE100`, `archtest`, `Author != Judge`, `measured` evidence).

---

## Choosing Between Them (or Using Both)

- Pick **`pstack`** when you want lightweight, zero-infra skill prompts for solo interactive exploration and human entry/exit framing.
- Pick **Ukar** when you want **the architecture itself to be the harness**: durable memory, governed Kanban workflows, formal invariants, DDD/Hexagonal token efficiency, measured Parabok experiments, and safe multi-runtime bot swarms.
- Combine both cleanly: keep lightweight cognitive skills at the human entry and exit edges, and let Ukar enforce the deterministic architectural middle.

Next chapter: [Software-Factory-Swarm.md](Software-Factory-Swarm.md) — see how all of these pieces assemble into a working agent factory.
