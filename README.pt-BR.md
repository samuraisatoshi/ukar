<p align="center">
  <img src="docs/assets/ukar-banner.svg" alt="Ukar — Plano de Controle Governado para Engenharia com IA" width="760" />
</p>

# Ukar

[English](README.md) · [Português](README.pt-BR.md) · [Wiki](https://github.com/samuraisatoshi/ukar/wiki) · [Releases](https://github.com/samuraisatoshi/ukar/releases/latest) · [Instalação por Agente](INSTALL_LLM.md)

> **Dê memória, método e trilhos de segurança aos seus agentes de código — sem trocar seu editor ou sua LLM.**
>
> *Ukar* é um verbo causativo em **Tupi Antigo** (*"ordenar, compelir, fazer fazer"*), língua indígena clássica da família Tupi-Guarani do Brasil, cujo descendente vivo, o *Nheengatu*, ainda é falado na bacia amazônica.

O **Ukar** é um plano de controle multiplataforma que transforma ferramentas de código com IA — **Antigravity**, **Claude Code**, **Codex**, **Cursor**, **OpenCode**, **Grok Build** e **Grok Bots** — em colegas de time disciplinados e verificáveis.
Serve tanto para quem está começando (dev júnior ou *vibe coder*) quanto para times operando uma fábrica com swarm de bots autônomos.

---

## Veja em Ação

| Portões Determinísticos vs. Caos do Chat Livre | Fábrica de Software Multi-Runtime (Swarm + Grok Bots) |
| :---: | :---: |
| <img src="docs/assets/ukar-deterministic-gates.gif" alt="Comparação animada entre chat sem controle e portões determinísticos FSM do Ukar" width="370" /> | <img src="docs/assets/ukar-swarm-factory.gif" alt="Fluxo animado da fábrica de software do Roadmap e Parabok até worktrees isolados e Grok Bots" width="370" /> |
| <sub>Portões FSM no servidor, busca antes de leitura, arquivos `≤ 540` linhas e revisão cruzada evitam loops cegos. *(Fluxo ilustrativo, não é benchmark.)*</sub> | <sub>Do `Roadmap` e experimentos no **Parabok** até worktrees paralelos com modelos locais zero-key, **Grok Build** e **Grok Bots**.</sub> |

---

## Que Problema o Ukar Resolve?

| Quem | A Dor do Dia a Dia | Como o Ukar Ajuda |
| --- | --- | --- |
| **Devs Juniores** | *"Minha IA reescreveu 15 arquivos de uma vez e quebrou o build."* | O trabalho segue **cards e checkpoints**: o agente mapeia o código primeiro, mexe só na tarefa ativa e prova os testes antes de fechar. |
| **Vibe Coders** | *"A cada chat novo a IA esquece o que decidimos ontem."* | **Ontologia viva + memória por workspace:** briefs de `≤ 500` tokens e hashes SHA-256 evitam que bots esqueçam o que já existe ou quebrem regras antigas. |
| **Tech Leads & Times** | *"Agentes queimam tokens lendo arquivos gigantes e ficam chutando."* | **Busca antes de leitura + arquitetura limpa:** DomainMap, Oracle e arquivos DDD `≤ 540` linhas mantêm o contexto enxuto e o feedback rápido. |
| **Bots Autônomos (Grok Bots)** | *"Não dá para ficar olhando cada bot rodando em paralelo."* | **Trilhos rígidos no servidor:** tokens efêmeros `ukar_bot_*` travados a uma tarefa, isolamento por `git worktree`, trava contra loops e revisão `Author != Judge`. |
| **Troca de Máquina** | *"Preciso levar meu projeto e memória para uma máquina com pouco disco."* | **Portabilidade zero-extract:** gera arquivo [Tipiti](https://github.com/samuraisatoshi/tipiti) (`.tipiti`) comprimido e importa direto no PostgreSQL via NFSv3 sem explodir dump em disco. |
| **Limite Honesto** | *Script descartável de 10 minutos sem infra* | Pacotes de skills puramente em Markdown são mais rápidos para protótipos rápidos. O Ukar brilha quando você precisa de governança durável, memória e operação segura multi-agente. |

> [!NOTE]
> **Ferramentas complementares (mesmo autor, opcionais):** o Ukar funciona sozinho e se integra opcionalmente a duas ferramentas irmãs do mesmo autor:
> - **[Tipiti](https://github.com/samuraisatoshi/tipiti)** (`brew install samuraisatoshi/tap/tipiti`) — contêiner de arquivo recém-lançado com reconhecimento de domínio e mount NFSv3 loopback zero-extract, usado para exportar e importar workspaces entre máquinas.
> - **[Parabok](https://github.com/samuraisatoshi/parabok)** (`brew install samuraisatoshi/tap/parabok`) — grafo de hipóteses e fronteira de Pareto fora do Git, usado em experimentos de P&D com métricas reais.

---

## Como Instalar por Plataforma

### macOS & Linux (Homebrew — Recomendado)
```bash
brew tap samuraisatoshi/tap
brew install samuraisatoshi/tap/ukar
ukar-install
```
Para atualizar depois: `brew upgrade samuraisatoshi/tap/ukar && ukar-install`.

### Conda / Mamba / Pixi (macOS, Linux, Windows)
```bash
conda install -c https://prefix.dev/samuraisatoshi/tap ukar
ukar-install
```

### Binários Prontos ([Releases → Latest](https://github.com/samuraisatoshi/ukar/releases/latest))
Sem `git clone`. Baixe o pacote da sua plataforma junto com o `SHA256SUMS`:
- **macOS:** `mac-apple-silicon.tar.gz` (`arm64`) · `mac-intel.tar.gz` (`amd64`)
- **Linux:** `linux-x86_64.tar.gz` (`amd64`) · `linux-arm64.tar.gz` (`arm64`)
- **Windows:** `windows.zip` (`amd64`)

Valide os checksums, extraia e execute `./bin/ukar-install` (ou `.\bin\ukar-install.exe` no Windows). Ele instala tudo de forma permanente em `~/.ukar/install`.

> [!TIP]
> **Prefere que seu agente de IA instale por você?**
> Peça ao seu agente (Grok Build / Grok Bots, Claude Code, OpenCode, Codex, Antigravity ou Cursor) para seguir o **[INSTALL_LLM.md](INSTALL_LLM.md)** — sem `git clone`. Ele instala via Homebrew ou binários prontos das GitHub Releases, configura o `ai-providers.yaml`, reindexa o Oracle e suporta import opcional de `.tipiti`.

---

## Primeiros 3 Minutos

1. **Conecte seu agente** (sem fixar `UKAR_WORKSPACE_ID` global, funciona de qualquer pasta):
   ```bash
   node ~/.ukar/install/scripts/register-all.js --harness all --transport http
   ```
   *(Troque `all` por `grok`, `claude`, `opencode`, `codex`, `antigravity` ou `cursor`.)*

2. **Abra a pasta do seu projeto e peça em linguagem natural:**
   - *"Registre este projeto no Ukar e mapeie o código."*
   - *"Crie um card para validar assinatura de webhook, quebre em tarefas e implemente com testes."*
   - *"Pergunte ao Oracle como exportar este workspace para outro computador."*

3. **Acompanhe a fábrica ao vivo:**
   Acesse `http://127.0.0.1:6583` para ver o quadro Kanban, ontologia, gasto de tokens e workers/provedores conectados.

---

## Capítulos de Destaque: Ontologia, Fábrica de Software & `pstack`

- **[Ontologia em Circuito Fechado (Memória & Drift) →](docs/Ontology-Memory-and-Drift.md)** — como o grafo TBox liga regras, invariantes, ADRs, specs e código com hashes SHA-256, injeta briefs de `≤ 500` tokens e evita que bots esqueçam o que já existe ou quebrem regras antigas.
- **[Fábrica de Software com Swarm & Grok Bots →](docs/Software-Factory-Swarm.md)** — como sair de um único chat para uma linha de montagem completa com `Roadmap → Epic → Sprint → CardTask`, experimentos no **Parabok**, worktrees isolados, modelos locais zero-key, **Grok Bots**, portões de qualidade e portabilidade Tipiti.
- **[Ukar vs. `pstack` (Avaliação de Técnicas) →](docs/Comparison-pstack.md)** — comparação técnica respeitosa em 8 pilares entre kits de skills em prompt e o control plane determinístico do Ukar: FSM Kanban governada, Ontologia viva, specs formais, **DDD + Hexagonal + `≤ 540` linhas**, **Parabok** (vs. `/arena`) e o que optamos por não trazer.

---

## Wiki e Índice de Documentação

Os detalhes técnicos — benchmarks, arquitetura, variáveis de ambiente, serviço nativo e build — ficam organizados na [**GitHub Wiki do Ukar**](https://github.com/samuraisatoshi/ukar/wiki) e em `docs/` *(documentos de referência em inglês)*.

| Assunto | Documentos |
| --- | --- |
| **Começando** | [INSTALL.md](INSTALL.md) · [INSTALL_LLM.md](INSTALL_LLM.md) · [SETUP-GUIDE.md](SETUP-GUIDE.md) · [docs/Workspaces.md](docs/Workspaces.md) · [docs/Doctor.md](docs/Doctor.md) |
| **Dia a Dia & Portabilidade** | [docs/Dev-Best-Practices.md](docs/Dev-Best-Practices.md) · [docs/Oracle.md](docs/Oracle.md) · [docs/Workspace-Portability.md](docs/Workspace-Portability.md) · [docs/Legacy-Codebase-Bootstrap.md](docs/Legacy-Codebase-Bootstrap.md) |
| **Ontologia, Swarm & Comparações** | [docs/Ontology-Memory-and-Drift.md](docs/Ontology-Memory-and-Drift.md) · [docs/Software-Factory-Swarm.md](docs/Software-Factory-Swarm.md) · [docs/Comparison-pstack.md](docs/Comparison-pstack.md) · [docs/A2A.md](docs/A2A.md) · [docs/Multi-MCP.md](docs/Multi-MCP.md) · [docs/Remote-Tailscale-MCP.md](docs/Remote-Tailscale-MCP.md) |
| **Arquitetura, Specs & Decisões** | [docs/Home.md](docs/Home.md) · [docs/Architecture.md](docs/Architecture.md) · [docs/Topology.md](docs/Topology.md) · [docs/Decisions.md](docs/Decisions.md) · [docs/Roadmap.md](docs/Roadmap.md) |
| **Configuração, Operação & Build** | [docs/Configuration.md](docs/Configuration.md) · [docs/Distribution.md](docs/Distribution.md) · [docs/IaC-Deploy.md](docs/IaC-Deploy.md) · [docs/Development.md](docs/Development.md) · [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md) · [CHANGELOG.md](CHANGELOG.md) |

---

## Autor e Licença

Autor: **Júlio Fábio de O. Chagas** (`samuraisatoshi@cryptoworld.8shield.net`).

**100% Open Source aprovada pela OSI (`AGPL-3.0-only`) + Dual Licensing Comercial** — veja [LICENSE](LICENSE), [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md) e [NOTICE](NOTICE):

- **Open Source (`AGPL-3.0-only`):** gratuito para uso pessoal, profissionais independentes, pesquisa acadêmica, ONGs e projetos open source. Qualquer uso modificado, embutido ou em serviço de rede/SaaS deve abrir o código-fonte correspondente completo sob `AGPL-3.0-only` (Seção 13).
- **Licença Comercial (exceção à `AGPL-3.0-only`):** exigida para produtos fechados, distribuições proprietárias ou SaaS/plataformas gerenciadas de bots sem abertura de código — inclui **janela de avaliação de 30 dias sem produção**.
- **Suporte Enterprise & Marca:** SLAs opcionais, backports LTS de segurança, binários certificados e proteção da marca `"Ukar"` — contato: [samuraisatoshi@cryptoworld.8shield.net](mailto:samuraisatoshi@cryptoworld.8shield.net).
