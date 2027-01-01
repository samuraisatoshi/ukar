# Software Factory with Agent Swarms and Grok Bots

Most teams start with **one developer + one AI chat**. That works for small edits, yet breaks down as soon as you want multiple tasks running safely in parallel.

Ukar turns that single chat into a **governed software factory**: you act as the **factory director** (setting goals and approving releases), while Ukar coordinates planning, R&D experiments, isolated workbenches, quality gates, and portable delivery.

<p align="center">
  <img src="assets/ukar-swarm-factory.gif" alt="Ukar multi-runtime software factory with Parabok, isolated worktrees, Grok Bots, and quality gates" width="760" />
</p>

---

## The End-to-End Assembly Line

```mermaid
flowchart LR
  A["Roadmap / Release / Epic"] --> B["Parabok R&D<br/>(Hypotheses + Pareto)"]
  B --> C["Ontology & Formal Spec<br/>(TBox · Spock / TLA+)"]
  C --> D["Grooming & Impact<br/>(ResolveBusinessImpact · CardTasks)"]
  D --> E1["Worktree T1<br/>Ollama / Magnitude"]
  D --> E2["Worktree T2<br/>Grok Build ACP"]
  D --> E3["Worktree T3<br/>Grok Bot (Cloud RBAC)"]
  E1 --> F["Quality Gates<br/>(Author != Judge · edges-verify · archtest)"]
  E2 --> F
  E3 --> F
  F --> G["Verified Merge<br/>& .tipiti Portability"]
```

---

## The 6 Stages of the Factory

### Stage 1 — Structured Demand (`Roadmap → CardTask`)
Work enters through an explicit, durable hierarchy:
- **Roadmap → Release → Roadmap Item → Epic → Sprint → Card → CardTask**.
- **Grooming and validation** refine vague ideas into atomic `CardTasks` with objective acceptance criteria before any worker touches code.
- **Conflict detection** (`sprint-conflict-detect`) ensures parallel tasks target disjoint files and bounded contexts.

### Stage 2 — Measured R&D with Parabok (Before Locking a Design)
For uncertain architectural or performance decisions, run a **Parabok** campaign (`samuraisatoshi/parabok`) instead of guessing in chat:
- Test competing hypotheses (`H1..Hn`) against real metrics.
- Select the winner from the **Pareto frontier**.
- Sync rejections, spend, and decisions back to Ukar (`ukar-cli plugin sync`) so no worker repeats a failed experiment.

### Stage 3 — Isolated Workbenches (`git worktree` + DDD + `≤ 540` LOC)
Every dispatched worker gets:
- Its own **branch and `git worktree`** — zero race conditions with neighboring workers.
- An immutable **`WorkerContractHeader`** — stay in scope, label evidence (`measured` / `inferred` / `guess`), never bypass gates.
- A codebase shaped by **DDD + Hexagonal Architecture + `≤ 540` LOC per file** (`internal/archtest`), so each bot loads minimal context and builds against clean domain ports with millisecond unit feedback.
- An auto-injected **`≤ 500`-token Ontology brief** (`ontology.brief`) carrying the business rules, invariants, decisions, drift status, and tests tied to the task ([Ontology-Memory-and-Drift.md](Ontology-Memory-and-Drift.md)).

### Stage 4 — Hybrid Multi-Runtime Fleet (`RuntimeRouter`)
Mix the right worker for each task behind one control plane:

| Runtime | Typical Worker | Auth / Isolation | Best For |
| --- | --- | --- | --- |
| `native` | Built-in subagent (default) | Zero extra daemon | Fast, scoped in-process tasks |
| `cli` / `opencode` | Headless **Ollama** or **Magnitude** | Zero API key + `LocalPoolSemaphore` (`UKAR_SWARM_MAX_LOCAL`, default `2`) | High-volume tasks without burning cloud API budgets or overloading local GPU |
| `acp` | **Grok Build** (`grok agent stdio`) or `agy acp --stdio` | Local signed-in session (ACP `stdio`) | Deep interactive-grade coding inside a local worktree |
| `remote` | **Grok Cloud / Grok Bots** via `/mcp/v1/stream` | Ephemeral `ukar_bot_*` bearer token scoped to 1 `(workspace, worker, cardtask)` | Scalable remote factory execution with atomic revocation |

### Stage 5 — Automated Quality Gates
Before any `CardTask` or `Card` moves to `done`, the server enforces:
- **Evidence labels:** Claims must distinguish `measured` output from `inferred` reasoning or `guess`.
- **Attack-the-Premise:** After **2 consecutive validation failures**, the card locks until the worker records a new `measured` premise.
- **`Author != Judge`:** Cross-vendor antagonist review validates diffs from an independent model or provider.
- **Mechanical checks:** `internal/archtest` (`≤ 540` LOC, bounded-context isolation) plus SHA-256 **formal drift checks** against `spec/*.spock`.

### Stage 6 — Observability and Portable Hand-Off
- **Live Console (`ukar-web`):** Track boards, active workers, provider configs (`Workers & Factories` at `/providers`), and token spend per card, sprint, epic, and roadmap item.
- **Cross-Machine Portability ([Workspace-Portability.md](Workspace-Portability.md)):** Export any workspace (and its vault) into a compressed `.tipiti` archive using [Tipiti](https://github.com/samuraisatoshi/tipiti) *(companion domain-aware archive and zero-extract NFSv3 tool by the same author, optional)* and import it **zero-extract over loopback NFSv3** on a bot host — no unpacked database dump required.

---

## End-to-End Walkthrough (5 Steps)

1. **Plan and groom the card:**
   ```text
   kanban_card-create title="Add webhook signature check" work_type="security"
   cardtask_decompose card_id="CD-101"
   ```
2. **Check conflict-free tasks and prepare workers:**
   ```text
   kanban_sprint-conflict-detect sprint_id="SP-12"
   ```
3. **Issue a scoped token for a remote Grok Bot (optional):**
   ```bash
   curl -X POST http://127.0.0.1:6583/tools/swarm.bot-token-issue \
     -H "Authorization: Bearer $UKAR_API_TOKEN" \
     -H "Content-Type: application/json" \
     -d '{"workspace_id":"my-app","worker_id":"bot-1","card_task_id":"CT-1"}'
   ```
4. **Launch isolated parallel workers:**
   ```json
   { "workerId": "w1", "branch": "feat/CT-1", "runId": "run-1", "runtime": "acp", "pool": "local" }
   ```
   ```json
   { "workerId": "bot-1", "branch": "feat/CT-2", "runId": "run-1", "runtime": "remote", "pool": "cloud" }
   ```
5. **Gate, integrate, and inspect cost:**
   - Monitor live via `swarm_run-status` or `ukar-web` (`/providers`).
   - Run `cardtask_validate`, `Author != Judge` review, and `cardtask_integrate`.
   - Review token rollup with `token_sprint-report`.

---

## Org-Chart Topology and Planned Evolution (`EP-ORG-CHART-LANDER-01`)

A mature autonomous software factory separates **Strategy and Specification** from **Delivery and Landing**, with human collaborators claiming work before acting.

Here is how that two-pillar org chart maps to Ukar today and to the planned **`v1.23.0`** release (**`EP-ORG-CHART-LANDER-01`**):

```mermaid
flowchart TD
  H["Human Collaborators (Approve design and claim an issue first)"]
  H --> R["Researcher Track (Strategy and specifications)"]
  H --> EM["Engineering Manager Track (Builds, reviews, and landings)"]

  R --> B["Backlog (Kanban FSM grooming to ready and claim-first gate)"]
  R --> RES["Research (Parabok hypothesis graphs and Pareto evals)"]
  R --> F["Formalizer (Domain Ontology TBox and Spock or TLA+ specs)"]

  EM --> EX["Executor (Isolated git worktrees via RuntimeRouter)"]
  EM --> PD["Perf Demon (Specialist worker for measured performance targets)"]
  EM --> L["Lander (Planned v1.23.0: only writer to main)"]

  L --> MAIN["main branch"]
```

| Role | Track | Responsibility | Ukar Mapping |
| --- | --- | --- | --- |
| **Backlog** | Strategy (`Researcher`) | Triage issues and gate claims before edits begin | Available now: Kanban FSM (`grooming → ready`) and `doing` card gate; claim-first enforcement expands in `v1.23.0` |
| **Research** | Strategy (`Researcher`) | Run empirical evaluations and reject weak hypotheses | Available now: **Parabok** hypothesis graphs, Pareto frontier, and `measured` evidence labels |
| **Formalizer** | Strategy (`Researcher`) | Turn intent into explicit, verifiable contracts | Available now: **Domain Ontology** (`TBox`) and mandatory `spec/*.spock` / TLA+ models |
| **Executor** | Delivery (`Engineering Manager`) | Implement scoped tasks outside performance specialization | Available now: isolated `git worktree` workers across `native`, `cli`, `acp`, and `remote` runtimes |
| **Perf Demon** | Delivery (`Engineering Manager`) | Optimize latency, throughput, and resource budgets | Scoped specialist worker profile backed by measured benchmarks (`v1.23.0` formal role taxonomy) |
| **Lander** | Delivery (`Engineering Manager`) | **Only writer to `main`**; serialize integration safely | Planned in **`EP-ORG-CHART-LANDER-01` (`v1.23.0`)**: single-writer serialized gate combining `cardtask_integrate`, `Author != Judge`, `edges-verify`, and formal drift checks |

By restricting `main` writes exclusively to a serialized **Lander** gate, parallel Grok Bots, local models, and human collaborators can work at full speed without race conditions or broken landings.

---

## Collective Episodic Memory for Swarms (Optional MANS Sidecar)

When `UKAR_EPISODIC_MEMORY_PLUGIN=mans` is enabled, parallel workers share durable lessons without inflating static system prompts:

1. **Recall & Precheck:** Orchestrators and workers call `context_pack` (`include_precheck: true`, optional explicit `consult[]` up to 4 peer workspaces) or `episodic_precheck` before editing a subsystem.
2. **Quarantine Discipline:** Unverified worker completions (`swarm_complete`) stage as `QUARANTINED`. Only measured validations (`cardtask_validate`, `Author != Judge` `PASS`, `card -> done`) promote to `OBSERVED_FACT` and resolve active antigens.
3. **Canonical Topics:** Events use reusable low-entropy subsystem slugs instead of raw `CD-*` / `KB-*` IDs, preserving risk priors and staying within MANS ontology caps.
4. **KV-Cache Hygiene:** Dynamic memory travels strictly inside tool responses and initial task briefs — never inside the immutable `WorkerContractHeader`.

See [oracle-guides/mans-episodic-memory.md](oracle-guides/mans-episodic-memory.md) for setup and runtime details.

---

## Related Guides

- [Ontology-Memory-and-Drift.md](Ontology-Memory-and-Drift.md) — closed-loop Domain Ontology, auto-injected `≤ 500`-token briefs, and SHA-256 drift checks
- [Comparison-pstack.md](Comparison-pstack.md) — how Ukar's factory compares with prompt-layer skill packs
- [A2A.md](A2A.md) — agent-to-agent identity, trust, and compact `UAP/1` messaging (`-67.5%` tokens)
- [Remote-Tailscale-MCP.md](Remote-Tailscale-MCP.md) — exposing `/mcp/v1/stream` safely to remote bots
- [Workspace-Portability.md](Workspace-Portability.md) — moving workspaces to bot machines with Tipiti + NFSv3
- [oracle-guides/mans-episodic-memory.md](oracle-guides/mans-episodic-memory.md) — optional MANS episodic memory sidecar and conscious swarm protocol
- [oracle-guides/swarm-multi-runtime.md](oracle-guides/swarm-multi-runtime.md) — exact API reference for `swarm.start` and gateway endpoints
