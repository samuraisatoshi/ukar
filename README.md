<p align="center">
  <img src="docs/assets/ukar-banner.svg" alt="Ukar — Governed AI Engineering Control Plane" width="760" />
</p>

# Ukar

[English](README.md) · [Português](README.pt-BR.md) · [Setup Guide](SETUP-GUIDE.md) · [Mission Control](docs/Mission-Control.md) · [Wiki](https://github.com/samuraisatoshi/ukar/wiki) · [Releases](https://github.com/samuraisatoshi/ukar/releases/latest) · [Agent Install](INSTALL_LLM.md)

> **Give your coding agents memory, method, and hard safety rails — without changing your editor or LLM.**
>
> *Ukar* is a causative verb in **Old Tupi** (*"to order, compel, cause to do"*), a classical Indigenous language of the Tupi-Guarani family from Brazil, whose living descendant *Nheengatu* is still spoken across the Amazon basin.

**Ukar** is a cross-platform companion for AI coding tools — **Antigravity**, **Claude Code**, **Codex**, **Cursor**, **OpenCode**, **Grok Build**, and **Grok Bots**.
Instead of letting AI agents forget decisions, rewrite unrelated files, or burn tokens in endless compacted chats, Ukar keeps your work organized, isolated per project, and backed by real tests.

---

## See It in Action

| Guided Workflow vs. Free-Chat Chaos | Parallel Agent Swarms (Local, CLI & Cloud Bots) |
| :---: | :---: |
| <img src="docs/assets/ukar-deterministic-gates.gif" alt="Side-by-side animated comparison between unguided chat chaos and Ukar guided checkpoints" width="370" /> | <img src="docs/assets/ukar-swarm-factory.gif" alt="Animated flow from Roadmap and experiments through isolated worktrees and bots to quality checks" width="370" /> |
| <sub>Cards, checkpoints, search-before-read, and real verification stop blind retry loops. *(Illustrative flow, not a benchmark.)*</sub> | <sub>Scale from one chat to parallel workers using your CLI tools, local models, or remote bots safely.</sub> |

---

## What Ukar Does for You

| Need | Everyday Pain | How Ukar Helps |
| --- | --- | --- |
| **Memory Across Chats** | *"Every new chat forgets what we decided yesterday."* | Project decisions, rules, specs, and lessons live outside the chat so any new session picks up cleanly. |
| **Safer Changes** | *"My AI rewrote 15 files at once and broke the build."* | Work moves through **cards and checkpoints**: find the right code first, edit only what matters, and run tests before closing. |
| **Lower Token Waste** | *"My chat compacted 4 times and now the AI is confused."* | **Context sessions per sprint/card** plus a live Kanban board and section-based docs let you start fresh chats instead of fighting compaction. |
| **No Vendor Lock-In** | *"I have no GPU or I want different models per task."* | Mix any combination of **Antigravity**, **OpenCode**, **Grok Build**, **Grok Bot**, **Claude Code**, **Ollama**, **Ollama Cloud**, or **Gemini API** — one role per model. |
| **Parallel AI Teams** | *"I want several bots working at once without stepping on each other."* | Each worker runs in its own isolated branch with strict workspace boundaries and cross-model review. |
| **Portable Workspaces** | *"I need to move my project and memory to another computer."* | Pack a workspace into a compressed [Tipiti](https://github.com/samuraisatoshi/tipiti) archive and move it cleanly across machines. |

> [!NOTE]
> **Optional companion tools (same author):** Ukar works standalone and integrates optionally with:
> - **[Tipiti](https://github.com/samuraisatoshi/tipiti)** (`brew install samuraisatoshi/tap/tipiti`) — domain-aware archive container for zero-extract workspace export and import.
> - **[Parabok](https://github.com/samuraisatoshi/parabok)** (`brew install samuraisatoshi/tap/parabok`) — hypothesis graph and Pareto comparison engine for structured R&D experiments.

---

## Install by Platform

No `git clone` required. Choose your preferred channel:

### macOS & Linux — Homebrew (Recommended)
```bash
brew tap samuraisatoshi/tap
brew trust samuraisatoshi/tap/ukar   # Homebrew 6+ (or: brew trust samuraisatoshi/tap for the whole tap)
brew install samuraisatoshi/tap/ukar
ukar-install
```
Upgrade later with `brew upgrade samuraisatoshi/tap/ukar && ukar-install`.

### macOS, Linux & Windows — Conda / Mamba / Pixi
```bash
conda install -c https://prefix.dev/samuraisatoshi/tap ukar
ukar-install
```

### Prebuilt Binaries — All Platforms ([Releases → Latest](https://github.com/samuraisatoshi/ukar/releases/latest))
Download your platform archive plus `SHA256SUMS`:
- **macOS:** `mac-apple-silicon.tar.gz` (`arm64`) · `mac-intel.tar.gz` (`amd64`)
- **Linux:** `linux-x86_64.tar.gz` (`amd64`) · `linux-arm64.tar.gz` (`arm64`)
- **Windows:** `windows.zip` (`amd64`)

Verify checksums, extract, and run `./bin/ukar-install` (or `.\bin\ukar-install.exe` on Windows).

> [!TIP]
> **Let your AI agent install it for you:** point it to **[INSTALL_LLM.md](INSTALL_LLM.md)**. After installing, check **[SETUP-GUIDE.md](SETUP-GUIDE.md)** for platform-specific configuration and fixes.

---

## Just Talk in Plain Language (`mcp ukar <request>`)

You do **not** need to memorize tool names. Open your project folder and type naturally:

- *"mcp ukar register this project and map the codebase"*
- *"mcp ukar start a context session for sprint SP-12 and show what is ready"*
- *"mcp ukar fix issue #42 with a card, focused edits, and regression tests"*
- *"mcp ukar finish this session and create a handoff so I can open a fresh chat"*
- *"mcp ukar configure opencode-api for reasoning, grok-bot as reviewer, and ollama-cloud for embeddings"*

Open the built-in **Mission Control** web interface at **`http://127.0.0.1:6583/web/`** — see the **[Mission Control Guide](docs/Mission-Control.md)** for all 14 views (Board, Ontology, Governance, Workers & Factories, Health) and remote HTTPS login.

---

## Documentation Index

Start with the **Setup Guide**, then jump straight to the workflow you need:

| Start Here | What You Will Learn |
| --- | --- |
| **[SETUP-GUIDE.md](SETUP-GUIDE.md)** | Post-install setup for **macOS, Linux, and Windows**, PostgreSQL / BYO remote DB, AI providers, and platform troubleshooting fixes |
| **[docs/Mission-Control.md](docs/Mission-Control.md)** | Built-in web interface (`http://127.0.0.1:6583/web/`), all 14 views, embedded guides, and remote HTTPS access |
| **[docs/Harness-Setup.md](docs/Harness-Setup.md)** | How-to for every harness (`claude`, `opencode`, `antigravity`, `codex`, `cursor`, `grok`), **global vs. project MCP**, and preventing workspace leaks |
| **[docs/User-Best-Practices.md](docs/User-Best-Practices.md)** | Daily best practices and copy-paste **`"mcp ukar <request>"`** prompt examples (no tool names to memorize) |
| **[docs/Context-Memory-Economy.md](docs/Context-Memory-Economy.md)** | How to save context memory without compaction loops using **per-sprint context sessions**, the **Kanban board**, and **Vault docs** |
| **[docs/Agent-Swarms-Guide.md](docs/Agent-Swarms-Guide.md)** | Running **agent swarms** with headless CLIs (`agy`, `opencode`, `grok`, `claude`), **Grok Bots**, **Ollama**, **Magnitude**, and cloud APIs |

### More Guides & Reference

| Topic | Documents |
| --- | --- |
| **Installation & Diagnostics** | [INSTALL.md](INSTALL.md) · [INSTALL_LLM.md](INSTALL_LLM.md) · [docs/Workspaces.md](docs/Workspaces.md) · [docs/Doctor.md](docs/Doctor.md) |
| **Workflows & Portability** | [docs/Oracle.md](docs/Oracle.md) · [docs/Workspace-Portability.md](docs/Workspace-Portability.md) · [docs/Legacy-Codebase-Bootstrap.md](docs/Legacy-Codebase-Bootstrap.md) · [docs/Dev-Best-Practices.md](docs/Dev-Best-Practices.md) |
| **Memory, Factory & Comparisons** | [docs/Ontology-Memory-and-Drift.md](docs/Ontology-Memory-and-Drift.md) · [docs/Software-Factory-Swarm.md](docs/Software-Factory-Swarm.md) · [docs/Comparison-pstack.md](docs/Comparison-pstack.md) · [docs/A2A.md](docs/A2A.md) · [docs/Multi-MCP.md](docs/Multi-MCP.md) · [docs/Remote-Tailscale-MCP.md](docs/Remote-Tailscale-MCP.md) |
| **Technical Deep Dives (Wiki)** | [docs/Home.md](docs/Home.md) · [docs/Architecture.md](docs/Architecture.md) · [docs/Topology.md](docs/Topology.md) · [docs/Decisions.md](docs/Decisions.md) · [docs/Roadmap.md](docs/Roadmap.md) |
| **Operations & Contributing** | [docs/Configuration.md](docs/Configuration.md) · [docs/Distribution.md](docs/Distribution.md) · [docs/IaC-Deploy.md](docs/IaC-Deploy.md) · [docs/Development.md](docs/Development.md) · [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md) · [CHANGELOG.md](CHANGELOG.md) |

---

## Author and License

Author: **Júlio Fábio de O. Chagas** (`samuraisatoshi@cryptoworld.8shield.net`).

**100% OSI-Approved Open Source (`AGPL-3.0-only`) + Commercial Dual Licensing** — see [LICENSE](LICENSE), [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md), and [NOTICE](NOTICE):

- **Open Source (`AGPL-3.0-only`):** free for personal use, independent solo professionals, academic research, non-profits, and open-source projects. Any modified, embedded, or network/SaaS deployment must disclose the complete corresponding source code under `AGPL-3.0-only` (Section 13).
- **Commercial License (`AGPL-3.0-only` exception):** required for closed-source products, proprietary distributions, or commercial SaaS/managed bot platforms without AGPL source disclosure — includes a **30-day non-production evaluation window**.
- **Enterprise Support & Trademarks:** optional SLAs, LTS security backports, certified binaries, and `"Ukar"` trademark protection — contact [samuraisatoshi@cryptoworld.8shield.net](mailto:samuraisatoshi@cryptoworld.8shield.net).
