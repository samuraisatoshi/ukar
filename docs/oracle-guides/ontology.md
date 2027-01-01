title: "ontology — Closed-loop domain ontology nodes, edges, lineage, drift, and bootstrap"
namespace: oracle
domain: tools
tags: [ontology, tbox, lineage, drift, quarantine, bootstrap, graphrag, manage]
related_tools: [ontology.node-upsert, ontology.edge-link, ontology.lineage, ontology.query, ontology.summary, ontology.drift-list, ontology.bootstrap, ontology.quarantine-promote, ontology.mine, ontology.brief, ontology.manage]
search_phrases:
  - "How do I register business objectives rules or invariants in Ukar ontology"
  - "ontology.node-upsert edge-link lineage query summary"
  - "Check ontology drift list bootstrap brownfield quarantine promote"
  - "ontology.manage consolidated core lean tool"

## ontology
### overview
The **ontology** tool cluster models domain intent in each workspace. Supported kinds are `objective`, `problem`, `capability`, `business_rule`, `invariant`, `decision`, and `constraint`. The server validates every node and edge against `internal/ontology/domain-tbox.yaml`. All nodes and edges stay inside their workspace.

### tools
- **ontology.node-upsert**: Create or update a node (`workspace_id`, `id`, `kind`, `title`). Optional fields are `description`, `status`, `criticality`, `owner`, and `metadata`.
- **ontology.edge-link**: Create or update a TBox-validated edge between an ontology node and a code entity, card, task, vault doc, or formal spec. Reusing an existing `id` updates the link endpoints in place and returns `409` if the target tuple collides with another edge.
- **ontology.edge-unlink**: Delete an ontology edge by `workspace_id` and `id`. Returns `404` if the edge does not exist.
- **ontology.query**: Filter nodes by `kind`, `status`, or text in `workspace_id`.
- **ontology.lineage**: Walk upstream and downstream links from a node or entity.
- **ontology.summary**: Return counts for node kind, lifecycle status, and drifted edges.
- **ontology.drift-list**: List edges with `drifted` status. This includes formal verification drift edges from `formal-spec.verify-drift`.
- **ontology.bootstrap**: Run deterministic brownfield bootstrap to extract epics, cards, KB entries, ADRs, formal specs, and DomainMap modules/security roles with TBox edges.
- **ontology.quarantine-promote**: List, promote, or reject quarantine node proposals (`action`: `list`, `promote`, or `reject`).
- **ontology.mine**: Run quarantined local LLM semantic mining over unmapped DomainMap modules. Rejects citations outside the listed `file:line` set.
- **ontology.brief**: Return a compact `<= 500`-token brief of rules, invariants, constraints, decisions, drift, and tests for a symbol, module, file, or card.
- **ontology.manage**: Run ontology actions through one consolidated `ukar-core-lean` dispatcher.

`kanban.next-step` and `context.compact-resume` inject compact ontology briefs automatically when matching nodes exist.

## ontology-parameters
- `workspace_id` (string, required): Target workspace identifier.
- `id`, `kind`, `title` (string, required for `node-upsert`): Ontology node identity.

## ontology-example
```json
{
  "workspace_id": "ukar-mcp-go",
  "id": "CAP-TYPED-PLAYBOOKS",
  "kind": "capability",
  "title": "Task-typed SDLC playbooks",
  "status": "implemented",
  "criticality": "critical"
}
```

## ontology-errors
- `400`: Invalid `kind`, missing `workspace_id`, or TBox constraint violation.
- `404`: The tool cannot find the node or edge.

## ontology-antipatterns
- Do not link edges with endpoint kinds outside `internal/ontology/domain-tbox.yaml`.
