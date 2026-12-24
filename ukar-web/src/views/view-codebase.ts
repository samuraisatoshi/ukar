import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import cytoscape from 'cytoscape'
import { sharedStyles } from '../styles/shared'
import { fetchCodebaseGraph, type GraphData, type GraphNode } from '../api/codebase'
import '../components/kb-domainmap-wizard'

type Layer = 'domain' | 'app' | 'infra' | 'api' | 'web' | 'other'
const LAYER_COLOR: Record<Layer, string> = {
  domain: '#b78cf0', app: '#35c48a', infra: '#e0a458', api: '#e5736b', web: '#6ea8fe', other: '#7f8792',
}
const EDGE_COLOR: Record<string, string> = {
  calls: '#6b7280', imports: '#6ea8fe', implements: '#b78cf0', embeds: '#4cc3c7', references: '#5b616b',
}
function layerOf(pkg: string): Layer {
  if (/(^|\/)domain(\/|$)/.test(pkg)) return 'domain'
  if (/httpapi|handler|webui/.test(pkg)) return 'api'
  if (/(^|\/)infra(\/|$)/.test(pkg)) return 'infra'
  if (/(^|\/)app(\/|$)|(^|\/)cmd(\/|$)/.test(pkg)) return 'app'
  if (/ukar-web|ukar-mcp|viewer|(^|\/)web(\/|$)/.test(pkg)) return 'web'
  return 'other'
}
function langOf(pkg: string): 'go' | 'ts' { return /ukar-web|ukar-mcp|viewer/.test(pkg) ? 'ts' : 'go' }
/** Repo-relative path for display (strips the absolute prefix). */
function relPath(pkg: string): string {
  const m = pkg.match(/(internal|ukar-web|ukar-mcp|viewer|cmd|packaging|scripts)\/.*$/)
  return m ? m[0] : pkg.replace(/^.*\//, '')
}
function readNum(k: string, d: number): number {
  try { const v = localStorage.getItem(k); return v ? Math.max(140, Math.min(560, +v)) : d } catch { return d }
}

/**
 * Codebase/Architecture view — navigable package graph of the domain map with a
 * collapsible/resizable property sidebar. Renderer stays sized to the container
 * (ResizeObserver + cy.resize) so node hit-testing is reliable in shadow DOM.
 */
@customElement('view-codebase')
export class ViewCodebase extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; height: 100%; }
      .wrap { display: grid; height: 100%; min-height: 520px; position: relative; }
      @media (max-width: 900px) { .wrap { grid-template-columns: 1fr !important; grid-template-rows: auto 56vh auto; } }
      .rail, .side { background: var(--panel, #0d0f13); overflow: auto; position: relative; }
      .rail { border-right: 1px solid var(--border-dim, #1c1f24); padding: 14px; display: flex; flex-direction: column; gap: 18px; }
      .side { border-left: 1px solid var(--border-dim, #1c1f24); }
      .collapsed { width: 0 !important; min-width: 0; padding: 0; border: 0; overflow: hidden; }
      .phead { display: flex; align-items: center; justify-content: space-between; }
      .phead h4 { font-family: var(--font-mono, monospace); font-size: 10px; letter-spacing: 1px; text-transform: uppercase; color: var(--text-muted, #868d97); margin: 0; }
      .xbtn { background: none; border: 0; color: var(--text-muted, #868d97); cursor: pointer; font-size: 14px; padding: 2px 6px; border-radius: 6px; }
      .xbtn:hover { background: var(--bg-elev, #121519); color: var(--text, #e7e8ec); }
      .reopen { position: absolute; top: 10px; z-index: 12; background: var(--bg-elev, #121519); border: 1px solid var(--border, #2a2e35); color: var(--text-secondary, #cfd3d9); width: 22px; height: 30px; border-radius: 7px; cursor: pointer; }
      .reopen.l { left: 6px; } .reopen.r { right: 6px; }
      .rz { position: absolute; top: 0; bottom: 0; width: 7px; cursor: col-resize; z-index: 11; }
      .rz:hover, .rz.active { background: linear-gradient(90deg, transparent, var(--accent, #35c48a), transparent); }
      .rz.l { left: -3px; } .rz.r { right: -3px; }
      .rail h4 { font-family: var(--font-mono, monospace); font-size: 10px; letter-spacing: 1px; text-transform: uppercase; color: var(--text-muted, #868d97); margin: 0 0 8px; }
      .chips { display: flex; flex-wrap: wrap; gap: 6px; }
      .chip { font-family: var(--font-mono, monospace); font-size: 11px; padding: 4px 9px; border-radius: 20px; border: 1px solid var(--border, #2a2e35); color: var(--text-secondary, #cfd3d9); cursor: pointer; display: inline-flex; gap: 6px; align-items: center; user-select: none; }
      .chip .dot { width: 8px; height: 8px; border-radius: 50%; }
      .chip.off { opacity: .38; }
      .canvas { position: relative; min-height: 56vh; background: radial-gradient(900px 500px at 55% -10%, rgba(53,196,138,.05), transparent 60%); }
      #cy { position: absolute; inset: 0; }
      .toolbar { position: absolute; top: 10px; left: 10px; right: 10px; z-index: 6; display: flex; gap: 8px; }
      .toolbar input { flex: 1; background: var(--bg-elev, #121519); border: 1px solid var(--border, #2a2e35); color: var(--text, #e7e8ec); border-radius: 8px; padding: 8px 11px; font-size: 13px; outline: none; }
      .ctrls { position: absolute; left: 10px; bottom: 10px; display: flex; gap: 7px; z-index: 6; flex-wrap: wrap; }
      .ctrls button { background: var(--bg-elev, #121519); border: 1px solid var(--border, #2a2e35); color: var(--text-secondary, #cfd3d9); font-family: var(--font-mono, monospace); font-size: 11px; padding: 6px 10px; border-radius: 7px; cursor: pointer; }
      .ctrls button:hover { border-color: var(--accent, #35c48a); }
      .empty { padding: 36px 20px; color: var(--text-muted, #868d97); text-align: center; font-size: 13px; }
      .sh { padding: 14px 16px; border-bottom: 1px solid var(--border-dim, #1c1f24); }
      .sh h3 { font-family: var(--font-display, sans-serif); margin: 6px 0 2px; font-size: 15px; word-break: break-word; }
      .sh .fqn { font-family: var(--font-mono, monospace); font-size: 10.5px; color: var(--text-muted, #868d97); word-break: break-all; }
      .badge { font-family: var(--font-mono, monospace); font-size: 10px; text-transform: uppercase; padding: 2px 7px; border-radius: 5px; border: 1px solid var(--border, #2a2e35); color: var(--text-secondary, #cfd3d9); }
      .sec { padding: 12px 16px; border-bottom: 1px solid var(--border-dim, #1c1f24); }
      .sec h5 { font-family: var(--font-mono, monospace); font-size: 10px; letter-spacing: 1px; text-transform: uppercase; color: var(--text-muted, #868d97); margin: 0 0 9px; display: flex; justify-content: space-between; }
      dl { display: grid; grid-template-columns: 78px 1fr; gap: 4px 10px; margin: 0; }
      dt { color: var(--text-muted, #868d97); font-family: var(--font-mono, monospace); font-size: 11px; }
      dd { margin: 0; font-family: var(--font-mono, monospace); font-size: 11.5px; color: var(--text-secondary, #cfd3d9); word-break: break-word; }
      .rel { display: flex; flex-direction: column; gap: 3px; }
      .rrow { display: flex; gap: 8px; align-items: center; font-size: 12px; padding: 3px 5px; border-radius: 5px; cursor: pointer; }
      .rrow:hover { background: var(--bg-elev, #121519); }
      .rc { font-family: var(--font-mono, monospace); font-size: 11px; min-width: 20px; text-align: center; border-radius: 4px; color: #07080a; padding: 0 3px; }
      .rn { font-family: var(--font-mono, monospace); font-size: 11px; color: var(--text-secondary, #cfd3d9); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      .rk { font-family: var(--font-mono, monospace); font-size: 10px; color: var(--text-muted, #868d97); margin-left: auto; }
      .cards, .commits { display: flex; flex-direction: column; gap: 6px; }
      .cardchip { padding: 6px 8px; background: var(--bg-elev, #121519); border: 1px solid var(--border-dim, #1c1f24); border-radius: 6px; font-size: 12px; }
      .cardchip code { font-family: var(--font-mono, monospace); font-size: 10px; color: var(--accent, #35c48a); }
      .cardchip .t { color: var(--text-secondary, #cfd3d9); }
      .commit { display: flex; gap: 8px; font-size: 11.5px; }
      .commit .sha { font-family: var(--font-mono, monospace); color: #e5b765; }
      .commit .msg { color: var(--text-secondary, #cfd3d9); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      .acts { display: flex; flex-wrap: wrap; gap: 6px; padding: 12px 16px; }
      .acts button { background: var(--bg-elev, #121519); border: 1px solid var(--border, #2a2e35); color: var(--text-secondary, #cfd3d9); font-family: var(--font-mono, monospace); font-size: 11px; padding: 6px 9px; border-radius: 7px; cursor: pointer; }
      .overlay { position: absolute; inset: 0; display: grid; place-items: center; color: var(--text-muted, #868d97); font-size: 13px; z-index: 7; pointer-events: none; }
      .overlay button { margin-left: 8px; pointer-events: auto; background: none; border: 1px solid var(--border, #2a2e35); color: var(--text-secondary, #cfd3d9); border-radius: 6px; padding: 3px 10px; cursor: pointer; font-family: var(--font-mono, monospace); }
    `,
  ]

  @state() private _loading = true
  @state() private _error = ''
  @state() private _data?: GraphData
  @state() private _sel?: GraphNode
  @state() private _offLayers = new Set<string>()
  @state() private _offLangs = new Set<string>()
  @state() private _leftOpen = true
  @state() private _rightOpen = true
  @state() private _wizardOpen = false
  @state() private _leftW = readNum('cb-leftW', 220)
  @state() private _rightW = readNum('cb-rightW', 330)
  private _cy?: cytoscape.Core
  private _ro?: ResizeObserver
  private _drag: null | 'l' | 'r' = null
  private _rect?: DOMRect

  connectedCallback(): void { super.connectedCallback(); void this._load() }
  disconnectedCallback(): void { super.disconnectedCallback(); this._ro?.disconnect(); this._cy?.destroy(); this._cy = undefined }

  updated(changed: Map<string, unknown>): void {
    if (changed.has('_leftW') || changed.has('_rightW') || changed.has('_leftOpen') || changed.has('_rightOpen')) {
      requestAnimationFrame(() => this._cy?.resize())
    }
  }

  private async _load(): Promise<void> {
    this._loading = true; this._error = ''
    try { this._data = await fetchCodebaseGraph() }
    catch (e) { this._error = e instanceof Error ? e.message : 'failed to load graph' }
    finally { this._loading = false; await this.updateComplete; if (this._data && !this._error) this._initCy() }
  }

  private _initCy(): void {
    const host = this.renderRoot.querySelector('#cy') as HTMLElement | null
    if (!host || !this._data) return
    this._cy?.destroy()
    const d = this._data
    const cy = cytoscape({
      container: host,
      elements: [
        ...d.nodes.map(n => ({ data: { id: n.id, label: n.label, count: n.count, layer: layerOf(n.pkg), lang: langOf(n.pkg) } })),
        ...d.edges.map(e => ({ data: { id: e.source + '->' + e.target, source: e.source, target: e.target, kind: e.kind, weight: e.weight } })),
      ],
      style: [
        { selector: 'node', style: {
          'background-color': (el: cytoscape.NodeSingular) => LAYER_COLOR[el.data('layer') as Layer] || '#888',
          label: 'data(label)', color: '#e7e8ec', 'font-family': 'monospace', 'font-size': 9,
          'text-valign': 'bottom', 'text-margin-y': 4, 'text-max-width': '120px',
          width: (el: cytoscape.NodeSingular) => 18 + Math.sqrt(el.data('count') as number) * 2.4,
          height: (el: cytoscape.NodeSingular) => 18 + Math.sqrt(el.data('count') as number) * 2.4,
          'border-width': 1.4, 'border-color': 'rgba(255,255,255,.16)',
        } },
        { selector: 'node:selected', style: { 'border-color': '#35c48a', 'border-width': 3 } },
        { selector: 'node:active', style: { 'overlay-opacity': 0.1, 'overlay-color': '#35c48a' } },
        { selector: 'edge', style: {
          width: (el: cytoscape.EdgeSingular) => 1 + Math.sqrt(el.data('weight') as number) * 0.5,
          'line-color': (el: cytoscape.EdgeSingular) => EDGE_COLOR[el.data('kind') as string] || '#666',
          'line-style': (el: cytoscape.EdgeSingular) => (el.data('kind') === 'imports' ? 'dashed' : el.data('kind') === 'references' ? 'dotted' : 'solid'),
          'curve-style': 'bezier', 'target-arrow-shape': 'triangle',
          'target-arrow-color': (el: cytoscape.EdgeSingular) => EDGE_COLOR[el.data('kind') as string] || '#666',
          'arrow-scale': 0.7, opacity: 0.5,
        } },
        { selector: '.dim', style: { opacity: 0.07 } },
        { selector: '.hl', style: { opacity: 1 } },
      ],
      layout: { name: 'cose', animate: false, padding: 36, nodeRepulsion: () => 11000, idealEdgeLength: () => 120, componentSpacing: 120 } as cytoscape.LayoutOptions,
      wheelSensitivity: 0.25,
      boxSelectionEnabled: false,
    })
    cy.on('tap', 'node', (e: cytoscape.EventObject) => { this._sel = d.nodes.find(n => n.id === e.target.id()); this._highlight(e.target.id()) })
    cy.on('tap', (e: cytoscape.EventObject) => { if (e.target === cy) { cy.elements().removeClass('dim hl'); cy.$(':selected').unselect() } })
    this._cy = cy
    this._applyFilters()
    // Keep the renderer's dimensions in sync with the real container — the fix for
    // shadow-DOM hit-test desync (clicks landing off-node until a manual resize).
    this._ro?.disconnect()
    this._ro = new ResizeObserver(() => this._cy?.resize())
    this._ro.observe(host)
    requestAnimationFrame(() => { cy.resize(); cy.fit(undefined, 36) })
  }

  private _highlight(id: string): void {
    const cy = this._cy; if (!cy) return
    cy.elements().removeClass('hl').addClass('dim')
    cy.$id(id).closedNeighborhood().removeClass('dim').addClass('hl')
  }
  private _reachable(id: string): Set<string> {
    const seen = new Set([id]); const st = [id]; const es = this._data?.edges ?? []
    while (st.length) { const c = st.pop() as string
      es.forEach(e => { if (e.source === c && !seen.has(e.target)) { seen.add(e.target); st.push(e.target) }
                        if (e.target === c && !seen.has(e.source)) { seen.add(e.source); st.push(e.source) } }) }
    return seen
  }
  private _impact(): void {
    const cy = this._cy; const sel = this._sel; if (!cy || !sel) return
    const set = this._reachable(sel.id)
    cy.elements().removeClass('hl').addClass('dim')
    cy.nodes().forEach(n => { if (set.has(n.id())) n.removeClass('dim').addClass('hl') })
    cy.edges().forEach(e => { if (set.has(e.data('source')) && set.has(e.data('target'))) e.removeClass('dim').addClass('hl') })
  }
  private _applyFilters(): void {
    const cy = this._cy; if (!cy) return
    cy.nodes().forEach(n => {
      const hide = this._offLayers.has(n.data('layer') as string) || this._offLangs.has(n.data('lang') as string)
      n.style('display', hide ? 'none' : 'element')
    })
  }
  private _toggle(set: Set<string>, key: string): void { set.has(key) ? set.delete(key) : set.add(key); this.requestUpdate(); this._applyFilters() }
  private _focus(id: string): void {
    const cy = this._cy; if (!cy) return
    const n = cy.$id(id); cy.$(':selected').unselect(); n.select()
    cy.animate({ center: { eles: n }, zoom: Math.max(cy.zoom(), 1.1) }, { duration: 240 })
    this._sel = this._data?.nodes.find(x => x.id === id); this._highlight(id)
  }
  private _rels(id: string) {
    const es = this._data?.edges ?? []
    return { out: es.filter(e => e.source === id).map(e => ({ t: e.target, k: e.kind })), inc: es.filter(e => e.target === id).map(e => ({ t: e.source, k: e.kind })) }
  }
  private _label(id: string): string { return this._data?.nodes.find(n => n.id === id)?.label ?? id }

  private _startDrag(side: 'l' | 'r', e: PointerEvent): void {
    this._drag = side; this._rect = this.getBoundingClientRect()
    ;(e.target as HTMLElement).setPointerCapture(e.pointerId); e.preventDefault()
  }
  private _onDrag(e: PointerEvent): void {
    if (!this._drag || !this._rect) return
    if (this._drag === 'l') this._leftW = Math.max(160, Math.min(440, e.clientX - this._rect.left))
    else this._rightW = Math.max(220, Math.min(560, this._rect.right - e.clientX))
  }
  private _endDrag(): void {
    if (!this._drag) return
    try { localStorage.setItem('cb-leftW', String(this._leftW)); localStorage.setItem('cb-rightW', String(this._rightW)) } catch { /* ignore */ }
    this._drag = null
  }

  private _sidebar(): TemplateResult {
    const n = this._sel
    if (!n) return html`<div class="empty">Select a package in the graph to inspect identity, relations, impact, versions, and cards that touched this code.</div>`
    const r = this._rels(n.id); const commits = n.git?.commits ?? []; const docs = n.docs ?? []; const layer = layerOf(n.pkg)
    return html`
      <div class="sh">
        <div class="phead"><div></div><button class="xbtn" title="collapse" @click=${() => { this._rightOpen = false }}>⟩</button></div>
        <span class="badge" style="color:${LAYER_COLOR[layer]};border-color:${LAYER_COLOR[layer]}">${layer}</span>
        <span class="badge">package</span><span class="badge">${langOf(n.pkg).toUpperCase()}</span>
        <h3>${n.label}</h3>
        <div class="fqn">${relPath(n.pkg)}</div>
      </div>
      <div class="sec"><h5>Identity</h5>
        <dl><dt>entities</dt><dd>${n.count}</dd><dt>layer</dt><dd>${layer}</dd></dl></div>
      <div class="sec"><h5>Relations <span>${r.out.length} out · ${r.inc.length} in</span></h5>
        <div class="rel">
          ${r.out.map(x => html`<div class="rrow" @click=${() => this._focus(x.t)}><span class="rc" style="background:#35c48a">→</span><span class="rn" title=${x.t}>${this._label(x.t)}</span><span class="rk">${x.k}</span></div>`)}
          ${r.inc.map(x => html`<div class="rrow" @click=${() => this._focus(x.t)}><span class="rc" style="background:#6ea8fe">←</span><span class="rn" title=${x.t}>${this._label(x.t)}</span><span class="rk">${x.k}</span></div>`)}
          ${!r.out.length && !r.inc.length ? html`<div class="rk">no cross-package relations</div>` : ''}
        </div></div>
      <div class="sec"><h5>Impact</h5>
        <dl><dt>dependents</dt><dd>${r.inc.length} direct</dd><dt>radius</dt><dd>${this._reachable(n.id).size - 1} packages</dd><dt>fan in/out</dt><dd>${r.inc.length} / ${r.out.length}</dd></dl></div>
      <div class="sec"><h5>Versions (git) ${n.git?.omitted ? html`<span>+${n.git.omitted}</span>` : ''}</h5>
        <div class="commits">${commits.length ? commits.slice(0, 6).map(c => html`<div class="commit"><span class="sha">${(c.hash || '').slice(0, 7)}</span><span class="msg" title=${c.message}>${c.message}</span></div>`) : html`<div class="rk">no recent history</div>`}</div></div>
      <div class="sec"><h5>Cards that touched this code ${n.docs_omitted ? html`<span>+${n.docs_omitted}</span>` : ''}</h5>
        <div class="cards">${docs.length ? docs.slice(0, 8).map(dc => html`<div class="cardchip"><code>${dc.id}</code> <span class="t">${dc.title}</span></div>`) : html`<div class="rk">no correlated cards</div>`}</div></div>
      <div class="acts">
        <button @click=${() => this._impact()}>◎ Blast radius</button>
        <button @click=${() => { this._cy?.elements().removeClass('dim hl'); this._highlight(n.id) }}>↺ Neighborhood</button>
      </div>`
  }

  render(): TemplateResult {
    const layers: Layer[] = ['domain', 'app', 'infra', 'api', 'web', 'other']
    const cols = `${this._leftOpen ? this._leftW + 'px' : '0'} 1fr ${this._rightOpen ? this._rightW + 'px' : '0'}`
    return html`
      <div class="wrap" style="grid-template-columns:${cols}"
           @pointermove=${(e: PointerEvent) => this._onDrag(e)} @pointerup=${() => this._endDrag()} @pointercancel=${() => this._endDrag()}>
        <aside class="rail ${this._leftOpen ? '' : 'collapsed'}">
          <div class="phead"><h4>Filters</h4><button class="xbtn" title="collapse" @click=${() => { this._leftOpen = false }}>⟨</button></div>
          <div><h4>Layer</h4><div class="chips">
            ${layers.map(l => html`<span class="chip ${this._offLayers.has(l) ? 'off' : ''}" @click=${() => this._toggle(this._offLayers, l)}><span class="dot" style="background:${LAYER_COLOR[l]}"></span>${l}</span>`)}
          </div></div>
          <div><h4>Language</h4><div class="chips">
            ${(['go', 'ts'] as const).map(lg => html`<span class="chip ${this._offLangs.has(lg) ? 'off' : ''}" @click=${() => this._toggle(this._offLangs, lg)}><span class="dot" style="background:${lg === 'go' ? '#4cc3c7' : '#6ea8fe'}"></span>${lg.toUpperCase()}</span>`)}
          </div></div>
          <div><h4>Relations</h4><div class="chips" style="flex-direction:column;align-items:flex-start;gap:5px">
            ${Object.keys(EDGE_COLOR).map(k => html`<span style="font-family:var(--font-mono,monospace);font-size:11px;color:var(--text-secondary,#cfd3d9);display:flex;gap:7px;align-items:center"><span style="width:16px;border-top:2px ${k === 'imports' ? 'dashed' : k === 'references' ? 'dotted' : 'solid'} ${EDGE_COLOR[k]}"></span>${k}</span>`)}
          </div></div>
        </aside>

        <main class="canvas">
          <div class="toolbar"><input placeholder="Search package…" @input=${(e: InputEvent) => this._onSearch((e.target as HTMLInputElement).value)}></div>
          <div id="cy"></div>
          ${this._loading ? html`<div class="overlay">Loading domain map graph…</div>` : ''}
          ${this._error ? html`<div class="overlay">${this._error}<button @click=${() => this._load()}>try again</button></div>` : ''}
          ${!this._loading && !this._error && this._data && this._data.nodes.length === 0 && !this._wizardOpen
            ? html`<div class="overlay" style="flex-direction:column;gap:12px;text-align:center">
                <div>No domain map for this workspace.</div>
                <button @click=${() => { this._wizardOpen = true }}>✨ Generate domain map</button>
              </div>`
            : ''}
          ${!this._leftOpen ? html`<button class="reopen l" title="filters" @click=${() => { this._leftOpen = true }}>⟩</button>` : ''}
          ${!this._rightOpen ? html`<button class="reopen r" title="properties" @click=${() => { this._rightOpen = true }}>⟨</button>` : ''}
          ${this._leftOpen ? html`<div class="rz l" @pointerdown=${(e: PointerEvent) => this._startDrag('l', e)}></div>` : ''}
          ${this._rightOpen ? html`<div class="rz r" @pointerdown=${(e: PointerEvent) => this._startDrag('r', e)}></div>` : ''}
          <div class="ctrls">
            <button @click=${() => this._cy?.animate({ fit: { eles: this._cy.elements(), padding: 36 } }, { duration: 240 })}>⤢ Fit</button>
            <button @click=${() => this._impact()}>◎ Impact</button>
            <button @click=${() => { this._cy?.elements().removeClass('dim hl'); this._cy?.$(':selected').unselect(); this._sel = undefined }}>↺ Clear</button>
            <button @click=${() => { this._wizardOpen = true }}>⚙ Roots</button>
          </div>
        </main>

        <aside class="side ${this._rightOpen ? '' : 'collapsed'}">${this._sidebar()}</aside>
        ${this._wizardOpen
          ? html`<kb-domainmap-wizard
              @close=${() => { this._wizardOpen = false }}
              @done=${() => { this._wizardOpen = false; void this._load() }}></kb-domainmap-wizard>`
          : ''}
      </div>`
  }

  private _onSearch(v: string): void {
    const q = v.trim().toLowerCase(); const cy = this._cy; if (!cy) return
    if (!q) { this._applyFilters(); return }
    const hit = this._data?.nodes.find(n => (n.label + ' ' + n.pkg).toLowerCase().includes(q))
    if (hit) this._focus(hit.id)
  }
}

declare global {
  interface HTMLElementTagNameMap { 'view-codebase': ViewCodebase }
}
