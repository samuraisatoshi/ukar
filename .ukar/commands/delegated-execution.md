# Delegated Execution Protocol (host-neutral)

Diretiva operacional padrão: executar as prioridades já definidas do workspace seguindo o pipeline completo de governança, com implementação 100% delegada a teammates.

## Pipeline

`roadmap → epic → card → card-task → sprint`

1. **Roadmap/Epic**: identificar o epic prioritário (roadmap_view / kanban_epic-list). Respeitar G-1 (1 epic in_progress).
2. **Card**: groomed antes de doing (kanban_next-step SEMPRE antes de qualquer ação de lifecycle). Gate groomed: ≥2 criteria + (scope doc OU description ≥280 chars).
3. **Card-task**: decompor o card em cardtasks atômicas (1 entrega por task; unit_name sem " + ", ",", ";"; máx 6 ACs). FSM: draft→ready→doing→validated→integrated.
4. **Sprint**: criar com goal de valor; **assign cards ANTES de activate** (sprint ativo = frozen).

## Delegação (regra central)

Cada card-task em `doing` é delegada a **1 teammate dedicado** (modelo Sonnet). O orquestrador define, por card-task:

- **Persona**: papel específico da entrega (ex.: "Go backend engineer especialista em pgvector", "technical writer de guias oracle").
- **Skills/contexto**: arquivos-âncora, decisões de design já tomadas, guias oracle relevantes.
- **Mandato de tools (obrigatório no prompt do teammate)**:
  - Busca de codebase: `domainmap_query`, `domainmap_where-is`, `domainmap_rag-search`, `lsp_workspace-symbols` — NUNCA grep/find/Glob nativos.
  - Filesystem: `file_read`, `file_read-section`, `file_edit-lines`, `file_edit-symbol`, `file_create`, `file_search` (Ukar) — NUNCA Read/Edit/Write/Bash-cat nativos.
  - Docs .md do vault: `vault_*` tools.
  - Tool Ukar desconhecida: `rag_oracle-search` antes de tentar às cegas.

## Limites do teammate (inegociáveis)

- NUNCA git (add/commit/push) — commit é do orquestrador.
- NUNCA tocar `scripts/hooks/` nem config de guardrails.
- SOLID + DDD; ≤550 LOC/arquivo.
- Relatório final: arquivos criados/editados + LOC, decisões de design, comandos de teste executados com resultados REAIS (go test -race -count=1 / tsc / vitest).

## Deveres do orquestrador

- **Verificar claims antes de validar**: reproduzir build/vet/testes localmente; inspecionar o diff. Claim sem reprodução não valida cardtask.
- `cardtask_validate` com evidência; critérios do card marcados via `kanban_card-criteria-meet` conforme cumpridos.
- Commit por card (mensagem com card ID; nunca commitar segredos, ollama.cloud é gitignored).
- Restart do ukar-core, reindex e verificações e2e são do orquestrador, nunca do teammate.
- Paralelismo: teammates só em paths disjuntos; ao final da wave, fechar card → sprint auto-fecha quando o último card vira done.

## Quality gate do orquestrador (revisão obrigatória de grooming)

Todo grooming e todo design de escopo passam pelo **orquestrador (modelo top-tier da sessão)** antes de virar trabalho executável. Modelos menores (Ollama local/cloud, fast-track, auto-groom) produzem apenas **propostas**:

- `kanban_fast-track` / `kanban_auto-groom`: o scope+ACs gerados são rascunho. O orquestrador revisa e corrige criteria (testáveis? completos? sem sobreposição?), escopo (limites explícitos? dependências reais?) e prioridade ANTES de mover o card para `ready`. Card gerado por modelo local NUNCA vai direto para `ready`/`doing` sem essa revisão.
- `cardtask_decompose` (auto-derivação por AC): as cardtasks derivadas são rascunho; o orquestrador reescreve os contratos (unit, ACs, allowed_tools, direções técnicas) antes do dispatch. O design da decomposição é sempre do orquestrador, nunca delegado a modelo menor nem ao teammate.
- Gates determinísticos (IsGroomed, atomicidade, sdd-tla) validam ESTRUTURA, não qualidade semântica — não substituem esta revisão.
- Tools propose-then-apply (vault dedup/compress): proposta de modelo local só é aplicada após revisão do orquestrador (ou do usuário, quando destrutiva).

Racional: economia de tokens vale para geração e triage; aprovação de design e escopo é sempre do modelo mais capaz da sessão.

## Checklist: card que cria job assíncrono

Aprendizado de 2026-08-15/16 (3 gaps da mesma família num único dia: reindex false-fail, dedup sem cancel, reindex sem status no MCP). Todo card que introduz um job assíncrono só está groomed se os ACs cobrirem o **contrato de observabilidade completo**:

- **-status por job_id** consultável (e exposto no MCP TS, não só no HTTP do core).
- **cancel** de primeira classe via context (restart do core nunca é o mecanismo de parada).
- **Progresso parcial preservado** em cancel/falha; semântica de status distingue done/failed/cancelled da verdade dos DADOS (falha de wrapper ≠ falha do trabalho).
- **Throttle** quando o job consome recurso compartilhado (Ollama local: concorrência default baixa + configurável por request).
- **Verificação por conteúdo documentada** (como um agent confirma o efeito sem confiar no status do job).

## Checklist: card que expõe tool MCP nova

Política do EP-106 Wave 0 (2026-08-16): **tool MCP nova só fecha card com guide oracle** — a description do schema TS não substitui o guide (agents descobrem workflows pelo rag_oracle-search, não lendo schemas). O card que cria a tool inclui AC de guide no formato canônico (ou uma cardtask dedicada), indexado com evidência de recuperação por query natural. Tempo-para-guide de feature nova = 0 é KPI do oracle. Exceção única: tool interna não destinada a agents (justificar no card).
