/**
 * Stub ukar-core for the viewer e2e suite.
 *
 * A dependency-free Node HTTP server that mimics the ukar-core tool endpoints the
 * viewer BFF calls (`POST /tools/<name>`). It serves deterministic PascalCase
 * payloads (the shape the tRPC routers parse) and has a tiny test-only control
 * plane so specs can flip it between healthy and failing without restarting:
 *
 *   POST /__control  {"mode":"ok"|"error"}   -> sets the response mode
 *   GET  /__control                           -> { mode }
 *   GET  /health                              -> 200 (ok) / 503 (error)
 *   POST /tools/kanban.board-view             -> board JSON / 503 {"error":...}
 *   POST /tools/deploy.pipeline-status        -> pipeline JSON / 503
 *   POST /tools/deploy.gate-list              -> gate array / 503
 *   POST /tools/deploy.manifest-list          -> [] / 503
 *
 * The payloads embed an UN-mapped, secret-looking passthrough field
 * (SECRET_SENTINEL) so the leak spec can prove the BFF DTO allowlist drops it.
 * No real secret lives here — it is a deliberate canary.
 */

import http from "node:http";

const PORT = Number(process.env.STUB_PORT ?? "8099");

// Must stay in sync with SECRET_SENTINEL in e2e/constants.ts.
const SECRET_SENTINEL = "ukar-sk-DEADBEEF-LEAK-SENTINEL";

/** Current response mode; flipped via the control plane. */
let mode = "ok";

/** Board payload in ukar-core PascalCase shape (with a canary secret field). */
function boardPayload() {
  return {
    Workspace: "ukar-e2e",
    Columns: [
      {
        Status: "todo",
        Title: "To Do",
        Limit: 0,
        Cards: [
          {
            ID: "CD-101",
            Title: "Wire the board",
            Status: "todo",
            Priority: "high",
            EpicID: "EP-010",
            SprintID: "",
            Agent: "adapters",
            // Canary: an un-mapped field the DTO must drop before the browser.
            SecretToken: SECRET_SENTINEL,
          },
        ],
      },
      {
        Status: "doing",
        Title: "Doing",
        Limit: 2,
        Cards: [
          {
            ID: "CD-102",
            Title: "Render columns",
            Status: "doing",
            Priority: "med",
            EpicID: "",
            SprintID: "SP-1",
            Agent: "",
          },
        ],
      },
      { Status: "done", Title: "Done", Limit: 0, Cards: [] },
    ],
  };
}

function pipelinePayload() {
  return {
    ID: "pl-001",
    Service: "ukar-core",
    Env: "staging",
    Status: "running",
    Stage: "deploy",
    Version: "1.2.3",
    History: [
      { Status: "running", Stage: "deploy", At: "2026-05-30T10:00:00Z", Note: "started" },
    ],
    // Canary: a secret-bearing field the deploy DTO must never relay.
    SecretEnv: `DB_PASSWORD=${SECRET_SENTINEL}`,
  };
}

function gatesPayload() {
  return [
    { Stage: "build", Name: "unit-tests", Status: "passed", Evidence: "42 passed" },
    { Stage: "deploy", Name: "smoke", Status: "pending", Evidence: "" },
  ];
}

const TOOL_PAYLOADS = {
  "kanban.board-view": boardPayload,
  "deploy.pipeline-status": pipelinePayload,
  "deploy.gate-list": gatesPayload,
  "deploy.manifest-list": () => [],
};

function sendJSON(res, status, body) {
  const json = JSON.stringify(body);
  res.writeHead(status, { "Content-Type": "application/json" });
  res.end(json);
}

/** Reads and JSON-parses the request body; returns {} on empty/invalid. */
function readBody(req) {
  return new Promise((resolve) => {
    let raw = "";
    req.on("data", (c) => {
      raw += c;
    });
    req.on("end", () => {
      if (raw.length === 0) return resolve({});
      try {
        resolve(JSON.parse(raw));
      } catch {
        resolve({});
      }
    });
  });
}

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url ?? "/", `http://127.0.0.1:${PORT}`);
  const path = url.pathname;

  // --- control plane ---------------------------------------------------------
  if (path === "/__control") {
    if (req.method === "POST") {
      const body = await readBody(req);
      if (body.mode === "ok" || body.mode === "error") mode = body.mode;
      return sendJSON(res, 200, { ok: true, mode });
    }
    return sendJSON(res, 200, { mode });
  }

  if (path === "/health") {
    return sendJSON(res, mode === "error" ? 503 : 200, { ok: mode !== "error" });
  }

  // --- tool endpoints --------------------------------------------------------
  if (path.startsWith("/tools/") && req.method === "POST") {
    await readBody(req); // drain
    const tool = path.slice("/tools/".length);
    const make = TOOL_PAYLOADS[tool];
    if (!make) return sendJSON(res, 404, { error: `unknown tool: ${tool}` });
    if (mode === "error") {
      // Structured error body — the BFF surfaces the `error` text (sanitised).
      return sendJSON(res, 503, { error: `ukar-core stub forced failure (${tool})` });
    }
    return sendJSON(res, 200, make());
  }

  return sendJSON(res, 404, { error: "not found" });
});

server.listen(PORT, "127.0.0.1", () => {
  console.log(`stub ukar-core listening on http://127.0.0.1:${PORT} (mode=${mode})`);
});
