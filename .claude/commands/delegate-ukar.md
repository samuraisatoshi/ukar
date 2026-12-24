---
description: Executa o Delegated Execution Protocol do Ukar (pipeline roadmap→epic→card→card-task→sprint)
---
Execute o **Delegated Execution Protocol** do Ukar: siga as prioridades já definidas do workspace ATUAL (resolvido pelo Ukar MCP via cwd) pelo pipeline `roadmap → epic → card → card-task → sprint`, delegando cada card-task a um teammate dedicado.


Este comando é auto-contido e sincronizado pelo `bootstrap` do Ukar a partir de `.ukar/commands/global/` do repo ukar-core (fonte canônica — edite lá, nunca aqui). Se a sessão estiver DENTRO de um workspace Ukar com `.ukar/commands/delegated-execution.md`, leia-o (path relativo, `mcp__ukar-code__file_read`) para detalhes estendidos; caso contrário o protocolo abaixo é suficiente.

## Protocolo operacional

1. **Governança**: `kanban_next-step` antes de QUALQUER ação de lifecycle; G-1 (1 epic in_progress); card `doing` exige groomed (≥2 criteria + scope doc OU description ≥280 chars) + sprint + agent + ≥1 cardtask; sprint: **assign cards ANTES de activate** (ativo = frozen); cardtask atômica (1 entrega; unit_name sem " + ", ",", ";"; máx 6 ACs).
2. **Quality gate do orquestrador**: output de modelo menor (fast-track/auto-groom/decompose auto-derivado) é PROPOSTA — você (modelo top-tier) revisa criteria/escopo/decomposição antes de `ready`/dispatch. Gates determinísticos validam estrutura, não qualidade semântica.
3. **Delegação**: cada card-task em doing → **1 teammate via Agent tool, `model: "sonnet"`**, com persona e skills definidos por você para aquela entrega. No prompt do teammate, mandato de tools Ukar:
   - Busca de codebase: `mcp__ukar-code__domainmap_rag-search`, `domainmap_query`, `domainmap_where-is`, `lsp_workspace-symbols` (nunca Grep/Glob/find nativos).
   - Filesystem: `mcp__ukar-code__file_read`, `file_read-section`, `file_edit-lines`, `file_edit-symbol`, `file_create`, `file_search` (nunca Read/Edit/Write nativos). Vault .md: `vault_*`. Tool desconhecida: `rag_oracle-search`.
   - Teammate NUNCA usa git, NUNCA toca `scripts/hooks/`; ≤550 LOC/arquivo; SOLID+DDD; relatório final com arquivos+LOC, design e resultados REAIS de testes.
4. **Verificação**: reproduza build/vet/testes de cada claim ANTES de `cardtask_validate`; inspecione o diff; commit por card é seu, nunca do teammate. Paralelismo só em paths disjuntos.
5. **Propose-then-apply**: qualquer tool que altere/delete docs de vault roda em modo proposta; apply exige aprovação explícita do usuário.

`$ARGUMENTS` (opcional): epic ou card alvo (ex.: `EP-XXX` ou `CD-XXX`). Vazio = prioridades atuais do board (`kanban_board-view` + `roadmap_view`).

Comece agora: liste o estado (epic in_progress, cards em doing, cardtasks pendentes) e prossiga com a próxima ação do pipeline sem pedir confirmação para passos reversíveis.
