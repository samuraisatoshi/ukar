# devops-governance

---
description: DevOps governance — kanban lifecycle, sprint ops, grooming gates, ADO sync authority
---

## Kanban FSM

Pipeline: `backlog→grooming→ready→doing→review→tested→done`. Nunca pule etapas.

**Oracle:** `kanban_next-step card_id="CD-XXX"` — determina a próxima ação prescritiva.

Guardrails:
- Nunca alterar código sem card em `doing`
- Nunca commit em `main` ou push sem aprovação explícita do usuário
- `kanban_card-criteria-meet id="CD-XXX" index=N` para cada AC antes de fechar
- `kanban_card-move` segue FSM — nunca pule direto de doing→done

Lifecycle rápido:
```
kanban_card-move id="CD-XXX" to="doing"        # avançar
kanban_card-criteria-meet id="CD-XXX" index=N  # marcar AC
kanban_card-move id="CD-XXX" to="done"         # fechar (todos ACs met)
```

## Sprint

```
kanban_sprint-create name="SP-XXX"             # criar sprint
kanban_sprint-activate sprint_id="SP-XXX"      # ativar (só 1 ativo por vez)
kanban_sprint-backlog sprint_id="SP-XXX"       # ver backlog do sprint
kanban_sprint-metrics sprint_id="SP-XXX"       # métricas de progresso
kanban_sprint-close sprint_id="SP-XXX"         # fechar sprint
```

Regra: 1 sprint ativo. Cards em `doing` devem estar no sprint ativo.

## Grooming

**Fast-track:** `kanban_fast-track title="..."` — cria card + scope doc + AC via Ollama.

**Manual:**
```
kanban_card-create → kanban_card-scope-doc → kanban_card-criteria-add (mín 3 ACs)
→ cardtask_decompose card_id="CD-XXX"
→ kanban_grooming-validate card_id="CD-XXX"
→ kanban_card-move id="CD-XXX" to="ready"
→ kanban_card-assign id="CD-XXX" agent="claude"
→ kanban_card-assign-sprint sprint_id="SP-XXX" card_id="CD-XXX"
→ kanban_card-move id="CD-XXX" to="doing"
```

Gates: `kanban_gate-pass`/`kanban_gate-skip` (skip requer justificativa explícita).
Cardtasks: `cardtask_move id="CD-XXX-T01" to="doing|validated|integrated"`.

## ADO Sync

```
azure-board-setup                              # configurar board Azure DevOps
azure-board-column-list                        # colunas disponíveis
azure-pr-create title="..." source=feature     # abrir PR feature→dev
azure-pr-approve pr_id=N                       # aprovar PR
azure-pr-merge pr_id=N                         # merge (nunca para main sem aprovação)
azure-pipeline-status pipeline_id=N            # checar CI/CD
azure-comment-add work_item_id=N body="..."    # comentar work item ADO
```

Regra PRs: feature→dev ou dev→staging. Nunca direto para main.

## Tools MCP

- `ukar-kanban`: `kanban_next-step`, `kanban_card-*`, `kanban_sprint-*`, `kanban_gate-*`, `cardtask_*`
- `ukar-infra`: `azure-board-*`, `azure-pr-*`, `azure-pipeline-*`, `azure-comment-*`
- Oracle query: `rag_oracle-search query="kanban" domain="tools"`

