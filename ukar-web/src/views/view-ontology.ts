import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import cytoscape, { type Core, type ElementDefinition } from 'cytoscape'
import { fetchOntologyGraph, type OntologyEdge, type OntologyNode } from '../api/ontology'

const KIND_COLORS: Record<string, string> = {
  objective: '#2563eb',
  problem: '#dc2626',
  capability: '#0891b2',
  business_rule: '#d97706',
  invariant: '#7c3aed',
  decision: '#16a34a',
  constraint: '#4b5563',
  code_entity: '#334155',
}

@customElement('view-ontology')
export class ViewOntology extends LitElement {
  static styles = css`
    :host { display: block; padding: 16px; color: var(--fg, #e2e8f0); }
    .toolbar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-bottom: 12px; }
    .pill {
      padding: 4px 10px; border-radius: 999px; font-size: 12px; cursor: pointer;
      border: 1px solid rgba(148,163,184,0.3); background: transparent; color: inherit;
    }
    .pill.active { background: #2563eb; border-color: #2563eb; color: #fff; }
    .layout { display: grid; grid-template-columns: 1fr 320px; gap: 12px; }
    .graph { height: 460px; border: 1px solid rgba(148,163,184,0.25); border-radius: 8px; background: #0f172a; }
    .panel { border: 1px solid rgba(148,163,184,0.25); border-radius: 8px; padding: 12px; background: rgba(15,23,42,0.65); }
    .title { font-weight: 600; font-size: 14px; margin-bottom: 6px; }
    .meta { font-size: 12px; opacity: 0.85; line-height: 1.5; }
    table { width: 100%; border-collapse: collapse; margin-top: 12px; font-size: 12px; }
    th, td { text-align: left; padding: 6px 8px; border-bottom: 1px solid rgba(148,163,184,0.2); }
    .error { color: #f87171; font-size: 13px; margin: 8px 0; }
    .badge { display: inline-block; padding: 2px 6px; border-radius: 4px; font-size: 11px; background: #7f1d1d; color: #fecaca; }
    @media (max-width: 960px) { .layout { grid-template-columns: 1fr; } }
  `

  @state() private _nodes: OntologyNode[] = []
  @state() private _edges: OntologyEdge[] = []
  @state() private _drifted: OntologyEdge[] = []
  @state() private _filterKind = 'all'
  @state() private _selected: OntologyNode | null = null
  @state() private _loading = false
  @state() private _error = ''

  private _cy: Core | null = null

  connectedCallback(): void {
    super.connectedCallback()
    void this._load()
  }

  disconnectedCallback(): void {
    super.disconnectedCallback()
    this._cy?.destroy()
    this._cy = null
  }

  private async _load(): Promise<void> {
    this._loading = true
    this._error = ''
    try {
      const data = await fetchOntologyGraph()
      this._nodes = data.nodes
      this._edges = data.edges
      this._drifted = data.drifted
      await this.updateComplete
      this._renderGraph()
    } catch (err) {
      this._error = err instanceof Error ? err.message : String(err)
    } finally {
      this._loading = false
    }
  }

  private _setFilter(kind: string): void {
    this._filterKind = kind
    this._renderGraph()
  }

  private _renderGraph(): void {
    const container = this.renderRoot.querySelector('.graph') as HTMLElement | null
    if (!container) return
    const visibleNodes = this._filterKind === 'all'
      ? this._nodes
      : this._nodes.filter(n => n.kind === this._filterKind)
    const nodeIds = new Set(visibleNodes.map(n => n.id))
    const elements: ElementDefinition[] = []
    for (const n of visibleNodes) {
      elements.push({
        data: {
          id: n.id,
          label: n.id,
          kind: n.kind,
          color: KIND_COLORS[n.kind] ?? '#475569',
        },
      })
    }
    for (const e of this._edges) {
      if (this._filterKind !== 'all' && !nodeIds.has(e.from_id) && !nodeIds.has(e.to_id)) {
        continue
      }
      if (!nodeIds.has(e.from_id)) {
        nodeIds.add(e.from_id)
        elements.push({ data: { id: e.from_id, label: e.from_id, kind: e.from_kind, color: '#334155' } })
      }
      if (!nodeIds.has(e.to_id)) {
        nodeIds.add(e.to_id)
        elements.push({ data: { id: e.to_id, label: e.to_id, kind: e.to_kind, color: '#334155' } })
      }
      elements.push({
        data: {
          id: e.id,
          source: e.from_id,
          target: e.to_id,
          label: e.kind,
          status: e.status,
        },
      })
    }

    this._cy?.destroy()
    this._cy = cytoscape({
      container,
      elements,
      layout: { name: 'cose', animate: false },
      style: [
        {
          selector: 'node',
          style: {
            label: 'data(label)',
            'background-color': 'data(color)',
            color: '#f8fafc',
            'font-size': 10,
            'text-valign': 'bottom',
            'text-margin-y': 4,
          },
        },
        {
          selector: 'edge',
          style: {
            label: 'data(label)',
            width: 1.5,
            'line-color': '#64748b',
            'target-arrow-color': '#64748b',
            'target-arrow-shape': 'triangle',
            'curve-style': 'bezier',
            color: '#cbd5e1',
            'font-size': 9,
          },
        },
        {
          selector: 'edge[status = "drifted"]',
          style: { 'line-color': '#ef4444', 'target-arrow-color': '#ef4444', width: 2.5 },
        },
      ],
    })
    this._cy.on('tap', 'node', evt => {
      const id = evt.target.id()
      this._selected = this._nodes.find(n => n.id === id) ?? null
    })
  }

  render(): TemplateResult {
    const kinds = ['all', 'objective', 'problem', 'capability', 'business_rule', 'invariant', 'decision', 'constraint']
    return html`
      <div class="toolbar">
        ${kinds.map(k => html`
          <button class="pill ${this._filterKind === k ? 'active' : ''}" @click=${() => this._setFilter(k)}>
            ${k}
          </button>
        `)}
        <button class="pill" @click=${() => void this._load()}>${this._loading ? 'Loading...' : 'Refresh'}</button>
      </div>
      ${this._error ? html`<div class="error">${this._error}</div>` : ''}
      <div class="layout">
        <div class="graph"></div>
        <div class="panel">
          <div class="title">Node Details</div>
          ${this._selected
            ? html`
                <div class="meta">
                  <div><b>ID:</b> ${this._selected.id}</div>
                  <div><b>Kind:</b> ${this._selected.kind}</div>
                  <div><b>Status:</b> ${this._selected.status}</div>
                  <div><b>Title:</b> ${this._selected.title}</div>
                  ${this._selected.description ? html`<div><b>Description:</b> ${this._selected.description}</div>` : ''}
                </div>
              `
            : html`<div class="meta">Click a node in the graph to inspect it.</div>`}
          <div class="title" style="margin-top:16px">Drift (${this._drifted.length})</div>
          ${this._drifted.length === 0
            ? html`<div class="meta">No drifted edges.</div>`
            : html`
                <table>
                  <thead><tr><th>Edge</th><th>Source</th><th>Target</th></tr></thead>
                  <tbody>
                    ${this._drifted.map(d => html`
                      <tr>
                        <td><span class="badge">${d.kind}</span></td>
                        <td>${d.from_id}</td>
                        <td>${d.to_id}</td>
                      </tr>
                    `)}
                  </tbody>
                </table>
              `}
        </div>
      </div>
    `
  }
}
