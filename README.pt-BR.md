<p align="center">
  <img src="docs/assets/ukar-banner.svg" alt="Ukar — Plano de Controle Governado para Engenharia com IA" width="760" />
</p>

# Ukar

[English](README.md) · [Português](README.pt-BR.md) · [Setup Guide](SETUP-GUIDE.md) · [Mission Control](docs/Mission-Control.md) · [Wiki](https://github.com/samuraisatoshi/ukar/wiki) · [Releases](https://github.com/samuraisatoshi/ukar/releases/latest) · [Instalação por Agente](INSTALL_LLM.md)

> **Dê memória, método e trilhos de segurança aos seus agentes de código — sem trocar seu editor ou sua LLM.**
>
> *Ukar* é um verbo causativo em **Tupi Antigo** (*"ordenar, compelir, fazer fazer"*), língua indígena clássica da família Tupi-Guarani do Brasil, cujo descendente vivo, o *Nheengatu*, ainda é falado na bacia amazônica.

O **Ukar** é um companheiro multiplataforma para ferramentas de código com IA — **Antigravity**, **Claude Code**, **Codex**, **Cursor**, **OpenCode**, **Grok Build** e **Grok Bots**.
Em vez de deixar agentes esquecerem decisões, reescreverem arquivos fora do escopo ou queimarem tokens em chats compactados sem fim, o Ukar mantém seu trabalho organizado, isolado por projeto e validado com testes reais.

---

## Veja em Ação

| Fluxo Guiado vs. Caos do Chat Livre | Swarms de Agentes em Paralelo (Local, CLI & Nuvem) |
| :---: | :---: |
| <img src="docs/assets/ukar-deterministic-gates.gif" alt="Comparação animada entre chat sem controle e checkpoints guiados do Ukar" width="370" /> | <img src="docs/assets/ukar-swarm-factory.gif" alt="Fluxo animado do Roadmap e experimentos até worktrees isolados e bots" width="370" /> |
| <sub>Cards, checkpoints, busca antes de leitura e validação real evitam loops cegos. *(Fluxo ilustrativo, não é benchmark.)*</sub> | <sub>Saia de um único chat para workers paralelos usando suas CLIs, modelos locais ou bots remotos com segurança.</sub> |

---

## O Que o Ukar Faz por Você

| Necessidade | Dor do Dia a Dia | Como o Ukar Ajuda |
| --- | --- | --- |
| **Memória Entre Chats** | *"A cada chat novo a IA esquece o que decidimos ontem."* | Decisões, regras, specs e lições ficam fora do chat para qualquer sessão nova retomar sem perda. |
| **Mudanças Seguras** | *"Minha IA reescreveu 15 arquivos de uma vez e quebrou o build."* | O trabalho segue **cards e checkpoints**: encontra o código certo primeiro, edita só o necessário e testa antes de fechar. |
| **Menos Gasto de Contexto** | *"Meu chat compactou 4 vezes e a IA começou a se perder."* | **Sessões de contexto por sprint/card**, quadro Kanban vivo e docs em seções permitem abrir chats limpos em vez de lutar contra compactação. |
| **Sem Amarra de Provedor** | *"Não tenho GPU ou quero modelos diferentes por tarefa."* | Combine **Antigravity**, **OpenCode**, **Grok Build**, **Grok Bot**, **Claude Code**, **Ollama**, **Ollama Cloud** ou **Gemini API** — um modelo por função. |
| **Times Paralelos de IA** | *"Quero vários bots trabalhando juntos sem conflito."* | Cada worker roda em seu próprio branch isolado, com fronteira rígida por workspace e revisão cruzada. |
| **Portabilidade** | *"Preciso levar meu projeto e memória para outra máquina."* | Empacote o workspace em arquivo [Tipiti](https://github.com/samuraisatoshi/tipiti) comprimido e importe em outra máquina sem complicação. |

> [!NOTE]
> **Ferramentas irmãs (mesmo autor, opcionais):** o Ukar funciona sozinho e integra opcionalmente com:
> - **[Tipiti](https://github.com/samuraisatoshi/tipiti)** (`brew install samuraisatoshi/tap/tipiti`) — contêiner de arquivo para exportar e importar workspaces entre máquinas.
> - **[Parabok](https://github.com/samuraisatoshi/parabok)** (`brew install samuraisatoshi/tap/parabok`) — grafo de hipóteses e fronteira de Pareto para experimentos de P&D.

---

## Como Instalar por Plataforma

Sem precisar de `git clone`. Escolha seu canal:

### macOS & Linux — Homebrew (Recomendado)
```bash
brew tap samuraisatoshi/tap
brew trust samuraisatoshi/tap/ukar   # Homebrew 6+ (ou: brew trust samuraisatoshi/tap para o tap inteiro)
brew install samuraisatoshi/tap/ukar
ukar-install
```
Para atualizar depois: `brew upgrade samuraisatoshi/tap/ukar && ukar-install`.

### macOS, Linux & Windows — Conda / Mamba / Pixi
```bash
conda install -c https://prefix.dev/samuraisatoshi/tap ukar
ukar-install
```

### Binários Prontos — Todas as Plataformas ([Releases → Latest](https://github.com/samuraisatoshi/ukar/releases/latest))
Baixe o pacote da sua plataforma junto com o `SHA256SUMS`:
- **macOS:** `mac-apple-silicon.tar.gz` (`arm64`) · `mac-intel.tar.gz` (`amd64`)
- **Linux:** `linux-x86_64.tar.gz` (`amd64`) · `linux-arm64.tar.gz` (`arm64`)
- **Windows:** `windows.zip` (`amd64`)

Valide os checksums, extraia e execute `./bin/ukar-install` (ou `.\bin\ukar-install.exe` no Windows).

> [!TIP]
> **Prefere que seu agente de IA instale por você?** Aponte-o para o **[INSTALL_LLM.md](INSTALL_LLM.md)**. Depois de instalar, use o **[SETUP-GUIDE.md](SETUP-GUIDE.md)** para configuração e correções por plataforma.

---

## Use em Linguagem Natural (`mcp ukar <pedido>`)

Você **não** precisa decorar nomes de ferramentas. Abra a pasta do projeto e peça naturalmente:

- *"mcp ukar registre este projeto e mapeie o código"*
- *"mcp ukar inicie uma sessão de contexto para a sprint SP-12 e mostre o que está pronto"*
- *"mcp ukar corrija a issue #42 com card, edição focada e testes de regressão"*
- *"mcp ukar encerre esta sessão e gere um handoff para eu abrir um chat novo"*
- *"mcp ukar configure opencode-api para raciocínio, grok-bot como revisor e ollama-cloud para embeddings"*

Abra a interface web integrada **Mission Control** em **`http://127.0.0.1:6583/web/`** — veja o **[Guia do Mission Control](docs/Mission-Control.md)** com todas as 14 telas (Board, Ontology, Governance, Workers & Factories, Health) e acesso remoto HTTPS.

---

## Índice de Documentação

Comece pelo **Setup Guide** e vá direto ao guia que precisar *(guias de referência em inglês)*:

| Comece Aqui | O Que Você Vai Encontrar |
| --- | --- |
| **[SETUP-GUIDE.md](SETUP-GUIDE.md)** | Configuração pós-instalação para **macOS, Linux e Windows**, PostgreSQL / banco remoto BYO, provedores de IA e correções por ambiente |
| **[docs/Mission-Control.md](docs/Mission-Control.md)** | Interface web integrada (`http://127.0.0.1:6583/web/`), todas as 14 telas, guias embutidos e acesso remoto HTTPS |
| **[docs/Harness-Setup.md](docs/Harness-Setup.md)** | Como configurar cada harness (`claude`, `opencode`, `antigravity`, `codex`, `cursor`, `grok`), **MCP global vs. por projeto** e como evitar leak entre workspaces |
| **[docs/User-Best-Practices.md](docs/User-Best-Practices.md)** | Boas práticas diárias e exemplos de prompts com **`"mcp ukar <pedido>"`** (sem decorar nomes de tools) |
| **[docs/Context-Memory-Economy.md](docs/Context-Memory-Economy.md)** | Como economizar memória de contexto sem compactação usando **sessões por sprint/card**, **Kanban board** e **Vault docs** |
| **[docs/Agent-Swarms-Guide.md](docs/Agent-Swarms-Guide.md)** | Como usar **agent swarms** com CLIs headless (`agy`, `opencode`, `grok`, `claude`), **Grok Bots**, **Ollama**, **Magnitude** e APIs em nuvem |

### Mais Guias e Referências

| Assunto | Documentos |
| --- | --- |
| **Instalação & Diagnóstico** | [INSTALL.md](INSTALL.md) · [INSTALL_LLM.md](INSTALL_LLM.md) · [docs/Workspaces.md](docs/Workspaces.md) · [docs/Doctor.md](docs/Doctor.md) |
| **Dia a Dia & Portabilidade** | [docs/Oracle.md](docs/Oracle.md) · [docs/Workspace-Portability.md](docs/Workspace-Portability.md) · [docs/Legacy-Codebase-Bootstrap.md](docs/Legacy-Codebase-Bootstrap.md) · [docs/Dev-Best-Practices.md](docs/Dev-Best-Practices.md) |
| **Memória, Fábrica & Comparações** | [docs/Ontology-Memory-and-Drift.md](docs/Ontology-Memory-and-Drift.md) · [docs/Software-Factory-Swarm.md](docs/Software-Factory-Swarm.md) · [docs/Comparison-pstack.md](docs/Comparison-pstack.md) · [docs/A2A.md](docs/A2A.md) · [docs/Multi-MCP.md](docs/Multi-MCP.md) · [docs/Remote-Tailscale-MCP.md](docs/Remote-Tailscale-MCP.md) |
| **Mergulho Técnico (Wiki)** | [docs/Home.md](docs/Home.md) · [docs/Architecture.md](docs/Architecture.md) · [docs/Topology.md](docs/Topology.md) · [docs/Decisions.md](docs/Decisions.md) · [docs/Roadmap.md](docs/Roadmap.md) |
| **Operação & Contribuição** | [docs/Configuration.md](docs/Configuration.md) · [docs/Distribution.md](docs/Distribution.md) · [docs/IaC-Deploy.md](docs/IaC-Deploy.md) · [docs/Development.md](docs/Development.md) · [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md) · [CHANGELOG.md](CHANGELOG.md) |

---

## Autor e Licença

Autor: **Júlio Fábio de O. Chagas** (`samuraisatoshi@cryptoworld.8shield.net`).

**100% Open Source aprovada pela OSI (`AGPL-3.0-only`) + Dual Licensing Comercial** — veja [LICENSE](LICENSE), [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md) e [NOTICE](NOTICE):

- **Open Source (`AGPL-3.0-only`):** gratuito para uso pessoal, profissionais independentes, pesquisa acadêmica, ONGs e projetos open source. Qualquer uso modificado, embutido ou em serviço de rede/SaaS deve abrir o código-fonte correspondente completo sob `AGPL-3.0-only` (Seção 13).
- **Licença Comercial (exceção à `AGPL-3.0-only`):** exigida para produtos fechados, distribuições proprietárias ou SaaS/plataformas gerenciadas de bots sem abertura de código — inclui **janela de avaliação de 30 dias sem produção**.
- **Suporte Enterprise & Marca:** SLAs opcionais, backports LTS de segurança, binários certificados e proteção da marca `"Ukar"` — contato: [samuraisatoshi@cryptoworld.8shield.net](mailto:samuraisatoshi@cryptoworld.8shield.net).
