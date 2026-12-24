---
description: Adiciona ou atualiza uma seção em um Oracle guide com lint gate, template automático e reindex
---
# oracle-artifact-add


Adiciona ou atualiza uma seção em um Oracle guide com lint gate, template automático e reindex.

## Input

: tool name, concept ou domínio que será documentado (ex: `workspace_cloud-project_add`, `iac config error`, `cardtask FSM`)

## Fluxo obrigatório

### 1. Resolver o guide file

Identificar o arquivo correto em `docs/oracle-guides/` pela categoria do artefato:
- Workspace/context → `workspace.md`
- Kanban, cards, sprints, cardtasks → `cardtask.md` ou guide de kanban
- IaC, deploy, infra → guide correspondente
- Erros e HTTP codes → `errors-reference.md`

**Se o arquivo não existir**: chamar `oracle.scaffold` com o `name` e `domain` correto antes de continuar.
Domains válidos: `tools`, `governance`, `workflows`, `patterns`, `errors`.

```
oracle.scaffold name="<slug>" domain="<domain>" description="<title>"
```

### 2. Ler o guide file

Ler via `mcp__ukar-code__file_read path="docs/oracle-guides/<file>.md"` para:
- Confirmar o domain no frontmatter
- Verificar se a seção já existe (evitar duplicação)
- Entender o padrão das seções existentes

### 3. LINT GATE PRÉ-WRITE — validações obrigatórias

Antes de escrever, verificar TODOS os critérios abaixo. Se qualquer um falhar, **BLOQUEIO IMEDIATO**:

**Slug (heading)**:
- Deve bater em `^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$`
- Proibido: maiúsculas, underscores, espaços, caracteres especiais
- Para domain=tools, verificar que slug não é um dos 4 sufixos canônicos (-parameters, -example, -errors, -antipatterns) sem o nome da tool como prefixo

**Conteúdo da seção** (estilo híbrido, CD-1235):
- Proibido em TODAS as seções: bullets (`- `, `* `), labels ALL CAPS com dois-pontos (`PARÂMETROS:`, `EXEMPLO:`, `RETORNO:`), múltiplos parágrafos separados por linha em branco.
- Blocos de código (` ``` `): PERMITIDO **apenas** em seções `-example` (código é mais barato em tokens e mais preciso p/ o LLM consumidor, e -example não é top-match de retrieval). PROIBIDO nas demais (overview, `-parameters`, `-errors`, `-antipatterns`) — essas são prosa densa.
- Tamanho alvo (seções de prosa): **3 a 6 linhas** (contar linhas não vazias no body). `-example` (código) não tem esse limite.
  - < 3 linhas: WARNING — seção muito curta, pode não ter contexto suficiente
  - > 6 linhas: WARNING — seção de prosa muito longa, considerar dividir em sub-seções canônicas

**Se lint gate falha**: reportar exatamente qual critério falhou e o texto problemático. Não escrever nada.

### 4. Template por domain

Baseado no `domain:` lido do frontmatter do guide:

- **tools**: cada tool precisa das 5 seções canônicas. Se adicionando overview (`## tool-name`), verificar se `-parameters`, `-example`, `-errors`, `-antipatterns` existem; se não, sugerir criá-las em seguida.
- **governance**: seções de regra + rationale + examples
- **workflows**: seções de step-by-step + examples
- **patterns**: seções de implementation + tradeoffs
- **errors**: seções de resolution + prevention

O conteúdo da seção deve ser adaptado ao template do domain: prosa única densa com parâmetros inline para tools; prosa explicativa para governance/workflows/patterns/errors.

### 5. Escrever a seção

Adicionar ao arquivo via `mcp__ukar-code__file_edit-lines` (append após última linha) — **nunca sobrescrever seções existentes**.

Formato:
```
## <slug>

<parágrafo único denso em PT-BR com parâmetros inline, retorno esperado, exemplo de chamada e erros comuns>
```

### 6. LINT GATE PÓS-WRITE

Chamar `oracle.audit` no diretório dos guides para confirmar 0 violations:
```
oracle.audit
```
Se violations encontradas: identificar o problema, desfazer ou corrigir antes de prosseguir.

### 7. Reindexar

Chamar `rag_oracle-index` com o documento atualizado. É indexação **incremental por-guide** (não global): o handler usa a OracleChunker, que quebra o `.md` em chunks canônicos por seção `## ` e extrai metadados (search_phrases/tags/related_tools/chunk_type) do frontmatter. **Use o doc_id canônico `oracle-guide-<slug>`** — o MESMO esquema do `oracle.reindex` full (`internal/app/oracle/reindex_service.go`, `"oracle-guide-"+basename`). Passar `id` sem o prefixo cria uma cópia DUPLICADA divergente no índice (o upsert é por chunk-id, não deleta o outro doc_id):
```
rag_oracle-index documents=[{id: "oracle-guide-<slug>", source: "docs/oracle-guides/<file>.md", text: "<full file content>"}]
```

### 8. Output estruturado

Reportar ao usuário:
```
{
  file: "docs/oracle-guides/<file>.md",
  section: "## <slug>",
  lint_result: "passed" | "blocked: <motivo>",
  audit_violations: 0,
  indexed: true | false,
  warnings: ["<warning se chunk fora de 3-6 linhas>"]
}
```

## Exemplo de seção bem formada (domain=tools)

```
## workspace-cloud-project-add

workspace_cloud-project_add associa um project ID de cloud a um workspace Ukar e requer workspaceId (string, obrigatório), projectId (string, obrigatório), provider (string: gcp | aws | azure, obrigatório) e env (string, obrigatório); isDefault (bool, opcional) marca como projeto padrão para o env. Retorna o workspace atualizado. Exemplo: workspace_cloud-project_add workspaceId="acme-api" projectId="acme-api-prod" provider="gcp" env="prod" isDefault=true. Para desvincular: workspace_cloud-project_remove com workspaceId, projectId e env.
```

## Checklist de validação

Antes de reportar sucesso, confirmar:
- [ ] Slug bate no regex (sem maiúsculas, underscores, espaços)
- [ ] Conteúdo é parágrafo único sem bullets ou labels
- [ ] Chunk tem 3–6 linhas de prosa
- [ ] `oracle.audit` retornou 0 violations
- [ ] `rag_oracle-index` foi chamado com `id="oracle-guide-<slug>"` (doc_id canônico, sem duplicata)

