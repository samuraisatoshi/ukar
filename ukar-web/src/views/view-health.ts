import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import { fetchHealthSummary, type HealthSummary } from '../api/health'

/**
 * Health view: live service status (ukar-core / Postgres / Ollama) + workspace
 * count, from the server health summary. Explicit loading and error states —
 * a fetch failure shows a retry affordance, never a blank panel.
 */
@customElement('view-health')
export class ViewHealth extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }
      .health { display: grid; grid-template-columns: 2fr 1fr; gap: var(--sp-4, 16px); align-items: start; }
      @media (max-width: 720px) { .health { grid-template-columns: 1fr; } }
      .svc { display: flex; align-items: center; gap: var(--sp-3, 12px); padding: var(--sp-3, 12px) var(--sp-4, 16px); border-bottom: 1px solid var(--border-dim, #1c1f24); }
      .svc:last-child { border-bottom: 0; }
      .svc-name { flex: 1; font-family: var(--font-mono, monospace); font-size: 13px; }
      .svc-status { font-family: var(--font-mono, monospace); font-size: 11px; color: var(--text-muted, #9aa0a8); text-transform: uppercase; }
      .dot { width: 8px; height: 8px; border-radius: 50%; display: inline-block; flex: none; }
      .dot.on { background: #35c48a; }
      .dot.crit { background: #e5564b; }
      .stat-big { font-size: 42px; font-weight: 700; padding: var(--sp-4, 16px); font-family: var(--font-mono, monospace); }
      .err { padding: var(--sp-4, 16px); color: var(--text-muted, #9aa0a8); }
      .err button { margin-left: 8px; background: none; border: 1px solid var(--border, #2a2e35); border-radius: 4px; color: var(--text-secondary, #cfd3d9); padding: 2px 10px; cursor: pointer; }
    `,
  ]

  @state() private _data?: HealthSummary
  @state() private _error = ''
  @state() private _loading = true

  connectedCallback(): void {
    super.connectedCallback()
    void this._load()
  }

  private async _load(): Promise<void> {
    this._loading = true
    this._error = ''
    try {
      this._data = await fetchHealthSummary()
    } catch (e) {
      this._error = e instanceof Error ? e.message : 'failed to load health'
    } finally {
      this._loading = false
    }
  }

  render(): TemplateResult {
    if (this._loading) {
      return html`<div class="panel"><div class="err">Loading health…</div></div>`
    }
    if (this._error) {
      return html`<div class="panel"><div class="err">${this._error}<button @click=${() => this._load()}>tentar de novo</button></div></div>`
    }
    const d = this._data as HealthSummary
    return html`
      <div class="health">
        <div class="panel">
          <div class="panel-h"><h2>Services</h2><span class="count">${d.services.length}</span></div>
          <div class="rows">
            ${d.services.map(
              (s) => html`
                <div class="svc">
                  <span class="dot ${s.status === 'ok' ? 'on' : 'crit'}"></span>
                  <span class="svc-name">${s.name}</span>
                  <span class="svc-status">${s.status}</span>
                </div>
              `,
            )}
          </div>
        </div>
        <div class="panel">
          <div class="panel-h"><h2>Workspaces</h2></div>
          <div class="stat-big">${d.workspace_count}</div>
        </div>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'view-health': ViewHealth
  }
}
