import { LitElement, html, css } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import {
  ApiError,
  ProvidersAPI,
  defaultWorkspaceId,
  type FactoryRoutingConfig,
  type FactoryStatus,
} from '../api/index'

function errorDetail(err: unknown, fallback: string): string {
  if (err instanceof ApiError && err.body && typeof err.body === 'object') {
    const rec = err.body as Record<string, unknown>
    if (typeof rec.error === 'string' && rec.error.trim() !== '') {
      return rec.error
    }
  }
  return err instanceof Error && err.message ? err.message : fallback
}

function stateBadge(state: FactoryStatus['state']): { label: string; cls: string } {
  switch (state) {
    case 'native':
      return { label: 'Native Ready', cls: 'good' }
    case 'ready_local_auth':
      return { label: 'Ready (Local Auth)', cls: 'good' }
    case 'ready_api_key':
      return { label: 'Ready (API Key)', cls: 'good' }
    case 'login_required':
      return { label: 'Login Required', cls: 'warn' }
    default:
      return { label: 'CLI Not Found', cls: 'muted' }
  }
}

@customElement('view-providers')
export class ViewProviders extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }
      .grid {
        display: grid;
        grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
        gap: var(--sp-4, 16px);
      }
      .card {
        border: 1px solid var(--border);
        border-radius: var(--radius-md, 8px);
        background: var(--bg-surface);
        padding: var(--sp-4, 16px);
        display: flex;
        flex-direction: column;
        gap: var(--sp-3, 12px);
      }
      .hdr {
        display: flex;
        justify-content: space-between;
        align-items: center;
        gap: var(--sp-2, 8px);
      }
      .name {
        font-family: var(--font-display);
        font-size: 14px;
        font-weight: 600;
        color: var(--text-primary);
      }
      .badge {
        font-family: var(--font-mono);
        font-size: 10.5px;
        padding: 2px 8px;
        border-radius: 12px;
        border: 1px solid var(--border);
      }
      .badge.good { color: var(--good); border-color: color-mix(in srgb, var(--good) 40%, transparent); }
      .badge.warn { color: var(--warn, #e5a93c); border-color: color-mix(in srgb, var(--warn, #e5a93c) 40%, transparent); }
      .badge.muted { color: var(--text-muted); }
      .meta {
        font-family: var(--font-mono);
        font-size: 11px;
        color: var(--text-muted);
        display: flex;
        flex-direction: column;
        gap: 4px;
      }
      .row {
        display: flex;
        gap: var(--sp-2, 8px);
        flex-wrap: wrap;
        align-items: center;
      }
      input[type='password'], select {
        background: var(--bg-base);
        border: 1px solid var(--border);
        color: var(--text-primary);
        border-radius: 6px;
        padding: 6px 8px;
        font-family: var(--font-mono);
        font-size: 11.5px;
        flex: 1;
        min-width: 140px;
      }
      button {
        border: 1px solid var(--border);
        background: var(--bg-elevated, var(--bg-base));
        color: var(--text-primary);
        border-radius: 6px;
        padding: 6px 10px;
        font-family: var(--font-mono);
        font-size: 11px;
        cursor: pointer;
      }
      .banner {
        font-family: var(--font-mono);
        font-size: 11.5px;
        padding: 8px 12px;
        border-radius: 6px;
        border: 1px solid var(--border);
        background: var(--bg-surface);
        color: var(--text-secondary);
      }
    `,
  ]

  @state() private providers: FactoryStatus[] = []
  @state() private routing: FactoryRoutingConfig = { workspace_id: '', default_factory: 'native' }
  @state() private keyInputs: Record<string, string> = {}
  @state() private notice = ''
  @state() private busy = false

  connectedCallback(): void {
    super.connectedCallback()
    void this.refresh()
  }

  private async refresh(): Promise<void> {
    this.busy = true
    try {
      const ws = defaultWorkspaceId()
      const data = await ProvidersAPI.list(ws)
      this.providers = data.providers ?? []
      this.routing = data.routing ?? { workspace_id: ws, default_factory: 'native' }
    } catch (err) {
      this.notice = errorDetail(err, 'Failed to load providers')
    } finally {
      this.busy = false
    }
  }

  private async saveKey(factoryId: string): Promise<void> {
    const apiKey = (this.keyInputs[factoryId] ?? '').trim()
    if (!apiKey || this.busy) return
    this.busy = true
    try {
      await ProvidersAPI.configure({ factory: factoryId, api_key: apiKey })
      this.keyInputs = { ...this.keyInputs, [factoryId]: '' }
      this.notice = `Stored API key for ${factoryId} in OS keyring (write-only).`
      await this.refresh()
    } catch (err) {
      this.notice = errorDetail(err, 'Failed to store key')
    } finally {
      this.busy = false
    }
  }

  private async revokeKey(factoryId: string): Promise<void> {
    if (this.busy) return
    this.busy = true
    try {
      await ProvidersAPI.revoke(factoryId)
      this.notice = `Revoked API key for ${factoryId} from OS keyring.`
      await this.refresh()
    } catch (err) {
      this.notice = errorDetail(err, 'Failed to revoke key')
    } finally {
      this.busy = false
    }
  }

  private async testFactory(factoryId: string): Promise<void> {
    if (this.busy) return
    this.busy = true
    try {
      const res = await ProvidersAPI.test(factoryId)
      this.notice = `${factoryId}: ${res.ok ? 'ready' : 'unavailable'} (${res.provider.state})`
      await this.refresh()
    } catch (err) {
      this.notice = errorDetail(err, 'Probe failed')
    } finally {
      this.busy = false
    }
  }

  private async saveRouting(): Promise<void> {
    if (this.busy) return
    this.busy = true
    try {
      await ProvidersAPI.configure({
        workspace_id: this.routing.workspace_id || defaultWorkspaceId(),
        default_factory: this.routing.default_factory,
        reviewer_factory: this.routing.reviewer_factory,
        preferred_auth: this.routing.preferred_auth,
      })
      this.notice = `Saved workspace routing for ${this.routing.workspace_id || defaultWorkspaceId()}.`
      await this.refresh()
    } catch (err) {
      this.notice = errorDetail(err, 'Failed to save routing')
    } finally {
      this.busy = false
    }
  }

  render() {
    return html`
      <div class="card">
        <div class="hdr">
          <span class="name">Workspace Routing (${this.routing.workspace_id || defaultWorkspaceId() || 'unselected'})</span>
          <button @click=${() => void this.refresh()} ?disabled=${this.busy}>Refresh Probes</button>
        </div>
        <div class="row">
          <select
            .value=${this.routing.default_factory}
            @change=${(e: Event) => {
              this.routing = { ...this.routing, default_factory: (e.target as HTMLSelectElement).value }
            }}>
            ${this.providers.map(p => html`<option value=${p.id}>Default: ${p.display_name}</option>`)}
          </select>
          <select
            .value=${this.routing.reviewer_factory ?? ''}
            @change=${(e: Event) => {
              this.routing = { ...this.routing, reviewer_factory: (e.target as HTMLSelectElement).value }
            }}>
            <option value="">Reviewer (Author != Judge): Auto</option>
            ${this.providers.map(p => html`<option value=${p.id}>Reviewer: ${p.display_name}</option>`)}
          </select>
          <select
            .value=${this.routing.preferred_auth ?? ''}
            @change=${(e: Event) => {
              this.routing = { ...this.routing, preferred_auth: (e.target as HTMLSelectElement).value }
            }}>
            <option value="">Auth: Auto (Local → API Key)</option>
            <option value="acp_stdio">Auth: Local ACP stdio</option>
            <option value="local_headless">Auth: Local Headless CLI</option>
            <option value="api_key_sdk">Auth: API Key (Pure-Go SDK)</option>
          </select>
          <button @click=${() => void this.saveRouting()} ?disabled=${this.busy}>Save Routing</button>
        </div>
      </div>

      ${this.notice ? html`<div class="banner">${this.notice}</div>` : ''}

      <div class="grid">
        ${this.providers.map(p => {
          const badge = stateBadge(p.state)
          return html`
            <div class="card">
              <div class="hdr">
                <span class="name">${p.display_name}</span>
                <span class="badge ${badge.cls}">${badge.label}</span>
              </div>
              <div class="meta">
                <span>id: ${p.id} · acp: ${p.supports_acp ? 'yes' : 'no'} · sdk: ${p.supports_sdk ? 'yes' : 'no'}</span>
                ${p.cli_path ? html`<span>cli: ${p.cli_path}</span>` : ''}
                ${p.api_key_configured ? html`<span>keyring: ${p.key_masked ?? '***'} ${p.key_fingerprint ?? ''}</span>` : ''}
                ${p.detail ? html`<span>${p.detail}</span>` : ''}
              </div>
              ${p.id !== 'native' ? html`
                <div class="row">
                  <input
                    type="password"
                    placeholder="Write-only API key (OS keyring)"
                    .value=${this.keyInputs[p.id] ?? ''}
                    @input=${(e: Event) => {
                      this.keyInputs = { ...this.keyInputs, [p.id]: (e.target as HTMLInputElement).value }
                    }} />
                  <button @click=${() => void this.saveKey(p.id)} ?disabled=${this.busy}>Save Key</button>
                  ${p.api_key_configured ? html`<button @click=${() => void this.revokeKey(p.id)} ?disabled=${this.busy}>Revoke</button>` : ''}
                </div>
              ` : ''}
              <div class="row">
                <button @click=${() => void this.testFactory(p.id)} ?disabled=${this.busy}>Test Probe</button>
              </div>
            </div>
          `
        })}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'view-providers': ViewProviders
  }
}
