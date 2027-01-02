# Mission Control — Built-In Web Interface

**Mission Control** is Ukar's live web console, embedded directly inside `ukar-core`.
You do **not** need to start a separate frontend server.

---

## How to Open Mission Control

Once `ukar-core` is running, open either URL in your browser:

- **Direct URL:** `http://127.0.0.1:6583/web/`
- **Shortcut:** `http://127.0.0.1:6583/` *(redirects automatically to `/web/`)*

*(If you changed `UKAR_ADDR`, replace `127.0.0.1:6583` with your configured host and port.)*

Quick health check:
```bash
curl -sf http://127.0.0.1:6583/healthz && echo "OK"
```

---

## Views & Routes

### Operate

| View | URL | Purpose |
| --- | --- | --- |
| **Mission Control** | `/web/` | Live workspace overview, active work, and quick status |
| **Board** | `/web/board` | Interactive Kanban board (`backlog` → `done`) |
| **Sprints** | `/web/sprints` | Active sprint progress and sprint history |
| **Epics** | `/web/epics` | Progress rollup by epic |
| **Roadmap** | `/web/roadmap` | Planned releases and roadmap items |
| **Explorer** | `/web/explorer` | Hierarchical `Release → Epic → Card → Task` browser |
| **Codebase** | `/web/codebase` | Architecture graph and DomainMap symbols |
| **Ontology** | `/web/ontology` | Live ontology graph, rules, invariants, and drift status |
| **Governance** | `/web/governance` | Scoped API keys, `Author != Judge` stack verify, TSV decision trail, anti-loop resume, and Org-Chart claims / Lander queue |
| **Workers & Factories** | `/web/providers` | Native, Grok, Gemini, and CLI provider routing, keyring auth, and status |

### Workspaces

| View | URL | Purpose |
| --- | --- | --- |
| **Workspaces** | `/web/workspaces` | All registered projects and `orchestrator` / `component` hierarchy |
| **Agents** | `/web/agents` | Active agent roster and live A2A messages |
| **Deploy** | `/web/deploy` | Deployment pipelines and release gates |
| **Health** | `/web/health` | Service probes and circuit breakers |

---

## Embedded Interactive Guides

Two self-contained guides are served straight from `ukar-core`:

- **Quick Setup Guide:** `http://127.0.0.1:6583/web/guides/quick-setup-guide.html`
- **Full Detailed Guide:** `http://127.0.0.1:6583/web/guides/full-detailed-guide.html`

---

## Remote / Off-Loopback Access

On loopback (`127.0.0.1`), Mission Control opens directly with no login prompt.

When accessed off loopback (behind a TLS reverse proxy or over Tailscale HTTPS):
- Always serve over **HTTPS** (`Secure` cookies are dropped over plain HTTP).
- Set `UKAR_API_TOKEN` before exposing the port.
- The console displays a login dialog once and exchanges the token via `POST /auth/login` for a **12-hour** `HttpOnly`, `SameSite=Strict` session cookie (`__Host-ukar_session`) paired with CSRF protection (`X-Ukar-CSRF`).
- Behind an L4 proxy that cannot add forwarding headers, set `UKAR_LOOPBACK_BYPASS=off`.

See [Remote-Tailscale-MCP.md](Remote-Tailscale-MCP.md) and [oracle-guides/console-login-session.md](oracle-guides/console-login-session.md) for proxy headers (`X-Forwarded-For`) and `UKAR_CONSOLE_ALLOWED_HOSTS`.

---

## Related Guides

- [../SETUP-GUIDE.md](../SETUP-GUIDE.md) — Local setup, port troubleshooting, and platform fixes
- [Agent-Swarms-Guide.md](Agent-Swarms-Guide.md) — Monitoring swarms and configuring providers in `/web/providers`
- [Harness-Setup.md](Harness-Setup.md) — Connecting your coding harnesses to the same `ukar-core`
- [Viewer.md](Viewer.md) — Separate read-only Next.js viewer (optional)
