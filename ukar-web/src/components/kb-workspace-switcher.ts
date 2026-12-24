import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property, state } from 'lit/decorators.js'
import { WorkspaceAPI, getActiveWorkspaceOverride, setActiveWorkspaceOverride, type Workspace } from '../api/index'
import { sharedStyles } from '../styles/shared'
import type { ListItemPillVariant } from './kb-list-item'
import './kb-list-item'

/**
 * Popup workspace switcher (CD-WEB-WORKSPACE-SWITCHER). Lists the real
 * workspaces from workspace.list (85 at writing time — too many for a bare
 * listbox), with search. Rows reuse kb-list-item (header/subtitle/detail/pill)
 * — the same row language as Board/Sprints/Epics/Mission Control, not a
 * bespoke layout for this one list. Selecting a row persists the override
 * and reloads, since essentially every kanban handler resolves scope from
 * the X-Ukar-Workspace header read fresh on each request, not a live store.
 */
@customElement('kb-workspace-switcher')
export class KbWorkspaceSwitcher extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        position: absolute;
        top: calc(100% + 4px);
        left: var(--sp-3);
        right: var(--sp-3);
        z-index: 20;
      }
      .panel {
        background: var(--bg-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-lg);
        box-shadow: var(--shadow-lg, 0 8px 24px rgba(0,0,0,.35));
        max-height: 420px;
        display: flex;
        flex-direction: column;
        overflow: hidden;
      }
      .search {
        padding: var(--sp-3);
        border-bottom: 1px solid var(--border-dim);
      }
      .search input {
        width: 100%;
        background: var(--bg-base);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
        padding: var(--sp-2) var(--sp-3);
        color: var(--text-primary);
        font-family: var(--font-mono);
        font-size: 12px;
      }
      .search input:focus { outline: none; border-color: var(--accent); }
      .list { overflow-y: auto; padding: var(--sp-2); }
      .row-wrap { border-radius: var(--radius-md); }
      .row-wrap.selected { background: var(--accent-glow); }
      .empty, .loading { color: var(--text-muted); font-family: var(--font-mono); font-size: 12px; padding: var(--sp-4); text-align: center; }
    `,
  ]

  @property({ type: Boolean }) open = false

  @state() private _workspaces: Workspace[] = []
  @state() private _loading = false
  @state() private _query = ''

  connectedCallback(): void {
    super.connectedCallback()
    document.addEventListener('keydown', this._onKeydown)
  }

  disconnectedCallback(): void {
    super.disconnectedCallback()
    document.removeEventListener('keydown', this._onKeydown)
  }

  updated(changed: Map<string, unknown>): void {
    if (changed.has('open') && this.open && this._workspaces.length === 0 && !this._loading) {
      void this._load()
    }
  }

  private _onKeydown = (e: KeyboardEvent): void => {
    if (e.key === 'Escape' && this.open) this._close()
  }

  private async _load(): Promise<void> {
    this._loading = true
    try {
      this._workspaces = await WorkspaceAPI.list()
    } catch {
      this._workspaces = []
    } finally {
      this._loading = false
    }
  }

  private _close(): void {
    this.dispatchEvent(new CustomEvent('close', { bubbles: true, composed: true }))
  }

  private _select(ws: Workspace): void {
    setActiveWorkspaceOverride(ws.id)
    window.location.reload()
  }

  private get _filtered(): Workspace[] {
    const q = this._query.trim().toLowerCase()
    if (!q) return this._workspaces
    return this._workspaces.filter(
      w => w.name.toLowerCase().includes(q) || w.id.toLowerCase().includes(q) || w.directory.toLowerCase().includes(q),
    )
  }

  private _dirTail(dir: string): string {
    const parts = dir.split('/').filter(Boolean)
    return parts.slice(-2).join('/')
  }

  private _detail(w: Workspace): string {
    const dir = this._dirTail(w.directory)
    return w.primaryLanguage ? `${dir} · ${w.primaryLanguage}` : dir
  }

  private _pillVariant(status: string): ListItemPillVariant {
    return status === 'active' ? 'done' : 'back'
  }

  render(): TemplateResult {
    if (!this.open) return html``
    const activeId = getActiveWorkspaceOverride()
    const filtered = this._filtered
    return html`
      <div class="panel" @click=${(e: Event) => e.stopPropagation()}>
        <div class="search">
          <input
            type="text"
            placeholder="Search workspace…"
            .value=${this._query}
            @input=${(e: InputEvent) => { this._query = (e.target as HTMLInputElement).value }}
          />
        </div>
        <div class="list">
          ${this._loading ? html`<div class="loading">Loading workspaces…</div>` : ''}
          ${!this._loading && filtered.length === 0 ? html`<div class="empty">No workspaces found</div>` : ''}
          ${filtered.map(
            w => html`
              <div class="row-wrap ${w.id === activeId ? 'selected' : ''}">
                <kb-list-item
                  .header=${w.id}
                  .subtitle=${w.name}
                  .detail=${this._detail(w)}
                  pill-label=${w.status}
                  .pillVariant=${this._pillVariant(w.status)}
                  @item-click=${() => this._select(w)}
                ></kb-list-item>
              </div>
            `,
          )}
        </div>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-workspace-switcher': KbWorkspaceSwitcher }
}
