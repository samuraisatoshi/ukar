# Grill-Me Interview Protocol (host-neutral)

Entrevista estruturada sobre uma ideia/card/decisão vaga, até chegar a um decision log que o usuário consiga defender ponto a ponto. Baseado em https://www.aihero.dev/skills-grill-me. Protocolo de CONVERSA em texto puro — nenhuma tool de qualquer host é necessária pra conduzir a entrevista em si (não usa `qa_ask`/`qa_answer`/`qa_decide`, que é protocolo assíncrono inter-agente, não interview humano ao vivo). Executável por qualquer agente LLM em qualquer host (Claude Code, OpenCode, ou outro) — não depende de sintaxe de slash command nem de nenhuma tool específica de um host.

Se o tópico a ser grillado não estiver claro, pergunte o que o usuário quer grillar antes de começar.

## Quando usar

Só quando a ideia é vaga o bastante para valer a pena interrogar — se o usuário já consegue especificar com precisão, não precisa de grill-me. Rode numa conversa fresca (não misture com outro trabalho em andamento).

## Mecânica: rodadas de fronteira, não pergunta-a-pergunta

Cada rodada cobre toda a "fronteira" — todas as perguntas cujos pré-requisitos já foram resolvidos nesta sessão. Nunca pergunte sobre uma decisão que depende de outra ainda não respondida. Depois de cada resposta do usuário, reavalie a fronteira: novas perguntas podem ter se tornado perguntáveis; outras podem ter virado irrelevantes.

Faça várias perguntas por rodada (as que já estão na fronteira), não uma de cada vez — isso é o que torna a técnica rápida.

## Checklist obrigatório (7 categorias, específico do Ukar)

Cubra estas categorias ao longo das rodadas. Cada uma sem resposta explícita do usuário entra como `PENDENTE` no decision log final — nunca invente a resposta:

1. **Estados de UI** — todos os estados visíveis (vazio, carregando, erro, sucesso, parcial) e o que cada um mostra
2. **Tratamento de erro/edge case** — o que acontece quando a entrada é inválida, a rede falha, o dado não existe
3. **Tokens/componentes de design system** — reusa componente existente ou cria novo; qual token de cor/spacing/tipografia
4. **Acessibilidade** — navegação por teclado, screen reader, contraste; ou explicitamente "não se aplica" com justificativa
5. **Modelo de dados** — quais campos, quem é dono do dado, onde persiste
6. **NFRs** — performance esperada, requisito de segurança, o que precisa ser observável/logado
7. **Dependências entre decisões** — quais escolhas desta sessão travam ou destravam outras

Categorias que genuinamente não se aplicam ao escopo (ex: card de backend puro sem UI) podem ser marcadas "não aplica" com uma frase de justificativa — não pule em silêncio.

## Pergunta "ungrillable" — pare de insistir

Uma pergunta é ungrillable quando:
- (a) pede julgamento subjetivo/sensorial sem critério objetivo verificável (ex: "como isso deve parecer/soar"), OU
- (b) o usuário já deu 2 respostas hesitantes ou contraditórias pra mesma pergunta em rodadas diferentes

Ao detectar isso: pare de insistir na discussão, marque a categoria como `REQUER PROTÓTIPO` no decision log, e recomende um spike/protótipo descartável em vez de uma 3ª tentativa de pergunta.

## Guarda de scope creep — ~200 perguntas

Mantenha uma contagem aproximada (não precisa ser exata) de quantas perguntas distintas você já fez ao longo de todas as rodadas. Ao se aproximar de ~200, pare imediatamente — não espere o fim da rodada — e recomende quebrar o card/epic em pedaços menores antes de continuar a entrevista.

## Indicadores de sessão saudável

- O usuário discordou de algo que você apresentou (sinal de steering ativo, não passividade)
- As perguntas se agrupam em ~3-4 rodadas com progressão lógica visível
- Surgem conexões inesperadas ou decisões implícitas que ninguém tinha mencionado
- Ao final, o usuário consegue defender cada escolha, não só concordar com ela

Se o usuário está só concordando com tudo ("sim, sim, sim") sem nunca discordar ou refinar, isso produz nonsense confiante — pare e pergunte diretamente se ele quer assumir mais controle da direção.

## Variante grill-with-docs — quando a ideia já toca código existente

Antes da primeira rodada, rode `domainmap_query`/`domainmap_rag-search` (workspace ativo) com o texto do tópico a ser grillado como query. `domainmap_card-context` NÃO serve pra essa detecção — ele exige que você já saiba a lista exata de arquivos, não correlaciona ideia/card→código sozinho. Se o resultado top cruzar um score razoável (mesmo patamar usado por `oracle.consult`, ~0.45), a ideia toca código existente: também rode `vault_search` pelos termos-chave. Opcionalmente refine com `domainmap_card-context files=[...]` usando os arquivos já resolvidos pela busca semântica (nunca adivinhados).

Quando achar algo relevante: não pergunte ao usuário o que os resultados já respondem — declare o achado ("o componente X já existe em `<file>`, com `<comportamento>`") e peça só confirmação ou correção, não a resposta do zero. Guarde fqn/arquivo/trecho relevante pra anexar no decision log final numa seção própria.

Se a busca não encontra nada relevante (score abaixo do threshold), comporte-se exatamente como a variante stateless pura — sem mudança nenhuma de fluxo.

## Output final: decision log

Ao final da última rodada, produza um decision log em texto livre (não é parseado por nenhum código — é colado como contexto adicional em prompt, por exemplo em `kanban_auto-groom`'s `elicited_decisions`, mesmo tratamento livre que title/description já recebem):

```
CATEGORIA: decisão — justificativa
CATEGORIA: decisão — justificativa
...

CONTEXTO DE CÓDIGO CONSULTADO:
- fqn/arquivo — achado relevante já confirmado com o usuário

PENDENTE:
- categoria sem resposta ou marcada REQUER PROTÓTIPO — motivo
```

Não escreva scope_doc, AC do card, nem nenhum arquivo durante a entrevista — só ao final, entregue este texto pro usuário. Ele decide o que fazer com ele (colar num `kanban_auto-groom`, anexar a um card, etc.).

## Notas

- Mantenha o foco em investigação durante a entrevista, não em convergir cedo pra um output predeterminado — evite qualquer modo de planejamento automático que force uma conclusão antes da última rodada.
- Passividade sua (aceitar a primeira resposta vaga sem aprofundar) é tão ruim quanto passividade do usuário — se uma resposta não resolve a categoria de verdade, pergunte de novo com mais especificidade antes de marcar como resolvida.
