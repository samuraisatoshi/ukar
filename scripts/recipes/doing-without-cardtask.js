"use strict";
// recipe: doing-without-cardtask (EP-071 W3) — cards em doing sem cardtask em doing.
// Governanca: o mesmo invariante que o guardrail checa, como consulta de board.
// Rode: scripts/ukar-exec-sandbox.sh scripts/recipes/doing-without-cardtask.js
const { tool } = require("ukar-exec");
(async () => {
  const WS = process.env.UKAR_WORKSPACE_ID || "UKAR";
  const cardsR = await tool("kanban.card-list", { workspace_id: WS, status: "doing" });
  const cards = (cardsR && cardsR.cards) || [];
  const offenders = [];
  for (const c of cards) {
    const tasks = await tool("cardtask.list", { card_id: c.id });
    const arr = Array.isArray(tasks) ? tasks : [];
    if (!arr.some((t) => t.status === "doing")) offenders.push(c.id);
  }
  process.stdout.write(JSON.stringify({ doingCards: cards.length, withoutDoingCardtask: offenders }) + "\n");
})().catch((e) => { process.stderr.write((e && e.message || e) + "\n"); process.exit(1); });

