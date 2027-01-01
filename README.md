<p align="center">
  <img src="docs/assets/ukar-banner.svg" alt="Ukar — Governed AI Engineering Control Plane" width="760" />
</p>

# Ukar

[English](README.md) · [Português](README.pt-BR.md) · [Wiki](https://github.com/samuraisatoshi/ukar/wiki) · [Releases](https://github.com/samuraisatoshi/ukar/releases/latest) · [Agent Install](INSTALL_LLM.md)

> **Give your coding agents memory, method, and hard safety rails — without changing your editor or LLM.**
>
> *Ukar* is a causative verb in **Old Tupi** (*"to order, compel, cause to do"*), a classical Indigenous language of the Tupi-Guarani family from Brazil, whose living descendant *Nheengatu* is still spoken across the Amazon basin.

**Ukar** is a cross-platform control plane that turns AI coding tools — **Antigravity**, **Claude Code**, **Codex**, **Cursor**, **OpenCode**, **Grok Build**, and **Grok Bots** — into disciplined, verifiable teammates.
It works equally well for a junior developer learning a codebase, a vibe coder building fast without breaking everything, or a team running a swarm of autonomous bots.

---

## See It in Action

| Deterministic Gates vs. Free-Chat Chaos | Multi-Runtime Software Factory (Swarm + Grok Bots) |
| :---: | :---: |
| <img src="docs/assets/ukar-deterministic-gates.gif" alt="Side-by-side animated comparison between unguided chat chaos and Ukar deterministic FSM gates" width="370" /> | <img src="docs/assets/ukar-swarm-factory.gif" alt="Animated software factory flow from Roadmap and Parabok through isolated worktrees and Grok Bots to quality gates" width="370" /> |
| <sub>Server-side FSM gates, search-before-read, `≤ 540` LOC slices, and cross-vendor proof prevent blind retry loops. *(Illustrative flow, not a benchmark.)*</sub> | <sub>From `Roadmap` and **Parabok** experiments to parallel worktrees with local zero-key models, **Grok Build**, and **Grok Bots**.</sub> |

---

## What Problem Does Ukar Solve?

| Who | The Everyday Pain | How Ukar Helps |
| --- | --- | --- |
| **Junior Developers** | *"My AI rewrote 15 files at once and broke the build."* | Work follows **cards and checkpoints**: the agent maps the codebase first, edits only the active task, and proves tests pass before closing. |
| **Vibe Coders** | *"Every new chat forgets what we decided yesterday."* | **Live Ontology + workspace memory:** `≤ 500`-token briefs and SHA-256 drift checks stop bots from forgetting what exists or breaking old rules across chats. |
| **Tech Leads & Teams** | *"Agents burn tokens reading huge files and guess instead of checking."* | **Search before read + clean architecture:** DomainMap, Oracle, and enforced `≤ 540` LOC DDD files keep context small and feedback fast. |
| **Autonomous Bots (Grok Bots)** | *"I cannot babysit every bot running in parallel."* | **Hard server-side guardrails:** ephemeral `ukar_bot_*` tokens scoped to one task, `git worktree` isolation, loop circuit breakers, and `Author != Judge` review. |
| **Moving Machines** | *"I need to migrate my project and memory to a low-disk host."* | **Zero-extract portability:** pack into a [Tipiti](https://github.com/samuraisatoshi/tipiti) (`.tipiti`) archive and stream-import directly into PostgreSQL over NFSv3 without unpacking dumps to disk. |
| **Honest Boundary** | *Quick 10-minute throwaway script with zero setup* | Plain Markdown skill packs are faster for one-off prototypes. Ukar shines when you want durable governance, memory, and safe multi-agent delivery. |

> [!NOTE]
> **Companion tools (same author, optional):** Ukar works standalone, and integrates optionally with two sibling open-source tools by the same author:
> - **[Tipiti](https://github.com/samuraisatoshi/tipiti)** (`brew install samuraisatoshi/tap/tipiti`) — newly released domain-aware archive container with zero-extract loopback NFSv3 mount, used for cross-machine workspace export and import.
> - **[Parabok](https://github.com/samuraisatoshi/parabok)** (`brew install samuraisatoshi/tap/parabok`) — hypothesis graph and Pareto frontier engine outside Git, used for measured R&D experiments.

---

## Install by Platform

### macOS & Linux (Homebrew — Recommended)
```bash
brew tap samuraisatoshi/tap
brew install samuraisatoshi/tap/ukar
ukar-install
```
Upgrade later with `brew upgrade samuraisatoshi/tap/ukar && ukar-install`.

### Conda / Mamba / Pixi (macOS, Linux, Windows)
```bash
conda install -c https://prefix.dev/samuraisatoshi/tap ukar
ukar-install
```

### Prebuilt Binaries ([Releases → Latest](https://github.com/samuraisatoshi/ukar/releases/latest))
No `git clone` needed. Download the archive for your platform plus `SHA256SUMS`:
- **macOS:** `mac-apple-silicon.tar.gz` (`arm64`) · `mac-intel.tar.gz` (`amd64`)
- **Linux:** `linux-x86_64.tar.gz` (`amd64`) · `linux-arm64.tar.gz` (`arm64`)
- **Windows:** `windows.zip` (`amd64`)

Verify checksums, extract, and run `./bin/ukar-install` (or `.\bin\ukar-install.exe` on Windows). It installs everything permanently into `~/.ukar/install`.

> [!TIP]
> **Prefer your AI agent to install it for you?**
> Point your agent (Grok Build / Grok Bots, Claude Code, OpenCode, Codex, Antigravity, or Cursor) to **[INSTALL_LLM.md](INSTALL_LLM.md)** — no `git clone` needed. It installs via Homebrew or prebuilt GitHub Release binaries, configures `ai-providers.yaml`, reindexes Oracle, and supports optional `.tipiti` workspace import.

---

## Quick Start (First 3 Minutes)

1. **Connect your agent** (zero global `UKAR_WORKSPACE_ID` pin, works from any directory):
   ```bash
   node ~/.ukar/install/scripts/register-all.js --harness all --transport http
   ```
   *(Replace `all` with `grok`, `claude`, `opencode`, `codex`, `antigravity`, or `cursor`.)*

2. **Open your project folder and ask in plain language:**
   - *"Register this project in Ukar and map the codebase."*
   - *"Create a card to add webhook signature verification, break it into tasks, and implement with tests."*
   - *"Ask the Oracle how to export this workspace to another computer."*

3. **Watch your factory live:**
   Open `http://127.0.0.1:6583` to inspect the Kanban board, ontology view, token spend, and connected workers/providers.

---

## Deep Dives: Ontology, Software Factory & `pstack` Comparison

- **[Closed-Loop Domain Ontology (Memory & Drift) →](docs/Ontology-Memory-and-Drift.md)** — how the live TBox graph links rules, invariants, ADRs, specs, and code with SHA-256 hashes, auto-injects `≤ 500`-token briefs, and stops bots from forgetting what already exists or breaking old rules.
- **[Software Factory with Swarm & Grok Bots →](docs/Software-Factory-Swarm.md)** — how to move from one chat to an assembly line combining `Roadmap → Epic → Sprint → CardTask`, **Parabok** R&D experiments, isolated `git worktree` lanes, local zero-key models, **Grok Bots**, quality gates, and Tipiti portability.
- **[Ukar vs. `pstack` (Technique Evaluation) →](docs/Comparison-pstack.md)** — a respectful, side-by-side 8-pillar look at prompt-layer skill packs versus Ukar's out-of-prompt control plane: governed Kanban FSM, closed-loop Ontology, formal specs, **DDD + Hexagonal + `≤ 540` LOC**, **Parabok** hypothesis graphs (vs. `/arena`), and why we kept some ideas out.

---

## Explore the Wiki & Documentation

Everything technical — benchmarks, architecture, environment variables, native services, and building from source — lives cleanly in the [**Ukar GitHub Wiki**](https://github.com/samuraisatoshi/ukar/wiki) and `docs/`.

### Documentation Subject Index

| Topic | Documents |
| --- | --- |
| **Getting Started** | [INSTALL.md](INSTALL.md) · [INSTALL_LLM.md](INSTALL_LLM.md) · [SETUP-GUIDE.md](SETUP-GUIDE.md) · [docs/Workspaces.md](docs/Workspaces.md) · [docs/Doctor.md](docs/Doctor.md) |
| **Daily Workflows & Portability** | [docs/Dev-Best-Practices.md](docs/Dev-Best-Practices.md) · [docs/Oracle.md](docs/Oracle.md) · [docs/Workspace-Portability.md](docs/Workspace-Portability.md) · [docs/Legacy-Codebase-Bootstrap.md](docs/Legacy-Codebase-Bootstrap.md) |
| **Ontology, Swarm & Comparisons** | [docs/Ontology-Memory-and-Drift.md](docs/Ontology-Memory-and-Drift.md) · [docs/Software-Factory-Swarm.md](docs/Software-Factory-Swarm.md) · [docs/Comparison-pstack.md](docs/Comparison-pstack.md) · [docs/A2A.md](docs/A2A.md) · [docs/Multi-MCP.md](docs/Multi-MCP.md) · [docs/Remote-Tailscale-MCP.md](docs/Remote-Tailscale-MCP.md) |
| **Architecture, Specs & Decisions** | [docs/Home.md](docs/Home.md) · [docs/Architecture.md](docs/Architecture.md) · [docs/Topology.md](docs/Topology.md) · [docs/Decisions.md](docs/Decisions.md) · [docs/Roadmap.md](docs/Roadmap.md) |
| **Configuration, Ops & Contributing** | [docs/Configuration.md](docs/Configuration.md) · [docs/Distribution.md](docs/Distribution.md) · [docs/IaC-Deploy.md](docs/IaC-Deploy.md) · [docs/Development.md](docs/Development.md) · [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md) · [CHANGELOG.md](CHANGELOG.md) |

---

## Author and License

Author: **Júlio Fábio de O. Chagas** (`samuraisatoshi@cryptoworld.8shield.net`).

**100% OSI-Approved Open Source (`AGPL-3.0-only`) + Commercial Dual Licensing** — see [LICENSE](LICENSE), [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md), and [NOTICE](NOTICE):

- **Open Source (`AGPL-3.0-only`):** free for personal use, independent solo professionals, academic research, non-profits, and open-source projects. Any modified, embedded, or network/SaaS deployment must disclose the complete corresponding source code under `AGPL-3.0-only` (Section 13).
- **Commercial License (`AGPL-3.0-only` exception):** required for closed-source products, proprietary distributions, or commercial SaaS/managed bot platforms without AGPL source disclosure — includes a **30-day non-production evaluation window**.
- **Enterprise Support & Trademarks:** optional SLAs, LTS security backports, certified binaries, and `"Ukar"` trademark protection — contact [samuraisatoshi@cryptoworld.8shield.net](mailto:samuraisatoshi@cryptoworld.8shield.net).
