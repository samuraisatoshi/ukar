import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import {
  ApiError,
  GovernanceAPI,
  summarizeLandingGates,
  type CardClaimRecord,
  type LandingRequestRecord,
} from '../api/index'

function formatErr(err: unknown): string {
  if (err instanceof ApiError) {
    const body = err.body
    if (body && typeof body === 'object' && 'error' in body && typeof (body as { error: unknown }).error === 'string') {
      return `HTTP ${err.status}: ${(body as { error: string }).error}`
    }
    return `HTTP ${err.status}: ${err.message}`
  }
  return err instanceof Error ? err.message : 'Request failed'
}

@customElement('kb-lander-panel')
export class KbLanderPanel extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; grid-column: 1 / -1; }
      .body { padding: var(--sp-4, 16px); display: flex; flex-direction: column; gap: var(--sp-3, 12px); }
      .toolbar { display: flex; gap: var(--sp-2, 8px); align-items: end; flex-wrap: wrap; }
      label.field {
        display: flex; flex-direction: column; gap: 4px;
        font-family: var(--font-mono); font-size: 10.5px; color: var(--text-muted);
        text-transform: uppercase; letter-spacing: 0.06em;
      }
      input {
        background: var(--bg-base); border: 1px solid var(--border);
        border-radius: var(--radius-sm, 6px); color: var(--text-primary);
        padding: 6px 9px; font-family: var(--font-mono); font-size: 12px; width: 160px;
      }
      button.btn-ghost {
        background: transparent; color: var(--text-secondary);
        border: 1px solid var(--border); border-radius: var(--radius-sm, 6px);
        padding: 6px 11px; font-family: var(--font-mono); font-size: 11px; cursor: pointer;
      }
      .split { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--sp-4, 16px); }
      @media (max-width: 960px) { .split { grid-template-columns: 1fr; } }
      .subhead {
        font-family: var(--font-mono); font-size: 11px; text-transform: uppercase;
        letter-spacing: 0.06em; color: var(--text-muted); margin-bottom: 6px;
      }
      .list { display: flex; flex-direction: column; gap: 6px; }
      .row {
        display: flex; justify-content: space-between; align-items: center; gap: 8px;
        padding: 7px 10px; border: 1px solid var(--border); border-radius: var(--radius-sm, 6px);
        background: var(--bg-elevated, var(--bg-base)); font-family: var(--font-mono); font-size: 11.5px;
      }
      .meta { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
      .sub { color: var(--text-muted); font-size: 10.5px; }
      .pill {
        padding: 2px 7px; border-radius: 999px; font-size: 10px;
        text-transform: uppercase; letter-spacing: 0.05em; border: 1px solid var(--border);
      }
      .pill.landed { color: var(--ok, #34d399); border-color: var(--ok, #34d399); }
      .pill.verifying { color: var(--warn, #f59e0b); border-color: var(--warn, #f59e0b); }
      .pill.rejected { color: var(--bad, #f87171); border-color: var(--bad, #f87171); }
      .msg-err { color: var(--bad, #f87171); font-size: 12px; }
      .empty { color: var(--text-muted); font-size: 12px; font-family: var(--font-mono); }
    `,
  ]

  @property({ type: String }) workspaceId = 'ukar'

  @state() private _branch = ''
  @state() private _claims: CardClaimRecord[] = []
  @state() private _landings: LandingRequestRecord[] = []
  @state() private _loading = false
  @state() private _error = ''

  connectedCallback(): void {
    super.connectedCallback()
    void this._refresh()
  }

  private async _refresh(): Promise<void> {
    this._loading = true
    this._error = ''
    try {
      const [claims, landings] = await Promise.all([
        GovernanceAPI.listCardClaims(this.workspaceId),
        GovernanceAPI.listLandings(this.workspaceId, this._branch.trim() || undefined),
      ])
      this._claims = claims
      this._landings = landings
    } catch (err) {
      this._error = formatErr(err)
    } finally {
      this._loading = false
    }
  }

  render(): TemplateResult {
    return html`
      <div class="card">
        <div class="card-head">
          <span>Org-Chart Claims &amp; Single-Writer Lander Queue</span>
          <span class="sub">${this._claims.length} claims · ${this._landings.length} landings</span>
        </div>
        <div class="body">
          <div class="toolbar">
            <label class="field">Target branch
              <input
                type="text"
                placeholder="all branches"
                .value=${this._branch}
                @input=${(e: Event) => { this._branch = (e.target as HTMLInputElement).value }}
              />
            </label>
            <button class="btn-ghost" type="button" ?disabled=${this._loading} @click=${() => void this._refresh()}>
              ${this._loading ? 'Loading…' : 'Refresh'}
            </button>
          </div>
          ${this._error ? html`<div class="msg-err">${this._error}</div>` : ''}
          <div class="split">
            <div>
              <div class="subhead">Active Card Claims</div>
              ${this._claims.length === 0
                ? html`<div class="empty">No active claims.</div>`
                : html`<div class="list">
                    ${this._claims.map(c => html`
                      <div class="row">
                        <div class="meta">
                          <strong>${c.card_id}</strong>
                          <span class="sub">${c.claimed_by} · expires ${c.expires_at.slice(0, 16).replace('T', ' ')}</span>
                        </div>
                        <span class="pill">${c.org_role}</span>
                      </div>
                    `)}
                  </div>`}
            </div>
            <div>
              <div class="subhead">Serialized Lander Queue</div>
              ${this._landings.length === 0
                ? html`<div class="empty">No landing requests queued.</div>`
                : html`<div class="list">
                    ${this._landings.map(l => html`
                      <div class="row">
                        <div class="meta">
                          <strong>${l.card_id} (${l.id})</strong>
                          <span class="sub">${l.source_branch} → ${l.target_branch}${l.lander_id ? ` · ${l.lander_id}` : ''} · ${summarizeLandingGates(l.gate_summary)}</span>
                          ${l.error_reason ? html`<span class="msg-err">${l.error_reason}</span>` : ''}
                        </div>
                        <span class="pill ${l.status}">${l.status}</span>
                      </div>
                    `)}
                  </div>`}
            </div>
          </div>
        </div>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-lander-panel': KbLanderPanel
  }
}
