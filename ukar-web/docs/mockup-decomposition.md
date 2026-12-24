# Ukar Mission Control — Spec de Decomposição por Domínios

Fonte: `ukar-console-mockup.html` (706 linhas). Este documento é o contrato de reimplementação em Lit (`ukar-web/src/`). Ninguém deve precisar reabrir o mockup para implementar — todo nome de classe, valor e comportamento relevante está aqui.

Convenção de nomes de componente: prefixo `kb-` (kanban/console) para todos os web components Lit propostos. Tags exatas sugeridas em **negrito** na primeira menção.

---

## 1. Objetos CSS (design-system)

### 1.1 Tokens `:root` (dark = default) e overrides light

```css
:root {
  --bg-base:#080A0E; --bg-surface:#0D1117; --bg-raised:#161B22; --bg-hover:#1C2333;
  --border:#1E2A38; --border-dim:#141C28;
  --accent:#06B6D4; --accent-dim:#0891B2; --accent-glow:rgba(6,182,212,.15);
  --live:#F59E0B; --live-glow:rgba(245,158,11,.14);
  --good:#34D399; --warn:#FBBF24; --crit:#F87171;
  --high:#F87171; --medium:#FBBF24; --low:#60A5FA;
  --text-primary:#E6EDF3; --text-secondary:#9AA4B0; --text-muted:#74808E;
  --font-display:'Syne','Space Grotesk',system-ui,sans-serif;
  --font-body:'Outfit',system-ui,sans-serif;
  --font-mono:'Azeret Mono',ui-monospace,'SF Mono',Menlo,monospace;
  --sp-1:4px; --sp-2:8px; --sp-3:12px; --sp-4:16px; --sp-5:20px; --sp-6:24px; --sp-8:32px;
  --radius-sm:4px; --radius-md:8px; --radius-lg:12px;
  --shadow-accent:0 0 20px var(--accent-glow);
  --sidebar-width:216px; --header-height:60px; --transition:150ms cubic-bezier(.4,0,.2,1);
}
```

Light theme (via `@media (prefers-color-scheme: light){ :root:not([data-theme="dark"]){...} }` **e** `:root[data-theme="light"]{...}` — mesmos valores nas duas regras, replicar ambas):
```css
--bg-base:#F6F8FA; --bg-surface:#FFFFFF; --bg-raised:#F0F2F5; --bg-hover:#E8EBF0;
--border:#D0D7DE; --border-dim:#E6EBF0; --accent-glow:rgba(6,182,212,.12);
--text-primary:#1C2128; --text-secondary:#57606A; --text-muted:#8C959F;
```
Não sobrescritos no light (permanecem iguais ao dark): `--accent`, `--accent-dim`, `--live`, `--live-glow`, `--good`, `--warn`, `--crit`, `--high/--medium/--low`, fontes, spacing, radius, `--shadow-accent`, `--sidebar-width`, `--header-height`, `--transition`.

**→ `styles/shared.ts`**: todo o bloco de tokens (reset global `*{box-sizing:border-box;margin:0;padding:0}` e `body{...}` também). Estes tokens são a base de TODOS os componentes — devem ser injetados globalmente (CSS custom properties no `:root` do documento host, não dentro de cada shadow DOM, para funcionar com o toggle de tema). Cada componente Lit consome via `var(--token)` normalmente (custom properties atravessam shadow DOM).

### 1.2 Dots de status (`.dot`)
Família usada em quase toda página (status vivo de agente/serviço).
```css
.dot{width:7px;height:7px;border-radius:50%;flex:0 0 auto}
.dot.on{background:var(--good);box-shadow:0 0 8px var(--good)}
.dot.live{background:var(--live);box-shadow:0 0 8px var(--live);animation:pulse 1.8s ease-in-out infinite}
.dot.idle{background:var(--text-muted)}
.dot.warn{background:var(--warn)}
.dot.crit{background:var(--crit);box-shadow:0 0 8px var(--crit)}
@keyframes pulse{0%,100%{opacity:1;transform:scale(1)}50%{opacity:.45;transform:scale(.82)}}
@media (prefers-reduced-motion:reduce){.dot.live{animation:none}}
```
**→ `styles/shared.ts`**. Semântica: `on`=saudável/estático, `live`=ativo com pulso (agente trabalhando, SSE conectado), `idle`=inativo mas presente, `warn`=atenção, `crit`=crítico/erro.

### 1.3 Panels (`.panel`, `.panel-h`)
```css
.panel{background:var(--bg-surface);border:1px solid var(--border);border-radius:var(--radius-lg);display:flex;flex-direction:column;overflow:hidden}
.panel-h{display:flex;align-items:center;gap:var(--sp-3);padding:var(--sp-4) var(--sp-5);border-bottom:1px solid var(--border-dim)}
.panel-h h2{font-family:var(--font-display);font-size:13.5px;font-weight:600;letter-spacing:.02em}
.panel-h .count{font-family:var(--font-mono);font-size:11px;color:var(--text-muted)}
.panel-h .rt{margin-left:auto;display:flex;align-items:center;gap:var(--sp-2);font-family:var(--font-mono);font-size:10.5px;color:var(--live)}
```
**→ `styles/shared.ts`**. É o container universal de bloco de conteúdo (usado em MC, Sprints, Epics, Roadmap, Workspaces, Agents, Deploy). Proponho um componente wrapper genérico **`kb-panel`** (slots: header-title, header-right via prop `count`/`live`, body via `<slot>`) para não repetir markup em cada view.

### 1.4 Stats / stat cards / bar (`.stats`,`.stat`,`.bar`)
```css
.stats{display:grid;grid-template-columns:repeat(5,1fr);gap:var(--sp-4)}
.stat{background:var(--bg-surface);border:1px solid var(--border);border-radius:var(--radius-lg);padding:var(--sp-4) var(--sp-5)}
.stat .k{font-family:var(--font-mono);font-size:10px;letter-spacing:.13em;text-transform:uppercase;color:var(--text-muted);display:flex;align-items:center;gap:var(--sp-2)}
.stat .v{font-family:var(--font-display);font-size:30px;font-weight:700;margin-top:var(--sp-2);line-height:1;font-variant-numeric:tabular-nums}
.stat .v small{font-size:15px;color:var(--text-muted);font-weight:600}
.stat .m{font-family:var(--font-mono);font-size:11px;color:var(--text-secondary);margin-top:var(--sp-2)}
.stat .m .up{color:var(--good)}
.stat .m .dn{color:var(--crit)}
.bar{height:4px;border-radius:20px;background:var(--bg-raised);margin-top:var(--sp-3);overflow:hidden}
.bar>i{display:block;height:100%;border-radius:20px;background:linear-gradient(90deg,var(--accent-dim),var(--accent))}
```
Nota: `.stats` no mockup usa `grid-template-columns:repeat(5,1fr)` na MC e é sobrescrito inline `style="grid-template-columns:repeat(4,1fr)"` em Sprints — o número de colunas deve ser uma **prop** do componente (`columns: number`), não hardcoded.
**→ `styles/shared.ts`** + componente genérico **`kb-stat-tile`** (props: `label`, `value`, `unit?`, `meta?`, `barPercent?`) e **`kb-stats-row`** (prop `columns`, slot de `kb-stat-tile`s).

### 1.5 Board (`.board`,`.bcol`,`.bcard`,`.av`)
```css
.board{display:flex;gap:var(--sp-4);overflow-x:auto;padding-bottom:var(--sp-3)}
.bcol{flex:0 0 210px;background:var(--bg-surface);border:1px solid var(--border);border-radius:var(--radius-lg);display:flex;flex-direction:column;max-height:72vh}
.bcol-h{display:flex;justify-content:space-between;align-items:center;padding:var(--sp-3) var(--sp-4);border-bottom:1px solid var(--border-dim);font-family:var(--font-mono);font-size:10.5px;letter-spacing:.1em;text-transform:uppercase;color:var(--text-secondary)}
.bcol-h .n{background:var(--bg-raised);color:var(--text-muted);border-radius:20px;padding:0 7px;font-size:10px}
.bcol-b{padding:var(--sp-3);display:flex;flex-direction:column;gap:var(--sp-2);overflow:auto}
.bcard{background:var(--bg-raised);border:1px solid var(--border-dim);border-left:2px solid var(--border);border-radius:var(--radius-md);padding:var(--sp-3);cursor:grab;transition:var(--transition)}
.bcard:hover{border-color:var(--accent);box-shadow:var(--shadow-accent)}
.bcard.h{border-left-color:var(--high)}
.bcard.m{border-left-color:var(--medium)}
.bcard.l{border-left-color:var(--low)}
.bcard .cid{font-family:var(--font-mono);font-size:10px;color:var(--text-muted)}
.bcard .ct{font-size:12px;color:var(--text-primary);margin:3px 0 var(--sp-2);line-height:1.35}
.bcard .cf{display:flex;align-items:center;gap:var(--sp-2);font-family:var(--font-mono);font-size:10px;color:var(--text-secondary)}
.av{width:16px;height:16px;border-radius:50%;background:linear-gradient(135deg,var(--accent),var(--accent-dim));font-size:8px;display:flex;align-items:center;justify-content:center;color:#001;font-weight:700;font-family:var(--font-mono)}
.bcard.sel{border-color:var(--accent);box-shadow:var(--shadow-accent)}
```
`.h`/`.m`/`.l` = prioridade high/medium/low (borda esquerda colorida) — mapear de `priority` do card. `.sel` = card atualmente aberto no detail.
**→ local a `kb-board` / `kb-board-column` / `kb-board-card`** (não é reusado fora do Board).

### 1.6 Card detail (`.detail`,`.dp-*`,`.ac`,`.scope`,`.scopemd`,`.metarow`,`.gitline`,`.gate-mini`)
```css
.detail{margin-top:var(--sp-6);border:1px solid var(--border);border-top:2px solid var(--accent);border-radius:var(--radius-lg);background:var(--bg-surface);overflow:hidden}
.detail[hidden]{display:none}
.dp-head{display:flex;align-items:flex-start;gap:var(--sp-3);padding:var(--sp-5);border-bottom:1px solid var(--border-dim)}
.dp-head .dp-id{font-family:var(--font-mono);font-size:11px;color:var(--text-muted)}
.dp-head h3{font-family:var(--font-display);font-size:16px;font-weight:600;margin-top:2px;text-wrap:balance}
.dp-head .dp-meta{display:flex;gap:var(--sp-2);margin-top:var(--sp-3);flex-wrap:wrap}
.dp-close{margin-left:auto;background:var(--bg-raised);border:1px solid var(--border);color:var(--text-secondary);border-radius:var(--radius-sm);width:28px;height:28px;cursor:pointer;font-size:16px;flex:0 0 auto}
.dp-close:hover{color:var(--text-primary);border-color:var(--accent)}
.dp-body{display:grid;grid-template-columns:1fr 1.4fr;gap:0}
.dp-col{padding:var(--sp-5)}
.dp-col+.dp-col{border-left:1px solid var(--border-dim)}
.dp-lbl{font-family:var(--font-mono);font-size:10px;letter-spacing:.13em;text-transform:uppercase;color:var(--text-muted);margin-bottom:var(--sp-3)}
.ac{display:flex;align-items:flex-start;gap:var(--sp-3);padding:var(--sp-2) 0;font-size:12.5px;color:var(--text-secondary);border-bottom:1px solid var(--border-dim)}
.ac:last-child{border-bottom:0}
.ac .box{width:15px;height:15px;border-radius:4px;flex:0 0 auto;margin-top:1px;border:1.5px solid var(--border);display:flex;align-items:center;justify-content:center;font-size:10px}
.ac.met .box{background:color-mix(in srgb,var(--good) 20%,transparent);border-color:var(--good);color:var(--good)}
.scope{font-size:11.5px;color:var(--text-secondary);line-height:1.6;background:var(--bg-raised);border:1px solid var(--border-dim);border-radius:var(--radius-md);padding:var(--sp-3) var(--sp-4);font-family:var(--font-mono)}
.scopemd{background:var(--bg-base);border:1px solid var(--border-dim);border-radius:var(--radius-md);padding:var(--sp-4);max-height:280px;overflow:auto}
.scopemd .fm{font-family:var(--font-mono);font-size:9.5px;color:var(--text-muted);border-bottom:1px solid var(--border-dim);padding-bottom:var(--sp-2);margin-bottom:var(--sp-3);display:flex;gap:var(--sp-3);flex-wrap:wrap}
.scopemd h4{font-family:var(--font-display);font-size:12px;color:var(--accent);margin:var(--sp-4) 0 var(--sp-2);letter-spacing:.02em}
.scopemd h4:first-child{margin-top:0}
.scopemd p{font-size:12px;color:var(--text-secondary);line-height:1.6;margin-bottom:var(--sp-2)}
.scopemd li{font-size:12px;color:var(--text-secondary);line-height:1.55;margin:2px 0 2px 16px}
.scopemd code{font-family:var(--font-mono);font-size:10.5px;background:var(--bg-hover);color:var(--accent);padding:1px 4px;border-radius:3px}
.scopemd strong{color:var(--text-primary);font-weight:600}
.doclink{font-family:var(--font-mono);font-size:10px;color:var(--accent);text-decoration:none}
.doclink:hover{text-decoration:underline}
.metarow{display:flex;align-items:baseline;gap:var(--sp-3);padding:var(--sp-2) 0;font-family:var(--font-mono);font-size:11.5px;border-bottom:1px solid var(--border-dim)}
.metarow:last-child{border-bottom:0}
.metarow .mk{color:var(--text-muted);min-width:96px;text-transform:uppercase;letter-spacing:.08em;font-size:9.5px}
.metarow .mv{color:var(--text-secondary)}
.metarow .mv b{color:var(--text-primary);font-weight:500}
.gitline{display:flex;align-items:center;gap:var(--sp-2);font-family:var(--font-mono);font-size:11px}
.gstep{display:flex;align-items:center;gap:var(--sp-1);color:var(--text-muted)}
.gstep.on{color:var(--good)}
.gsep{color:var(--border)}
.gate-mini{display:flex;align-items:center;gap:var(--sp-2);font-family:var(--font-mono);font-size:11px;color:var(--text-secondary)}
.gate-mini .ph{color:var(--text-muted);font-size:9px;text-transform:uppercase;border:1px solid var(--border);border-radius:3px;padding:0 4px}
.req{color:var(--live);font-size:9px}
.auto{color:var(--accent);font-size:9px}
.dp-empty{color:var(--text-muted);font-family:var(--font-mono);font-size:11px;padding:var(--sp-3) 0}
@media (max-width:960px){.dp-body{grid-template-columns:1fr}.dp-col+.dp-col{border-left:0;border-top:1px solid var(--border-dim)}.subboard{grid-template-columns:1fr 1fr}}
```
**→ local a `kb-card-detail`** e seus filhos `kb-acceptance-criteria` (`.ac`), `kb-scope-doc` (`.scopemd`, markdown renderer), `kb-card-meta` (`.metarow`/`.gitline`/`.gate-mini`). `.dp-empty` é um padrão de "empty state" reutilizável — considerar em `shared.ts` como classe utilitária `.kb-empty`.

### 1.7 Sub-board de cardtasks (`.subboard`,`.stcol`,`.stcard`,`.utype`)
```css
.subboard{display:grid;grid-template-columns:repeat(5,1fr);gap:var(--sp-2);margin-top:var(--sp-2)}
.stcol{background:var(--bg-base);border:1px solid var(--border-dim);border-radius:var(--radius-md);padding:var(--sp-2);min-height:78px}
.stcol .sth{font-family:var(--font-mono);font-size:8.5px;letter-spacing:.08em;text-transform:uppercase;color:var(--text-muted);display:flex;justify-content:space-between;margin-bottom:var(--sp-2)}
.stcard{background:var(--bg-raised);border:1px solid var(--border-dim);border-left:2px solid var(--accent-dim);border-radius:var(--radius-sm);padding:var(--sp-2);margin-bottom:var(--sp-2);cursor:pointer;transition:var(--transition)}
.stcard:hover{border-color:var(--accent)}
.stcard.sel{border-color:var(--accent);box-shadow:var(--shadow-accent)}
.stcard .tid{font-family:var(--font-mono);font-size:9px;color:var(--text-muted)}
.stcard .utype{font-family:var(--font-mono);font-size:8px;letter-spacing:.06em;text-transform:uppercase;padding:0 4px;border-radius:3px;border:1px solid var(--border);color:var(--text-secondary)}
.stcard .utype.aggregate{color:var(--live);border-color:color-mix(in srgb,var(--live) 40%,transparent)}
.stcard .utype.class{color:var(--accent);border-color:color-mix(in srgb,var(--accent) 40%,transparent)}
.stcard .utype.interface{color:var(--low);border-color:color-mix(in srgb,var(--low) 40%,transparent)}
.stcard .uname{display:block;color:var(--text-primary);font-size:10px;font-family:var(--font-mono);margin-top:3px;word-break:break-all;line-height:1.3}
.stcard.done{border-left-color:var(--good)}
.stcard.wip{border-left-color:var(--live)}
```
5 colunas fixas = `STCOLS=[draft,ready,doing,validated,integrated]` (status do cardtask). `.utype` = `unit.type` do contrato (aggregate/class/interface). `.stcard.done`/`.wip` mapeiam de `st` (`done`|`wip`|`''`).
**→ local a `kb-task-subboard` / `kb-task-card`**, filho de `kb-card-detail`.

### 1.8 Task contract (`.tcontract`,`.tc-*`,`.tok`)
```css
.tcontract{margin-top:var(--sp-4);border:1px solid var(--border);border-left:2px solid var(--accent);border-radius:var(--radius-md);background:var(--bg-base);padding:var(--sp-4)}
.tcontract[hidden]{display:none}
.tc-h{display:flex;align-items:center;gap:var(--sp-3);margin-bottom:var(--sp-3)}
.tc-h .tc-id{font-family:var(--font-mono);font-size:12px;color:var(--text-primary);font-weight:500}
.tc-h .tc-st{margin-left:auto;font-family:var(--font-mono);font-size:9.5px;text-transform:uppercase;letter-spacing:.06em}
.tc-field{margin-bottom:var(--sp-3)}
.tc-field .fk{font-family:var(--font-mono);font-size:9px;letter-spacing:.12em;text-transform:uppercase;color:var(--text-muted);margin-bottom:var(--sp-1)}
.tc-field .fv{font-family:var(--font-mono);font-size:11px;color:var(--text-secondary);line-height:1.55}
.tc-field ul{list-style:none;display:flex;flex-direction:column;gap:2px}
.tc-field li{font-family:var(--font-mono);font-size:11px;color:var(--text-secondary);padding-left:14px;position:relative}
.tc-field li::before{content:"›";position:absolute;left:0;color:var(--accent)}
.tok{display:inline-block;font-family:var(--font-mono);font-size:10px;color:var(--accent);background:var(--accent-glow);border-radius:3px;padding:1px 6px;margin:0 4px 4px 0}
```
`.tc-st` usa a mesma classe de cor de `.g-pass`/`.g-run` (mapa `{done:'g-pass', wip:'g-run'}` — reaproveitar as classes de status de gate, não duplicar cores).
**→ local a `kb-task-contract`**, filho de `kb-card-detail` (renderizado ao clicar num `.stcard`).

### 1.9 Rows / listas genéricas (`.rows`,`.erow`,`.pill`)
```css
.rows{display:flex;flex-direction:column}
.erow{display:grid;grid-template-columns:auto 1fr auto auto;align-items:center;gap:var(--sp-4);padding:var(--sp-4) var(--sp-5);border-bottom:1px solid var(--border-dim)}
.erow:last-child{border-bottom:0}
.erow:hover{background:var(--bg-hover)}
.erow .eid{font-family:var(--font-mono);font-size:11px;color:var(--text-muted)}
.erow .etitle{color:var(--text-primary);font-size:13px}
.erow .eprog{width:120px}
.pill{font-family:var(--font-mono);font-size:9.5px;letter-spacing:.07em;text-transform:uppercase;padding:2px 8px;border-radius:20px;white-space:nowrap}
.pill.done{color:var(--good);background:color-mix(in srgb,var(--good) 14%,transparent)}
.pill.prog{color:var(--live);background:var(--live-glow)}
.pill.back{color:var(--text-secondary);background:var(--bg-raised)}
.pill.appr{color:var(--low);background:color-mix(in srgb,var(--low) 14%,transparent)}
```
Usado em Sprints (cards do sprint), Epics, Roadmap. `.eprog` opcional (só quando há progress bar, ex. Epics/Roadmap; Sprints usa span vazio `<span></span>` no lugar).
**→ `styles/shared.ts`** + componente genérico **`kb-row-list`**/**`kb-row-item`** (props: `id`, `title`, `progress?`, `pill{label,variant}`).

### 1.10 Workspaces tree (`.wtree`,`.wnode`)
```css
.wtree{display:flex;flex-direction:column}
.wnode{display:grid;grid-template-columns:1fr auto auto auto;align-items:center;gap:var(--sp-4);padding:var(--sp-4) var(--sp-5);border-bottom:1px solid var(--border-dim)}
.wnode:last-child{border-bottom:0}
.wnode:hover{background:var(--bg-hover)}
.wnode.child{padding-left:var(--sp-8)}
.wnode.child .wn::before{content:"└ ";color:var(--text-muted);font-family:var(--font-mono)}
.wn{display:flex;align-items:center;gap:var(--sp-3)}
.wn b{font-family:var(--font-mono);font-size:12.5px;color:var(--text-primary);font-weight:500}
.wn .role{font-family:var(--font-mono);font-size:9.5px;text-transform:uppercase;letter-spacing:.06em;color:var(--text-muted);border:1px solid var(--border);border-radius:4px;padding:1px 5px}
.wmeta{font-family:var(--font-mono);font-size:11px;color:var(--text-secondary);display:flex;align-items:center;gap:var(--sp-2)}
.wrepo{font-family:var(--font-mono);font-size:10.5px;color:var(--text-muted)}
```
`.wnode.child` = indentação de componente sob orquestrador (hierarquia 1 nível, conforme mockup — ver nota de profundidade em §4).
**→ local a `kb-workspace-tree`/`kb-workspace-node`.**

### 1.11 Health (`.hgrid`,`.probe`)
```css
.hgrid{display:grid;grid-template-columns:repeat(auto-fill,minmax(180px,1fr));gap:var(--sp-4)}
.probe{background:var(--bg-surface);border:1px solid var(--border);border-radius:var(--radius-md);padding:var(--sp-4)}
.probe .ph{display:flex;align-items:center;gap:var(--sp-2);font-family:var(--font-mono);font-size:12px;color:var(--text-primary)}
.probe .pm{font-family:var(--font-mono);font-size:10.5px;color:var(--text-muted);margin-top:var(--sp-2)}
```
**→ local a `kb-health-probes`/`kb-probe-card`.**

### 1.12 Agents / A2A (`.idbar`,`.agent`,`.arow`,`.conv`,`.msgs`,`.bubble`,`.composer`)
```css
.idbar{display:flex;align-items:center;gap:var(--sp-3);background:var(--bg-surface);border:1px solid var(--border);border-left:2px solid var(--accent);border-radius:var(--radius-lg);padding:var(--sp-3) var(--sp-5)}
.idbar .idk{font-family:var(--font-mono);font-size:9.5px;letter-spacing:.12em;text-transform:uppercase;color:var(--text-muted)}
.idbar .idv{font-family:var(--font-mono);font-size:13px;color:var(--text-primary);display:flex;align-items:center;gap:var(--sp-2);margin-top:2px}
.idbar .idmeta{margin-left:auto;font-family:var(--font-mono);font-size:11px;color:var(--text-secondary)}
.fleet{display:flex;flex-direction:column}
.agent{display:flex;align-items:center;gap:var(--sp-3);padding:var(--sp-3) var(--sp-5);border-bottom:1px solid var(--border-dim);transition:var(--transition)}
.agent:last-child{border-bottom:0}
.agent:hover{background:var(--bg-hover)}
.agent .id{font-family:var(--font-mono);font-size:12.5px;color:var(--text-primary);font-weight:500}
.agent .kind{font-family:var(--font-mono);font-size:9.5px;letter-spacing:.08em;text-transform:uppercase;padding:1px 6px;border-radius:4px;border:1px solid var(--border)}
.agent .kind.fixed{color:var(--accent);border-color:color-mix(in srgb,var(--accent) 35%,transparent)}
.agent .kind.spawned{color:var(--low);border-color:color-mix(in srgb,var(--low) 35%,transparent)}
.agent .kind.transient{color:var(--text-muted)}
.agent .task{margin-left:auto;font-family:var(--font-mono);font-size:11px;color:var(--text-secondary);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:44%}
.agent.arow{width:100%;background:none;border:0;border-bottom:1px solid var(--border-dim);text-align:left;cursor:pointer;font-family:inherit}
.agent.arow:focus-visible{outline:2px solid var(--accent);outline-offset:-2px}
.agent.arow.sel{background:var(--accent-glow);box-shadow:inset 2px 0 0 var(--accent)}
.unread{margin-left:auto;font-family:var(--font-mono);font-size:10px;background:var(--live-glow);color:var(--live);border-radius:20px;padding:1px 7px}
.conv{display:flex;flex-direction:column;flex:1;min-height:340px}
.msgs{flex:1;overflow:auto;padding:var(--sp-5);display:flex;flex-direction:column;gap:var(--sp-3)}
.conv-empty{margin:auto;color:var(--text-muted);font-family:var(--font-mono);font-size:12px;text-align:center}
.bubble{max-width:80%;padding:var(--sp-3) var(--sp-4);border-radius:var(--radius-lg);font-size:12.5px;line-height:1.5}
.bubble .bmeta{font-family:var(--font-mono);font-size:9.5px;color:var(--text-muted);margin-bottom:3px;display:flex;gap:var(--sp-3)}
.bubble.recv{align-self:flex-start;background:var(--bg-raised);border:1px solid var(--border-dim);border-top-left-radius:var(--radius-sm)}
.bubble.sent{align-self:flex-end;background:var(--accent-glow);border:1px solid color-mix(in srgb,var(--accent) 35%,transparent);border-top-right-radius:var(--radius-sm)}
.bubble.sent .bmeta{color:var(--accent)}
.composer{border-top:1px solid var(--border-dim);padding:var(--sp-3) var(--sp-4);display:flex;gap:var(--sp-3);align-items:flex-end}
.composer textarea{flex:1;background:var(--bg-base);border:1px solid var(--border);border-radius:var(--radius-md);color:var(--text-primary);font-family:var(--font-body);font-size:13px;padding:var(--sp-3);resize:none;min-height:40px;max-height:120px}
.composer textarea:focus{outline:none;border-color:var(--accent)}
.composer textarea:disabled{opacity:.5}
.send-btn{background:var(--accent);color:#001018;border:0;border-radius:var(--radius-md);font-family:var(--font-display);font-weight:600;font-size:12.5px;padding:0 var(--sp-5);height:40px;cursor:pointer;flex:0 0 auto;letter-spacing:.02em}
.send-btn:hover{background:var(--accent-dim)}
.send-btn:disabled{opacity:.4;cursor:not-allowed}
.env-note{font-family:var(--font-mono);font-size:10px;color:var(--text-muted);padding:0 var(--sp-4) var(--sp-3)}
```
Nota: `.agent`/`.fleet`/`.kind` são a MESMA classe usada no painel "Agents" da Mission Control (não-interativo) e no roster da view Agents (`.agent.arow`, interativo/clicável). `.fleet` e `.agent` base → `styles/shared.ts`; `.arow`/`.unread`/`.idbar`/`.conv`/`.msgs`/`.bubble`/`.composer`/`.env-note` → locais à view Agents.

### 1.13 Feed de eventos (`.feed`,`.ev`,`.tag`)
```css
.feed{display:flex;flex-direction:column;overflow:hidden}
.ev{display:grid;grid-template-columns:auto auto 1fr auto;align-items:baseline;gap:var(--sp-3);padding:var(--sp-3) var(--sp-5);border-bottom:1px solid var(--border-dim);font-size:12.5px}
.ev:last-child{border-bottom:0}
.ev .t{font-family:var(--font-mono);font-size:10.5px;color:var(--text-muted);font-variant-numeric:tabular-nums}
.ev .tag{font-family:var(--font-mono);font-size:9.5px;letter-spacing:.07em;text-transform:uppercase;padding:1px 6px;border-radius:4px}
.tag.a2a{color:var(--accent);background:var(--accent-glow)}
.tag.card{color:var(--low);background:color-mix(in srgb,var(--low) 14%,transparent)}
.tag.deploy{color:var(--live);background:var(--live-glow)}
.tag.gov{color:var(--good);background:color-mix(in srgb,var(--good) 14%,transparent)}
.ev .who{color:var(--text-primary);font-family:var(--font-mono);font-size:11.5px}
.ev .msg{color:var(--text-secondary)}
.ev .msg b{color:var(--text-primary);font-weight:500}
```
Reusado em MC (Atividade) e Deploy (Preflight, com tag `env`/`img`/`iam` — **novas variantes de tag não previstas em `.tag.*`**; tratar `env`, `img`, `iam` com a MESMA classe base `.tag.deploy` cor ou criar variantes adicionais idênticas em cor — o mockup usa `<span class="tag deploy">env</span>` etc, ou seja reaproveita `.tag.deploy` com texto diferente, não precisa de CSS novo).
**→ `styles/shared.ts`** + componente genérico **`kb-event-feed`**/**`kb-event-row`** (props: `time`, `tag{label,variant}`, `message` (HTML/markdown simples com `<b>`), `trailing`).

### 1.14 Sparkline / gates / mini-board / chip (`.spark`,`.legend`,`.gates`,`.gate`,`.mini-board`,`.chip`)
```css
.spark{padding:var(--sp-5);display:flex;flex-direction:column;gap:var(--sp-3);flex:1}
.spark svg{width:100%;height:66px;overflow:visible}
.legend{display:flex;justify-content:space-between;font-family:var(--font-mono);font-size:10.5px;color:var(--text-muted)}
.gates{padding:var(--sp-4) var(--sp-5);display:flex;flex-direction:column;gap:var(--sp-3)}
.gate{display:flex;align-items:center;gap:var(--sp-3);font-family:var(--font-mono);font-size:12px}
.gate .g-name{color:var(--text-secondary)}
.gate .g-st{margin-left:auto;font-size:10px;letter-spacing:.06em;text-transform:uppercase}
.g-pass{color:var(--good)}
.g-block{color:var(--crit)}
.g-run{color:var(--live)}
.mini-board{display:grid;grid-template-columns:1fr 1fr;gap:var(--sp-4);padding:var(--sp-4) var(--sp-5)}
.col .col-h{font-family:var(--font-mono);font-size:10px;letter-spacing:.1em;text-transform:uppercase;color:var(--text-muted);display:flex;justify-content:space-between;margin-bottom:var(--sp-3)}
.chip{background:var(--bg-raised);border:1px solid var(--border-dim);border-radius:var(--radius-sm);padding:var(--sp-2);margin-bottom:var(--sp-2);font-family:var(--font-mono);font-size:10.5px;color:var(--text-secondary);border-left:2px solid var(--border)}
.chip.h{border-left-color:var(--high)}
.chip.m{border-left-color:var(--medium)}
.chip.l{border-left-color:var(--low)}
.chip b{display:block;color:var(--text-primary);font-size:11px;font-weight:500;margin-bottom:1px;font-family:var(--font-body)}
```
`.gates`/`.gate` reusado em MC e Deploy → `styles/shared.ts` + **`kb-gate-list`**/**`kb-gate-row`**. `.spark`/`.legend` reusado em MC e Sprints → `styles/shared.ts` + **`kb-burndown-spark`**. `.mini-board`/`.chip`/`.col` só em MC → local a **`kb-inflight-board`**.

### 1.15 Nav / sidebar (`.nav-sec`,`.nav-item`, badges)
```css
nav{padding:var(--sp-3);display:flex;flex-direction:column;gap:2px;flex:1;overflow:auto}
.nav-sec{font-family:var(--font-mono);font-size:10px;letter-spacing:.14em;text-transform:uppercase;color:var(--text-muted);padding:var(--sp-4) var(--sp-3) var(--sp-2)}
.nav-item{display:flex;align-items:center;gap:var(--sp-3);padding:var(--sp-2) var(--sp-3);border-radius:var(--radius-md);color:var(--text-secondary);cursor:pointer;transition:var(--transition);font-size:13.5px;border:0;background:none;width:100%;text-align:left;font-family:inherit}
.nav-item svg{width:16px;height:16px;flex:0 0 auto;stroke:currentColor;fill:none;stroke-width:1.75}
.nav-item:hover{background:var(--bg-hover);color:var(--text-primary)}
.nav-item.on{background:var(--accent-glow);color:var(--accent);box-shadow:inset 2px 0 0 var(--accent)}
.nav-item:focus-visible{outline:2px solid var(--accent);outline-offset:-2px}
.nav-item .badge{margin-left:auto;font-family:var(--font-mono);font-size:10.5px;background:var(--bg-raised);color:var(--text-secondary);padding:1px 6px;border-radius:20px}
.nav-item .badge.live{background:var(--live-glow);color:var(--live)}
```
**→ local a `kb-app-shell`** (só existe uma sidebar).

### 1.16 Brand / workspace ativo / side-foot
```css
.brand{display:flex;align-items:center;gap:var(--sp-3);height:var(--header-height);padding:0 var(--sp-5);border-bottom:1px solid var(--border);font-family:var(--font-display)}
.brand .mark{width:22px;height:22px;border-radius:6px;background:linear-gradient(135deg,var(--accent),var(--accent-dim));box-shadow:var(--shadow-accent);flex:0 0 auto}
.brand b{font-size:15px;font-weight:700;letter-spacing:.06em}
.brand span{color:var(--text-muted);font-size:15px;font-weight:600}
.ws{padding:var(--sp-4) var(--sp-5);border-bottom:1px solid var(--border-dim)}
.ws .lbl{font-family:var(--font-mono);font-size:10px;letter-spacing:.14em;text-transform:uppercase;color:var(--text-muted)}
.ws .val{display:flex;align-items:center;gap:var(--sp-2);margin-top:var(--sp-2);font-family:var(--font-mono);font-size:12.5px;color:var(--text-primary)}
.ws .caret{margin-left:auto;color:var(--text-muted)}
.side-foot{border-top:1px solid var(--border);padding:var(--sp-4) var(--sp-5);display:flex;flex-direction:column;gap:var(--sp-2)}
.core-stat{display:flex;align-items:center;gap:var(--sp-2);font-family:var(--font-mono);font-size:11.5px;color:var(--text-secondary)}
```
**→ local a `kb-app-shell`** (`.brand`, `.side`) e **`kb-workspace-switcher`** (`.ws`).

### 1.17 Topbar / vitals
```css
main{display:flex;flex-direction:column;min-width:0}
.topbar{height:var(--header-height);border-bottom:1px solid var(--border);background:var(--bg-surface);display:flex;align-items:center;gap:var(--sp-4);padding:0 var(--sp-6);position:sticky;top:0;z-index:5}
.topbar h1{font-family:var(--font-display);font-size:16px;font-weight:700;letter-spacing:.02em}
.topbar .sub{font-family:var(--font-mono);font-size:11.5px;color:var(--text-muted)}
.vitals{margin-left:auto;display:flex;align-items:center;gap:var(--sp-5);font-family:var(--font-mono);font-size:11.5px}
.vital{display:flex;align-items:center;gap:var(--sp-2);color:var(--text-secondary)}
.vital b{color:var(--text-primary);font-weight:600}
.enf{color:var(--good);border:1px solid color-mix(in srgb,var(--good) 40%,transparent);padding:2px 8px;border-radius:20px}
```
Nota: Deploy e Health reusam a CLASSE `.topbar` inline (`style="height:auto;border:0;background:none;padding:0"`) só para hospedar o `.soon-tag` — isso é um mini-header de seção, não o topbar global. Tratar como elemento separado (`kb-soon-banner`), não confundir com **`kb-topbar`** (o global, fixo).
**→ local a `kb-topbar`** (global) e `kb-soon-banner` (local por view).

### 1.18 Content / view switch
```css
.content{padding:var(--sp-6);display:flex;flex-direction:column;gap:var(--sp-6);max-width:1440px;width:100%}
.view{display:none;flex-direction:column;gap:var(--sp-6)}
.view.on{display:flex}
.grid2{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.15fr);gap:var(--sp-6)}
.grid3{display:grid;grid-template-columns:1.3fr 1fr 1fr;gap:var(--sp-6)}
```
Em Lit com router, `.view`/`.view.on` deixa de existir como toggle de classe — cada view é uma rota renderizada isoladamente (ver §6). `.grid2`/`.grid3` são utilitários de layout reusados por várias views.
**→ `styles/shared.ts`**.

### 1.19 Note / soon-tag
```css
.note{font-family:var(--font-mono);font-size:11px;color:var(--text-muted);text-align:center;padding:var(--sp-4);border-top:1px solid var(--border-dim)}
.soon-tag{font-family:var(--font-mono);font-size:9.5px;letter-spacing:.1em;text-transform:uppercase;color:var(--live);border:1px solid color-mix(in srgb,var(--live) 40%,transparent);padding:2px 8px;border-radius:20px;margin-left:var(--sp-3)}
```
`.note` é específico do mockup (nota de rodapé "dados ilustrativos") — **não portar** para o produto real (não faz sentido fora do mockup). `.soon-tag` reusado (Deploy, Health) → `styles/shared.ts`.

### 1.20 Responsive
```css
@media (max-width:960px){.dp-body{grid-template-columns:1fr}.dp-col+.dp-col{border-left:0;border-top:1px solid var(--border-dim)}.subboard{grid-template-columns:1fr 1fr}}
@media (max-width:960px){.console{grid-template-columns:1fr}.side{display:none}.stats{grid-template-columns:repeat(2,1fr)}.grid2,.grid3{grid-template-columns:1fr}.vitals{display:none}}
```
Replicar exatamente (breakpoint único 960px, sidebar colapsa totalmente — **sem menu hambúrguer no mockup**; se o produto precisar de nav mobile, é uma decisão nova fora do escopo deste spec — sinalizar como gap).

---

## 2. Estrutura base do shell/sidebar

```
<div class="console">                          grid-template-columns: 216px 1fr; min-height:100vh
  <aside class="side">                         sticky top:0; height:100vh; flex column
    <div class="brand">Ukar · console</div>      height:60px, border-bottom
    <div class="ws">Workspace ativo ⌄</div>      dropdown (visual apenas no mockup — sem handler de clique)
    <nav>
      section "Operar": Mission Control, Board(28), Sprints(4·live), Epics(128), Roadmap
      section "Workspaces": Workspaces(6), Agents(5·live), Deploy, Health
    </nav>
    <div class="side-foot">core-stat × 2</div>  ukar-core online + A2A enforce/uptime
  </aside>
  <main>
    <div class="topbar">h1 título + .sub + .vitals (core online / A2A enforce / N agents ativos)</div>
    <div class="content" style="max-width:1440px">
      <section class="view">...página ativa...</section>
    </div>
  </main>
</div>
```

**Fixo (shell, 1 instância, vive fora do router):**
- `.console` grid, `.side` completo (brand/ws/nav/side-foot), `.topbar` (estrutura — mas o CONTEÚDO do título/sub muda por rota).
- `.side-foot` core-stats (`ukar-core · 127.0.0.1:6583`, `A2A enforce · uptime`) — dados vivos, não estáticos (ver health/config domain).

**Variável por página:**
- `topbar h1` (título) e `.sub` (subtítulo) — vêm de `data-title`/`data-sub` no mockup (agora: metadado de rota).
- Todo o conteúdo de `.content` (a view).
- Item `.nav-item.on` ativo (destaque da rota atual).

Proposta Lit: **`kb-app-shell`** é o componente raiz que contém sidebar fixa + `<main>` com `kb-topbar` + `<slot>`/`<router-outlet>` para a view ativa. Roteamento: usar hash-router simples ou `@vaadin/router` (decisão de implementação, não fixada pelo mockup — o mockup usa toggle de `display:none/flex` via JS puro). Nenhuma URL foi definida no mockup (não há `location.hash` nem histórico) — **decisão em aberto**: recomendar rotas tipo `#/board`, `#/sprints` etc. para permitir deep-link (ganho real vs. o mockup, sem quebrar fidelidade visual).

---

## 3. Por página

### 3.1 Mission Control (`data-view="mc"`)
1. `.stats` (5 tiles) → web component **`kb-vitals`**
2. `.grid2`: painel Agents (`.panel`+`.fleet`) → **`kb-fleet-panel`**; painel Atividade (`.panel`+`.feed`, SSE) → **`kb-activity-feed`**
3. `.grid3`: Sprint burndown (`.panel`+`.spark`) → **`kb-burndown-spark`**; Em voo (`.panel`+`.mini-board`) → **`kb-inflight-board`**; Deploy gates (`.panel`+`.gates`) → **`kb-gate-list`**

### 3.2 Board (`data-view="board"`)
1. `.board` (colunas horizontais scrolláveis) → **`kb-board`** (contém N `kb-board-column` → N `kb-board-card`)
2. `.detail` (painel expansível abaixo do board, ao clicar um card) → **`kb-card-detail`**
   - Dentro: acceptance criteria (`.ac`) → **`kb-acceptance-criteria`**; scope doc (`.scopemd`) → **`kb-scope-doc`**; metarow (epic/sprint/depends/git/gates/tokens) → **`kb-card-meta`**; sub-board de cardtasks (`.subboard`) → **`kb-task-subboard`** (→ `kb-task-card`); contrato expandido (`.tcontract`) → **`kb-task-contract`**

### 3.3 Sprints (`data-view="sprints"`)
1. `.stats` (4 tiles, layout diferente da MC) → reusa **`kb-stats-row`**/**`kb-stat-tile`** (não precisa de componente novo, é o genérico do §1.4) com dados de domínio diferente
2. `.grid2`: Burndown (`.spark`) → reusa **`kb-burndown-spark`**; Cards do sprint (`.rows`/`.erow`) → **`kb-sprint-cards-list`** (reusa `kb-row-item` do §1.9)

### 3.4 Epics (`data-view="epics"`)
1. `.panel` único com `.rows`/`.erow` (id, título, progress bar, pill) → **`kb-epics-list`** (reusa `kb-row-item`)

### 3.5 Roadmap (`data-view="roadmap"`)
1. `.panel` único com `.rows`/`.erow` (release, título, progress, pill) → **`kb-roadmap-list`** (reusa `kb-row-item`)

### 3.6 Workspaces (`data-view="workspaces"`)
1. `.panel` único com `.wtree` (`.wnode` + `.wnode.child`) → **`kb-workspace-tree`** (→ `kb-workspace-node`)

### 3.7 Agents (`data-view="agents"`)
1. `.idbar` (identidade própria da UI) → **`kb-agent-identity-bar`**
2. `.grid2`: Roster (`.fleet`/`.arow`, unread badges) → **`kb-agent-roster`**; Conversa (`.conv`/`.msgs`/`.bubble`/`.composer`) → **`kb-agent-conversation`**

### 3.8 Deploy (`data-view="deploy"`)
1. `.soon-tag` "próxima onda · EP-115" → **`kb-soon-banner`** (prop `label`)
2. `.grid2`: Pipeline (`.gates`) → reusa **`kb-gate-list`**; Preflight (`.feed`) → reusa **`kb-activity-feed`**/**`kb-event-feed`** genérico (props diferentes)

### 3.9 Health (`data-view="health"`)
1. `.soon-tag` "próxima onda · EP-036" → reusa **`kb-soon-banner`**
2. `.hgrid` de `.probe` → **`kb-health-probes`** (→ `kb-probe-card`)

**Nota sobre `.soon-tag`:** o mockup usa esse selo em Deploy/Health como narrativa própria do mockup ("próxima onda"). Os domínios `deploy` (EP-115) e `health` (EP-036) SÃO reais e catalogados (ver contexto do card), portanto **não são SEM ENDPOINT** — o selo é sinalização de prioridade de implementação da UI web, não ausência de dado no backend. Replicar o selo visualmente é fiel ao mockup; a UI deve tentar consumir os endpoints reais quando disponíveis e cair para o soon-tag apenas se o endpoint realmente não responder (comportamento de fallback, não hardcode).

---

## 4. Por web-component: componente vs. data-provider

Para cada componente: **(a)** o que é estrutural/local (DOM, estado, interação) vs. **(b)** o domínio+endpoint exato. "SEM ENDPOINT" = dado que a API ainda não expõe — não fabricar, placeholder honesto (ex: "—", empty-state, ou label "indisponível").

### `kb-app-shell`
- (a) Sidebar fixa, nav com item ativo (estado local `activeRoute`), contadores de badge exibidos como props recebidas de fora (não busca dado sozinho — delega a `kb-app-shell` receber via evento/contexto de outros componentes ou via um serviço agregador).
- (b) Badges do nav:
  - Board `28` → total de `kanban.card-list` (campo `total`)
  - Sprints `4` (live) → **decisão em aberto**: contagem provável = sprints ativos ou dias/cards restantes do sprint ativo; endpoint real existe (`kanban.sprint-list`/`kanban.sprint-get`) mas o SIGNIFICADO exato do número não está confirmado no mockup — marcar como "confirmar com produto" antes de implementar, não assumir.
  - Epics `128` → total de `kanban.epic-list`
  - Workspaces `6` → total de `workspace.list`
  - Agents `5` (live) → contagem online de `agent.roster`
  - `.side-foot` core-stats: `ukar-core · 127.0.0.1:6583` e `A2A enforce · uptime 11h` → domínio **health** (probe do próprio ukar-core) — SEM ENDPOINT confirmado explicitamente para "uptime"; usar probe de health quando disponível, senão placeholder "—".
- Eventos de saída: `nav-change` (rota selecionada).

### `kb-topbar`
- (a) Título/subtítulo vêm da rota ativa (prop `title`, `sub`, definidos estaticamente por view, iguais ao mockup: "Mission Control"/"visão viva do workspace", "Board"/"kanban interativo", etc. — ver `data-title`/`data-sub` de cada `nav-item` no mockup, linhas 279-288).
- (b) `.vitals`: `core online` (health), `A2A enforce` (config/health do A2A), `N agents ativos` (agent.roster online count). Mesma fonte que os badges do shell — considerar um único serviço/store compartilhado (evitar poll duplicado).

### `kb-vitals` (MC — 5 stat tiles)
- (a) `kb-stats-row` genérico + 5× `kb-stat-tile`.
- (b):
  1. Cards em voo (`7`, "4 doing · 3 review", bar 58%) → `kanban.board-view` (contagem colunas doing+review) ou `kanban.card-list` filtrado por status.
  2. Agents online (`5`, "3 fixed · 1 spawned · 1 transient") → `agent.roster` (agrupar por `kind`, filtrar online).
  3. Sprint ativo (`62%`, "SP-A2A · 5 de 8 cards") → `kanban.sprint-get`/`kanban.sprint-list` (sprint ativo).
  4. Deploy gates (`3/4`, "3 pass · 1 blocked") → `kanban.gate-list` (`{gates}`).
  5. Tokens hoje (`1.8M`, "▲22% vs ontem") → **SEM ENDPOINT confirmado** no catálogo de domínios fornecido (não há domínio "token" listado entre kanban/roadmap/agents/workspace/deploy/health); há ferramentas MCP de token (`token.summary`/`token.history`) mas não confirmado que estão expostas via `POST /tools/` para o front hoje — marcar placeholder honesto até confirmar rota.

### `kb-fleet-panel` (MC — painel Agents, não-interativo)
- (a) Lista `.fleet`/`.agent` (dot, id, kind, task) — sem seleção/clique (diferente do roster de Agents).
- (b) `agent.roster` — campos: status→dot, alias→id, kind (fixed/spawned/transient), task atual (card em andamento ou "idle").

### `kb-activity-feed` (MC — Atividade, ao vivo)
- (a) `.feed`/`.ev` com tag colorida (a2a/card/deploy/gov), timestamp, mensagem rica (`<b>`), coluna final (autor/status).
- (b) **SEM ENDPOINT único confirmado**: o mockup mistura eventos de domínios diferentes (A2A, movimentação de card, gate de governança, bloqueio de deploy) num único stream cronológico. O catálogo fornecido só confirma SSE de `agent.receive` para mensagens A2A — não há "event bus" unificado documentado. Implementação real precisa: (1) confirmar se existe endpoint de feed agregado, ou (2) compor client-side a partir de múltiplos SSEs/polls (agent.receive + kanban card-move events + deploy gate events) — **decisão de arquitetura pendente, não assumir endpoint único**.

### `kb-burndown-spark` (MC + Sprints)
- (a) SVG sparkline (path fill+stroke, `viewBox="0 0 300 66"`) + legenda (`.legend`: label esquerda, "restantes" à direita, cor accent). Em Sprints há uma segunda linha tracejada "ideal" (`stroke-dasharray:"3 3"`) sobreposta à "real" — MC não tem essa linha ideal.
- (b) `kanban.sprint-get`/`kanban.sprint-metrics` (série de burndown do sprint ativo/selecionado). Props: `points: number[]`, `idealPoints?: number[]`, `totalCards`, `remaining`, `dayLabel`.

### `kb-inflight-board` (MC — mini board Doing/Review)
- (a) 2 colunas fixas (Doing/Review) com `.chip` por card (prioridade via `.chip.h/m/l`), sem interação.
- (b) `kanban.board-view` filtrado às colunas `doing`+`review` (subconjunto, versão compacta do Board completo).

### `kb-gate-list` (MC + Deploy)
- (a) Lista vertical `.gate` (dot + nome + status pill `pass/running/blocked`).
- (b) `kanban.gate-list` (`{gates}`) — em Deploy é o pipeline completo (5 gates: build+testes, manifest parity, consumer parity, reachability, value-source); em MC é um resumo (4 gates). Mesmo componente, filtro/quantidade diferente via prop.

### `kb-board` / `kb-board-column` / `kb-board-card`
- (a) `kb-board`: layout flex horizontal scrollável, uma `kb-board-column` por status. `kb-board-column`: header (nome + contagem `.n`), corpo scrollável de `kb-board-card`. `kb-board-card`: cid, título, footer (epic OU avatar+assignee), prioridade (borda esquerda), estado `sel` quando aberto no detail. Interação: click/Enter/Space abre `kb-card-detail` (evento `card-open` com `cardId`+`cardKey`).
- (b) `kanban.board-view` → `{Columns, ActiveSprint}`. Colunas reais do mockup: Backlog(14), Grooming(2), Ready(3), Doing(4), Review(4), Tested(1), Done(6).
- Props: `columns: BoardColumn[]`. Eventos: `card-open`, (futuro) `card-move` para drag-and-drop real (mockup só tem `cursor:grab` visual, sem DnD funcional implementado — **gap conhecido**, card `CD-2138 "Board drag-and-drop real"` no próprio backlog do mockup confirma que ainda não existe).

### `kb-card-detail`
- (a) Header (`dp-head`: id, título, meta pills status/prio/agent, botão fechar) + body 2 colunas (`dp-body`: esquerda=AC+scope doc+meta; direita=sub-board de cardtasks). Estado: `hidden` até um card ser selecionado; fecha ao clicar `.dp-close` (desseleciona o card no board).
- (b):
  - Acceptance criteria → `kanban.card-get` (campo criteria/AC, `IsGroomed`) — empty state: "Critérios aparecem quando o card é groomed (≥2, IsGroomed)."
  - Scope doc → `kanban.card-scope-doc` (markdown do vault) — empty state: "Sem scope doc anexado (ScopeDoc vazio)."
  - Meta (epic/sprint) → `kanban.card-get`; depends-on → `kanban.card-depends-on`; git state (committed/pushed/merged) → `kanban.card-git-state`; gates do card → `kanban.gate-list` (filtrado por card); tokens (actual/est + review loops) → domínio token (`token.card-report`) — mesma ressalva de endpoint do item Tokens acima, confirmar exposição real.
- Props: `cardId`. Eventos: `close`.

### `kb-scope-doc`
- (a) Renderizador de markdown simplificado (subset: `## heading→h4`, listas `-`/`1.`, inline `` `code` ``/`**bold**`, parágrafos) — replicar exatamente a função `mdToHtml` do mockup (linhas 583-592), não usar um parser markdown genérico completo (o contrato visual depende deste subset exato: só H2→h4, sem H1/H3, sem tabelas, sem blockquote). Cabeçalho de frontmatter (`.fm`) mostra `card/epic/status/type` inline separados por `·`.
- (b) Conteúdo vem de `kanban.card-scope-doc` (string markdown + frontmatter).

### `kb-card-meta` (metarow)
- (a) Linhas rotuladas (`mk`/`mv`): Epic·Sprint, Depends on, Git state (`.gitline` com 3 `.gstep` commit→push→merge, `on` quando true, hash do commit truncado), Gates (`.gate-mini` por gate: fase entre colchetes, nome, badges `required`/`auto`), Tokens (actual/est + N review loops).
- (b) Combinação de `kanban.card-get` + `kanban.card-depends-on` + `kanban.card-git-state` + `kanban.gate-list` + token domain (ver ressalva).

### `kb-task-subboard` / `kb-task-card`
- (a) 5 colunas fixas (draft/ready/doing/validated/integrated), cada uma com contagem e N `kb-task-card` (tid, utype badge, nome truncado ao último segmento de path, borda esquerda `done`/`wip`). Empty state global: "Nenhuma card-task decomposta (cardtask_decompose)." quando não há nenhuma task. Click abre `kb-task-contract` abaixo, com hint inicial "Clique numa card-task para ver o contrato completo...".
- (b) `cardtask.list` (`[{id,unit_name,status}]`) filtrado por `card_id`, agrupado por status. Evento: `task-select` (taskId).

### `kb-task-contract`
- (a) Header (id, utype badge, status badge reaproveitando cores `g-pass`/`g-run`) + campos (`tc-field`): Unit·módulo, Card summary, Preconditions (lista `›`), Acceptance criteria (lista `›`), Postconditions (lista `›`), Invariants ref (lista `›`, campo `inv` — presente no schema mas sem exemplo populado no mockup, portanto renderizar condicionalmente), Dependencies (inline `·`), Allowed tools (`.tok` chips), Worktree (path), Validation report (texto).
- (b) `cardtask.get` (contrato completo: `unit{type,name}`, `card_summary`, `preconditions`, `postconditions`, `invariants_ref`, `acceptance_criteria`, `dependencies`, `allowed_tools`, `status`, `validation_report`, `worktree`).

### `kb-sprint-cards-list` (Sprints)
- (a) `.rows`/`.erow` sem coluna de progresso (usa `<span></span>` vazio no lugar de `.eprog`) — pill de status por card.
- (b) `kanban.card-list` filtrado por `sprint_id` (ou `kanban.sprint-get` se já retornar a lista).

### `kb-epics-list`
- (a) `.rows`/`.erow` com `.eprog` (progress bar) + pill (`prog`/`back`/`done`/`appr`).
- (b) `kanban.epic-list`.

### `kb-roadmap-list`
- (a) mesma estrutura de `kb-epics-list`, semântica de release/item.
- (b) `roadmap.release-list` + `roadmap.item-list`.

### `kb-workspace-tree`
- (a) Lista plana com indentação visual para 1 nível de filho (`.wnode.child`, prefixo `└`) — o mockup só demonstra 2 níveis (workspace-pai → componente-filho, ex. acme-api → acme-web/demo-web); hierarquia mais profunda (memory: workspaces têm hierarquia recursiva) não está coberta pelo mockup — **gap**: se o domínio real suportar N níveis, o componente precisa generalizar a indentação (recursão), não travar em 1 nível fixo como o CSS sugere.
- (b) `workspace.list`/`workspace.info` — campos: nome, role (framework/orquestrador/componente/projeto/pesquisa), status dot, contagem agents, contagem cards, repo+branch+commit curto (`wrepo`, ex. "ado/dev · 54fb357").

### `kb-agent-identity-bar`
- (a) `.idbar`: dot + label "Sua identidade nesta UI" + valor (alias + kind badge) + meta à direita ("credencial bootstrapada pelo ukar-core (UDS) · inbox N").
- (b) Alias fixo por convenção: `MISSION-CONTROL-<workspace_id>` (confirmado no contexto da tarefa). Inbox count → **SEM ENDPOINT confirmado** (contagem de não-lidas agregada); mockup deriva de soma de `.unread` do roster, que por sua vez também não tem fonte de "unread" confirmada no backend (ver próximo componente).

### `kb-agent-roster`
- (a) `.fleet`/`.agent.arow` clicável (dot, id, kind, `.unread` badge OU `.task` quando sem não-lidas), seleciona e limpa o badge unread ao clicar.
- (b) `agent.roster`. Badge `.unread` → **SEM ENDPOINT confirmado**: não há campo de mensagens-não-lidas por agente documentado; teria que ser derivado client-side (contagem de mensagens `agent.receive` não vistas desde o último `agent-select`) — implementar como estado local da sessão da UI, não assumir que o backend persiste isso.

### `kb-agent-conversation`
- (a) `.conv`: lista de `.bubble` (recv à esquerda / sent à direita, com meta autor+hora), empty state "Selecione um agent..."/"Sem mensagens ainda. Inicie a conversa.", composer (textarea + botão Enviar, Enter=enviar/Shift+Enter=nova linha, disabled sem agente selecionado), nota de rodapé fixa explicando o transporte.
- (b) Envio → `agent.send` (payload assinado como `MISSION-CONTROL-<workspace>`, header `X-Ukar-Identity-Secret` sob enforce — replicar texto exato do `.env-note`, é informação de segurança real do produto). Recebimento → SSE `agent.receive` (`{payload,source}`). **Histórico de conversa** → SEM ENDPOINT de persistência confirmado: o mockup usa um objeto `CONV` hardcoded como se fosse histórico já carregado; no produto real, sem endpoint de histórico, a conversa deve ser construída a partir do stream de `agent.receive` a partir do momento em que a UI conecta (não há replay de mensagens antigas) — comunicar isso como limitação conhecida da v1, não fabricar histórico.
- Eventos: `send-message` (target, text).

### `kb-preflight-feed` (Deploy)
- (a) Reusa `kb-event-feed` genérico (ícone ✓/✕ na coluna tempo, tag `env`/`img`/`iam` usando cor de `.tag.deploy`, mensagem com bold).
- (b) `deploy.preflight` (bloqueios e checks: value-source, imagem publicada, service account/roles).

### `kb-health-probes`
- (a) Grid `auto-fill minmax(180px,1fr)` de `kb-probe-card` (dot + nome + métrica textual).
- (b) domínio **health** (EP-036): PostgreSQL, Ollama, ukar-core, UDS·A2A, Azure DevOps, Domain map — 6 probes confirmados no mockup. Métricas por probe (ex. "16.3 · pgvector · 4ms") são texto livre por probe, não um schema único — modelar como `{name, statusDot, metricText}`.

### `kb-soon-banner`
- (a) `.soon-tag` isolado, prop `label` (ex. "próxima onda · EP-115").
- (b) Nenhum — puramente decorativo/informativo.

---

## 5. Especificação de layout por web-component

### `kb-app-shell`
- **Na página**: raiz de toda a aplicação — `display:grid;grid-template-columns:216px 1fr;min-height:100vh` no host.
- **Interno**: `<aside>` flex column sticky (brand 60px / ws / nav flex:1 scrollável / side-foot) + `<main>` flex column (`kb-topbar` sticky + `<div class="content">` com o router-outlet). Estados: nenhum (sempre visível); item de nav ativo é estado derivado da rota.

### `kb-topbar`
- **Na página**: dentro de `<main>`, primeiro filho, `height:60px` sticky `top:0`.
- **Interno**: flex row (h1 + sub + spacer + vitals à direita). Estados: `core offline` deveria trocar o dot de `.vital` para `crit`/`warn` (não demonstrado no mockup, mas decorre do design system — dot states já existem).

### `kb-vitals`
- **Na página**: primeiro bloco de `.content` na MC, full-width.
- **Interno**: grid 5 colunas iguais (`repeat(5,1fr)`), gap `--sp-4`. Cada tile: label mono uppercase + valor grande (display font, 30px) + meta (11px) + barra opcional. Estados: loading = skeleton nos 5 tiles (valor "–"); erro = manter label, valor "—", meta "indisponível".

### `kb-fleet-panel` + `kb-activity-feed`
- **Na página**: `.grid2` (`minmax(0,1fr) minmax(0,1.15fr)`) — Agents à esquerda (fração menor), Atividade à direita (fração maior).
- **Interno kb-fleet-panel**: `kb-panel` com header "Agents"+contagem "N online · M offline"; corpo = `.fleet` (coluna, cada `.agent` = row com dot/id/kind badge/task truncado `max-width:44%`). Estados: empty = "Nenhum agente registrado."; loading = 3 rows skeleton.
- **Interno kb-activity-feed**: `kb-panel` com header "Atividade" + indicador live (`.rt` dot pulsante "ao vivo · SSE"); corpo = `.feed` (grid `auto auto 1fr auto` por linha: hora/tag/mensagem/marcador final). Estados: empty="Sem atividade recente."; reconectando SSE = trocar dot live→warn temporariamente.

### `kb-burndown-spark` + `kb-inflight-board` + `kb-gate-list` (grid3 da MC)
- **Na página**: `.grid3` (`1.3fr 1fr 1fr`) — Burndown (maior) / Em voo / Deploy gates.
- **Interno kb-burndown-spark**: `kb-panel`, corpo `.spark` (svg full-width 66px altura + `.legend` flex space-between). Estados: sem sprint ativo = empty "Nenhum sprint ativo".
- **Interno kb-inflight-board**: `kb-panel`, corpo `.mini-board` grid 2 colunas, cada uma com header (label+contagem) e `.chip` empilhados (borda esquerda = prioridade). Estados: coluna vazia = sem chips, mantém header com "0".
- **Interno kb-gate-list**: `kb-panel`, corpo `.gates` (coluna de `.gate`: dot + nome + status pill à direita). Estados: todos pass = ok; algum crit = considerar destaque do painel todo (não especificado no mockup — manter neutro).

### `kb-board`
- **Na página**: view Board, único filho principal de `.content` acima do detail.
- **Interno**: `.board` flex row `overflow-x:auto`; cada `kb-board-column` = `flex:0 0 210px`, `max-height:72vh`, header sticky dentro da coluna + corpo scrollável vertical (`.bcol-b`). `kb-board-card`: padding `--sp-3`, borda esquerda de prioridade, cid mono pequeno, título 12px, footer (epic tag OU avatar+assignee). Estados: coluna vazia = corpo sem cards (sem placeholder explícito no mockup — manter em branco, é aceitável); loading = skeleton de 2-3 cards por coluna.

### `kb-card-detail`
- **Na página**: `margin-top:24px` logo abaixo de `.board`, dentro da mesma view (não é modal/overlay — é inline, empurra o scroll da página). `hidden` até seleção.
- **Interno**: header (`dp-head`, flex, botão fechar `margin-left:auto`) + body grid 2 colunas (`1fr 1.4fr`, coluna direita maior = sub-board). Coluna esquerda empilha 3 blocos rotulados (AC / Scope doc / Card meta) com `margin-top:20px` entre eles. Em `max-width:960px`: colunas viram 1 (empilhadas, borda muda de lateral para superior) e sub-board vira 2 colunas em vez de 5.
- Estados: sem dados de detail (`card.dataset.key` sem entrada em DETAIL) → todos os sub-blocos em empty-state (AC: "Critérios aparecem quando..."; scope: "Sem scope doc..."; sub-board: "Nenhuma card-task decomposta...").

### `kb-scope-doc`
- **Na página**: dentro da coluna esquerda de `kb-card-detail`, sob o label "Scope doc · <path>".
- **Interno**: container `max-height:280px;overflow:auto` com frontmatter (`.fm`, flex-wrap, separado por `·`) + markdown renderizado (h4 accent, p, li com indent 16px, code inline).

### `kb-task-subboard`
- **Na página**: coluna direita de `kb-card-detail`, sob label "Card-tasks · sub-board (draft → ready → doing → validated → integrated)".
- **Interno**: grid 5 colunas iguais (`repeat(5,1fr)`, gap `--sp-2`); cada `.stcol` tem `min-height:78px`, header (label+contagem) + `kb-task-card`s empilhados. `kb-task-contract` renderiza LOGO ABAIXO do subboard (mesma coluna, `margin-top:16px`), inicialmente oculto com hint textual.

### `kb-task-contract`
- **Na página**: mesma coluna do subboard, aparece/expande ao selecionar uma task.
- **Interno**: bloco único com header (id+utype+status) e campos empilhados (`margin-bottom:12px` cada), listas com marcador `›` em accent, chips de tools inline-block com wrap.

### `kb-stats-row` / `kb-stat-tile` (genérico — MC e Sprints)
- **Na página**: MC usa 5 colunas full-width no topo; Sprints usa 4 colunas full-width no topo. Prop `columns` controla `grid-template-columns:repeat(N,1fr)`.
- **Interno de kb-stat-tile**: padding `16px 20px`, label mono uppercase+dot opcional, valor 30px display font (+ unidade pequena opcional via `<small>`), meta 11px (com span `.up`/`.dn` coloridos opcionais), barra opcional.

### `kb-sprint-cards-list` / `kb-epics-list` / `kb-roadmap-list` (genérico `kb-row-item`)
- **Na página**: cada um dentro de um `kb-panel` único, full-width, view própria.
- **Interno**: `.rows` coluna; cada `.erow` grid `auto 1fr auto auto` (id mono / título / progress-bar-ou-vazio / pill). Estados: lista vazia = `kb-panel` com corpo "Nenhum item.".

### `kb-workspace-tree`
- **Na página**: `kb-panel` único, full-width, view Workspaces.
- **Interno**: `.wtree` coluna; `.wnode` grid `1fr auto auto auto` (nome+role / agents / cards / repo); `.wnode.child` com `padding-left:32px` e prefixo `└`.

### `kb-agent-identity-bar` + `kb-agent-roster` + `kb-agent-conversation`
- **Na página**: identity-bar full-width no topo da view Agents; abaixo, `.grid2` (roster à esquerda, conversa à direita, frações iguais-ish `1fr 1.15fr` como o padrão grid2 global).
- **Interno kb-agent-identity-bar**: `.idbar` flex row, borda esquerda accent 2px, dot + texto (label+valor) + meta à direita.
- **Interno kb-agent-roster**: `kb-panel` header "Roster"+contagem; corpo `.fleet` de botões `.arow` (dot/id/kind/unread-ou-task); seleção = `background:accent-glow` + `box-shadow:inset 2px 0 accent`.
- **Interno kb-agent-conversation**: `kb-panel` header "Conversa · <agent>" + indicador live; corpo `.conv` (min-height 340px): `.msgs` scrollável flex-column (empty-state centralizado) + `.composer` (textarea flex + botão) + `.env-note` rodapé fixo. Estados: sem agente selecionado = composer/botão `disabled`, placeholder "Selecione um agent…"; com agente = habilitado, placeholder "Mensagem para `<agent>`…".

### `kb-preflight-feed` (Deploy) + `kb-health-probes` (Health)
- **Na página Deploy**: `kb-soon-banner` acima do `.grid2` (Pipeline `kb-gate-list` à esquerda / Preflight `kb-event-feed` à direita).
- **Na página Health**: `kb-soon-banner` acima de `.hgrid` (grid `auto-fill minmax(180px,1fr)` de `kb-probe-card`, wrap responsivo natural sem breakpoint dedicado).
- **Interno kb-probe-card**: padding 16px, header (dot+nome), métrica mono abaixo (11px, cor muted).

---

## 6. Ordem de implementação sugerida

1. **Design-system base** (`styles/shared.ts`): tokens `:root`+light override, reset, `.dot`, `.panel`/`.panel-h` (componente `kb-panel`), `.stats`/`.stat`/`.bar` (`kb-stat-tile`/`kb-stats-row`), `.rows`/`.erow`/`.pill` (`kb-row-item`), `.gates`/`.gate` (`kb-gate-list`), `.feed`/`.ev`/`.tag` (`kb-event-feed`), `.grid2`/`.grid3`/`.content`, `.soon-tag` (`kb-soon-banner`). Sem isso nada mais renderiza fiel.
2. **Shell**: `kb-app-shell` (sidebar+nav+brand+ws+side-foot) + `kb-topbar` + roteamento entre as 9 views (mesmo que views ainda sejam placeholders vazios nesta fase) — permite navegar e validar fidelidade do shell isoladamente antes de qualquer dado real.
3. **Board + Card Detail** (o fluxo mais complexo e mais citado como ponto de infidelidade em tentativas anteriores): `kb-board`→`kb-board-column`→`kb-board-card`, depois `kb-card-detail` com todos os filhos (`kb-acceptance-criteria`, `kb-scope-doc`, `kb-card-meta`, `kb-task-subboard`→`kb-task-card`, `kb-task-contract`). Fazer isso cedo pois valida os componentes genéricos (`kb-panel`, `.pill`, `.tok`) sob o maior stress de dados aninhados.
4. **Mission Control**: `kb-vitals`, `kb-fleet-panel`, `kb-activity-feed`, `kb-burndown-spark`, `kb-inflight-board` — reusa quase tudo do passo 1 e 3 (burndown reaparece em Sprints, gate-list reaparece em Deploy).
5. **Demais views de dados simples**: Sprints (`kb-sprint-cards-list` + reuso de `kb-burndown-spark`/`kb-stats-row`), Epics (`kb-epics-list`), Roadmap (`kb-roadmap-list`), Workspaces (`kb-workspace-tree`) — todas reusam `kb-row-item`/`kb-panel`, baixo risco.
6. **Deploy + Health**: `kb-preflight-feed` (reusa `kb-event-feed`), `kb-health-probes` — dependem de domínios que o próprio mockup sinaliza como "próxima onda"; correto deixar por último mesmo com endpoints reais disponíveis, pois são os de menor uso imediato.
7. **Agents / A2A** (por último, como indicado no briefing — maior superfície de decisões em aberto: unread count sem endpoint, histórico de conversa sem persistência confirmada): `kb-agent-identity-bar`, `kb-agent-roster`, `kb-agent-conversation`, com SSE de `agent.receive` + `agent.send`.

**Dependências cruzadas a respeitar:**
- `kb-burndown-spark` e `kb-gate-list` são usados em 2 lugares cada (MC+Sprints; MC+Deploy) — implementar como componente genuinamente reusável desde o passo 3/4, não duplicar depois.
- `kb-agent-roster`/`kb-fleet-panel` compartilham a classe `.agent`/`.kind` mas têm interatividade diferente — não tentar forçar um único componente para os dois; são dois componentes que compartilham apenas CSS de `shared.ts`.
- Serviço/store de contadores do shell (badges de nav + vitals do topbar) deve ser implementado uma vez (passo 2, como stub; dados reais no passo 4+) e consumido por `kb-app-shell` e `kb-topbar` — evitar 2 pollers independentes para o mesmo dado.
