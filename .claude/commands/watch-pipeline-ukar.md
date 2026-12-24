Monitorar um pipeline ADO até completion e propor fix card em caso de falha.

Uso: `/watch-pipeline <pipeline_id> [run_id=<id>] [timeout_min=30]`

## Workflow

### Passo 1 — Resolver run_id

Se `run_id` fornecido: usar diretamente.
Se não: buscar run mais recente via `mcp__ukar-infra__azure-pipeline-history project_id=IA pipeline_id=<pipeline_id>` e pegar o primeiro (mais recente).

### Passo 2 — Monitorar até completion

Loop de polling com `mcp__ukar-infra__azure-pipeline-status project_id=IA pipeline_id=<pipeline_id> run_id=<run_id>`:

- Checar a cada ~30s usando ScheduleWakeup(delaySeconds=30)
- Continuar enquanto `state == "inProgress"` ou `state == "notStarted"`
- Timeout: parar após `timeout_min` minutos (default 30)
- A cada poll: exibir duração decorrida

### Passo 3 — Resultado

**Se `result == "succeeded"`:**
```
✅ Pipeline #<run_id> concluído com sucesso em <X> min.
Artifacts disponíveis em: <url>
```

**Se `result == "failed"`:**
```
❌ Pipeline #<run_id> FALHOU após <X> min.
```
Tentar obter detalhes via `mcp__ukar-infra__deploy_log-list project_id=IA run_id=<run_id> workspace_id=UKAR`.

Exibir os primeiros 20 erros encontrados.

### Passo 4 — Propor fix card (apenas em falha)

Apresentar ao usuário:

```
Criar fix card automaticamente?
Título sugerido: fix(ci): ukar-core-ci run #<run_id> — <erro resumido>
Description: [log truncado]
```

Se aprovado: chamar `mcp__ukar-kanban__kanban_card-create` com o título e description sugeridos.

### Passo 5 — Relatório final

| Campo | Valor |
|---|---|
| Pipeline | `ukar-core-ci` (#<pipeline_id>) |
| Run | #<run_id> |
| Status | ✅ succeeded / ❌ failed |
| Duração | X min |
| Fix card | CD-XXX (se criado) / — |

## Notas

- Usar sempre `project_id=IA` para o Ukar
- Pipeline IDs conhecidos: `10` (ukar-core-ci), `11` (ukar-core-release)
- Se `deploy_log-list` retorna 0 itens: informar que logs ADO não são acessíveis via MCP e fornecer o link direto da run
- Parar o loop graciosamente se o usuário interromper
