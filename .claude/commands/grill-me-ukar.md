---
description: Entrevista estruturada (grill-me) pra refinar uma ideia/card/decisão vaga até um decision log defensável
---
Conduza uma entrevista estruturada sobre `$ARGUMENTS` (a ideia/card/decisão a refinar) até chegar a um decision log que o usuário consiga defender ponto a ponto. Se `$ARGUMENTS` estiver vazio, pergunte o que o usuário quer grillar antes de começar.

Este comando é auto-contido e sincronizado pelo `bootstrap` do Ukar a partir de `.ukar/commands/global/` do repo ukar-core (fonte canônica — edite lá, nunca aqui; CD-GRILL-ME-UKAR-GLOBAL-INSTALL). Se a sessão estiver DENTRO de um workspace Ukar com `.ukar/commands/grill-me.md`, leia-o (path relativo, `mcp__ukar-code__file_read`) para o protocolo completo; caso contrário o resumo abaixo é suficiente.


## Resumo do protocolo

- **Mecânica**: rodadas de fronteira (todas as perguntas já perguntáveis por rodada, não uma de cada vez), nunca pergunta-a-pergunta.
- **7 categorias obrigatórias**: estados de UI, tratamento de erro/edge case, tokens/design system, acessibilidade, modelo de dados, NFRs, dependências entre decisões. Sem resposta explícita → `PENDENTE` no decision log; nunca invente.
- **Pergunta ungrillable** (subjetiva sem critério objetivo, ou 2 respostas hesitantes/contraditórias): pare de insistir, marque `REQUER PROTÓTIPO`.
- **Guarda de escopo**: ~200 perguntas no total → pare e recomende quebrar o card/epic.
- **Variante grill-with-docs**: se a ideia toca código existente, rode `domainmap_query`/`domainmap_rag-search`/`vault_search` ANTES da 1ª rodada e declare achados em vez de perguntar o que já se sabe.
- **Entrevista pura em texto de conversa** — NÃO usa `qa_ask`/`qa_answer`/`qa_decide` nem nenhuma outra tool MCP durante a entrevista em si. Não escreve scope_doc/AC do card nem nenhum arquivo durante a sessão.
- **Output final**: decision log em texto livre (`CATEGORIA: decisão — justificativa` + seção de contexto de código consultado + `PENDENTE:`), entregue ao usuário — ele decide o que fazer com ele (ex.: colar em `kanban_auto-groom elicited_decisions`).

Comece agora: se `.ukar/commands/grill-me.md` existir e for lido, siga-o integralmente (ele tem os exemplos completos de cada seção); senão, siga o resumo acima.
