# Closed-Loop Domain Ontology — Memory, Intent, and Drift Detection

AI agents often lose track of **why** code exists. Even when a developer asks them to search files first, a new session can still duplicate an existing capability, repeat a rejected approach, or silently break an old business rule.

Ukar solves this with two complementary graphs:

- **DomainMap** answers **"what exists in code"** (modules, functions, types, call edges, dependencies).
- **Domain Ontology** answers **"why this code exists, which rule it protects, and what must never break"**.

Together, they turn architectural memory into a live, server-enforced loop that runs automatically across **every** workspace (`ADR-018` in [Decisions.md](Decisions.md)).

---

## What Lives in the Ontology Graph

Every node and edge is validated against `internal/ontology/domain-tbox.yaml` and stays strictly isolated inside its workspace.

**7 node kinds:**
`objective` → `problem` → `capability` → `business_rule` → `invariant` → `decision` (ADR) → `constraint`

**Verified edges (with SHA-256 `TargetHash`):**
- `realized_by` — links intent or capability to real code entities
- `enforced_by` — links a business rule or invariant to the guard enforcing it
- `verified_by` — links a rule, invariant, or decision to tests, vault docs, or formal Spock specs

---

## Where the Ontology Runs Automatically (Zero Opt-In)

```mermaid
flowchart LR
  A["1. Onboarding & Quarantine<br/>(bootstrap · mine · promote)"] --> B["2. Start / Resume<br/>(ontology.brief ≤ 500 tok)"]
  B --> C["3. Grooming<br/>(ResolveBusinessImpact)"]
  C --> D["4. Diff-Scoped Review<br/>(CheckSemanticConformance)"]
  D --> E["5. SHA-256 Drift Check<br/>(edges-verify · drift-list)"]
  E -.->|"drifted blocks close"| D
  E -.->|"feeds next session"| B
```

1. **Onboarding & Quarantine (`ontology.bootstrap`, `ontology.mine`, `ontology.quarantine-promote`)**
   Deterministic bootstrap extracts epics, cards, KB entries, ADRs, formal specs, and DomainMap modules with TBox edges.
   LLM-mined proposals stay isolated in **quarantine (`proposed`)** until curated, preventing hallucinated rules from polluting the live graph.
   Re-running bootstrap preserves curated statuses, owners, and verified `TargetHash` values.

2. **Session Start & Resume (`kanban.next-step`, `context.compact-resume`, `ontology.brief`)**
   Whenever an agent starts a card or resumes after context compaction, Ukar automatically injects a compact **`≤ 500`-token ontology brief** containing the rules, invariants, decisions, constraints, drift status, and tests linked to that module or card.

3. **Grooming (`grooming → ready`, `cardtask_decompose`)**
   Ukar runs `ResolveBusinessImpact` automatically without requiring manual `[RULE:...]` tags, attaching critical rules and `risk_tier` before any worker begins coding.

4. **Diff-Scoped Review (`doing → review`)**
   At review time, Ukar runs `ResolveBusinessImpact` and `CheckSemanticConformance` against the **real `git diff`** and enriches the cross-vendor reviewer (`EnrichAntagonistRequest`).
   The `Author != Judge` reviewer evaluates not only code style, but whether the diff violates a recorded rule, invariant, or decision.

5. **SHA-256 Drift Detection (`ontology.edges-verify`, `ontology.drift-list`, `review → tested`)**
   Ukar hashes `code_entity` targets (from `dm_entities`), formal Spock specs, and workspace-confined vault docs.
   When code changes invalidate a verified target hash, the edge flips to **`drifted`**, blocking silent closeout until independently resolved (`Author != Judge` — agents cannot self-waive reserved governance metadata).

---

## How Ontology Stops Agent and Grok Bot Amnesia

- **Stops reinventing existing capabilities:** `ontology.query`, `ontology.lineage`, and the auto-injected `ontology.brief` surface what already exists in under 500 tokens before a bot builds a duplicate service.
- **Stops repeating rejected approaches:** Past `decision` (ADR) nodes, `constraint` nodes, `context.failed-attempt-record` entries, and rejected **Parabok** hypotheses stay linked to affected modules and resurface whenever another bot works there.
- **Stops silent erosion over time:** Because edges carry SHA-256 target hashes, documentation cannot quietly go stale — the backend detects drift mechanically when code diverges.

---

## Everyday Tools

```text
# Compact <= 500-token brief for a file, symbol, module, or card
ontology_brief workspace_id="my-app" target="internal/infra/tipiti/mount.go"

# Search rules, invariants, decisions, or capabilities
ontology_query workspace_id="my-app" kind="invariant"

# Trace upstream intent and downstream code/tests
ontology_lineage workspace_id="my-app" id="CAP-TYPED-PLAYBOOKS"

# Verify SHA-256 hashes of ontology edges against live code, specs, and docs
ontology_edges-verify workspace_id="my-app" dry_run=true

# Inspect drifted edges that need attention
ontology_drift-list workspace_id="my-app"
```

---

## Related Guides

- [Software-Factory-Swarm.md](Software-Factory-Swarm.md) — how Ontology powers multi-runtime bot swarms
- [Comparison-pstack.md](Comparison-pstack.md) — closed-loop Ontology vs. static Markdown docs
- [Decisions.md](Decisions.md) — `ADR-018` model checking results (`spec/ontology_workflow_enforcement.spock`)
- [oracle-guides/ontology.md](oracle-guides/ontology.md) — full tool reference for all ontology endpoints
