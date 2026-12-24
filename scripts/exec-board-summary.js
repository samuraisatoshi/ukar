"use strict";
// EP-071 W1 demo (CD-676): the code-execution pattern. Composes 3 ukar-core list
// tools, aggregates IN-ENV, and emits ONLY a compact summary to stdout. Without
// this, an agent would pull all 3 full lists into context to compute the same
// numbers; here only the summary (a few hundred bytes) reaches the model.
// Run: node scripts/exec-board-summary.js   (needs ukar-core on loopback)
const { tool } = require("../mcp/ukar-exec");

const WS = process.env.UKAR_WORKSPACE_ID || "UKAR";

(async () => {
  const [cardsR, epicsR, sprintsR] = await Promise.all([
    tool("kanban.card-list", { workspace_id: WS, include_done: true }),
    tool("kanban.epic-list", {}),
    tool("kanban.sprint-list", {}),
  ]);
  const cards = (cardsR && cardsR.cards) || [];
  const epics = Array.isArray(epicsR) ? epicsR : [];
  const sprints = Array.isArray(sprintsR) ? sprintsR : [];

  // Bytes that would otherwise flow through context if the agent pulled the raw lists:
  const rawBytes =
    Buffer.byteLength(JSON.stringify(cardsR)) +
    Buffer.byteLength(JSON.stringify(epicsR)) +
    Buffer.byteLength(JSON.stringify(sprintsR));

  // In-env aggregation (the work that would otherwise be done by the model over raw data):
  const cardsByStatus = {};
  for (const c of cards) cardsByStatus[c.status] = (cardsByStatus[c.status] || 0) + 1;
  const epicsByStatus = {};
  for (const e of epics) epicsByStatus[e.status] = (epicsByStatus[e.status] || 0) + 1;
  const activeSprints = sprints.filter((s) => s.status === "active").length;

  const summary = {
    cards: cards.length,
    cardsByStatus,
    epics: epics.length,
    epicsByStatus,
    sprints: sprints.length,
    activeSprints,
  };
  const out = JSON.stringify(summary);
  const sumBytes = Buffer.byteLength(out);
  const pct = rawBytes > 0 ? ((1 - sumBytes / rawBytes) * 100).toFixed(1) : "0";
  process.stdout.write(out + "\n");
  process.stderr.write(`[measure] raw=${rawBytes}B summary=${sumBytes}B reduction=${pct}%\n`);
})().catch((e) => {
  process.stderr.write(String(e && e.message ? e.message : e) + "\n");
  process.exit(1);
});

