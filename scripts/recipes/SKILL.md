# ukar-exec recipes (EP-071 W3 / CD-678)

Recipes reusaveis de code-execution. Cada um compoe tools do ukar-core e filtra
in-env, emitindo SO um resumo compacto ao contexto. Rode pelo sandbox W2 (isolado):

    scripts/ukar-exec-sandbox.sh scripts/recipes/<recipe>.js

Convencao: cada recipe usa `require("ukar-exec")`, resolvido via `NODE_PATH=/app`
dentro do sandbox. Para rodar FORA do sandbox: `NODE_PATH=$PWD/mcp node scripts/recipes/<recipe>.js`.

| recipe | o que faz | tools compostas |
|---|---|---|
| board-summary | cards/epics por status + sprints ativos | card-list, epic-list, sprint-list |
| epic-rollup | epics com trabalho aberto (done/abertos por epic) | card-list, epic-list |
| doing-without-cardtask | cards em doing sem cardtask em doing (governanca) | card-list, cardtask.list |

Ganho: consultas compostas recorrentes viram 1 chamada (zero re-derivacao); os
dados crus (dezenas a centenas de KB) ficam no sandbox, so o resumo chega ao contexto.
Ver [[ref-code-execution-mcp]] / EP-071.
