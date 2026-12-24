"use strict";
// recipe: epic-rollup (EP-071 W3) — epics com trabalho aberto (done/abertos por epic).
// Rode: scripts/ukar-exec-sandbox.sh scripts/recipes/epic-rollup.js
const { tool } = require("ukar-exec");
(async () => {
  const WS = process.env.UKAR_WORKSPACE_ID || "UKAR";
  const [cardsR, epics] = await Promise.all([
    tool("kanban.card-list", { workspace_id: WS, include_done: true }),
    tool("kanban.epic-list", {}),
  ]);
  const cards = (cardsR && cardsR.cards) || [];
  const open = new Set(["backlog", "grooming", "ready", "doing", "review", "tested"]);
  const roll = {};
  for (const e of (epics || [])) roll[e.id] = { title: (e.title || "").slice(0, 40), done: 0, open: 0 };
  for (const c of cards) {
    const r = roll[c.epic_id];
    if (!r) continue;
    if (c.status === "done") r.done++; else if (open.has(c.status)) r.open++;
  }
  const out = Object.entries(roll).filter(([, r]) => r.open > 0)
    .map(([id, r]) => ({ id, title: r.title, done: r.done, open: r.open }));
  process.stdout.write(JSON.stringify(out) + "\n");
})().catch((e) => { process.stderr.write((e && e.message || e) + "\n"); process.exit(1); });

