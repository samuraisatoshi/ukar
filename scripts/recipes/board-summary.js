"use strict";
// recipe: board-summary (EP-071 W3) — cards/epics por status + sprints ativos.
// Rode: scripts/ukar-exec-sandbox.sh scripts/recipes/board-summary.js
const { tool } = require("ukar-exec");
(async () => {
  const WS = process.env.UKAR_WORKSPACE_ID || "UKAR";
  const [cardsR, epics, sprints] = await Promise.all([
    tool("kanban.card-list", { workspace_id: WS, include_done: true }),
    tool("kanban.epic-list", {}),
    tool("kanban.sprint-list", {}),
  ]);
  const cards = (cardsR && cardsR.cards) || [];
  const by = (arr, k) => arr.reduce((a, x) => ((a[x[k]] = (a[x[k]] || 0) + 1), a), {});
  process.stdout.write(JSON.stringify({
    cards: cards.length, cardsByStatus: by(cards, "status"),
    epics: (epics || []).length, epicsByStatus: by(epics || [], "status"),
    sprints: (sprints || []).length,
    activeSprints: (sprints || []).filter((s) => s.status === "active").length,
  }) + "\n");
})().catch((e) => { process.stderr.write((e && e.message || e) + "\n"); process.exit(1); });

