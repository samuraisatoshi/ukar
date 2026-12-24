import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { EpicAPI, KanbanAPI, TokenAPI, type Epic, type Card, type EpicTokenReport } from '../api/index'
import { formatCompact } from '../format'
// kb-card-detail wiring removed in Round 3 (view rebuilt in Round 5)

const EPIC_COLOR: Record<string, string> = {
  draft:      'var(--text-muted)',
  active:     'var(--accent)',
  completed:  'var(--low)',
  cancelled:  'var(--high)',
}

@customElement('kb-epic-tree')
export class KbEpicTree extends LitElement {
  static styles = css`
    :host { display: flex; flex-direction: column; gap: var(--sp-3); }

    .loading { color: var(--text-muted); font-family: var(--font-mono); font-size: 12px; padding: var(--sp-4); }
    .error-banner {
      background: rgba(248,113,113,.1); border: 1px solid rgba(248,113,113,.3);
      border-radius: var(--radius-md); padding: var(--sp-3) var(--sp-4);
      color: var(--high); font-size: 13px;
    }

    .epic-row {
      background: var(--bg-surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-lg);
      overflow: hidden;
    }

    .epic-header {
      display: flex; align-items: center; gap: var(--sp-3);
      padding: var(--sp-4) var(--sp-5);
      cursor: pointer; user-select: none;
    }
    .epic-header:hover { background: var(--bg-hover); }

    .progress-ring {
      position: relative; width: 32px; height: 32px; flex-shrink: 0;
    }
    .progress-ring svg { transform: rotate(-90deg); }
    .ring-bg { fill: none; stroke: var(--border); stroke-width: 3; }
    .ring-fill { fill: none; stroke-width: 3; stroke-linecap: round; transition: stroke-dashoffset .4s ease; }
    .ring-label {
      position: absolute; inset: 0;
      display: flex; align-items: center; justify-content: center;
      font-family: var(--font-mono); font-size: 9px; color: var(--text-secondary);
    }

    .epic-info { flex: 1; min-width: 0; }
    .epic-id   { font-family: var(--font-mono); font-size: 10px; color: var(--text-muted); }
    .epic-title {
      font-size: 14px; font-weight: 600; font-family: var(--font-display);
      color: var(--text-primary); white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }

    .status-badge {
      font-size: 10px; font-family: var(--font-mono); font-weight: 500;
      text-transform: uppercase; letter-spacing: .05em;
      padding: 2px 7px; border-radius: 3px; flex-shrink: 0;
    }

    .card-count {
      font-family: var(--font-mono); font-size: 11px; color: var(--text-muted); flex-shrink: 0;
    }

    .token-badge {
      font-family: var(--font-mono); font-size: 10px; color: var(--accent);
      background: color-mix(in srgb, var(--accent) 12%, transparent);
      padding: 1px 6px; border-radius: 3px; flex-shrink: 0;
    }

    .chevron { color: var(--text-muted); font-size: 12px; transition: transform var(--transition); }
    .chevron.open { transform: rotate(90deg); }

    .epic-children {
      border-top: 1px solid var(--border);
      padding: var(--sp-2) var(--sp-5) var(--sp-3);
      display: flex; flex-direction: column; gap: var(--sp-1);
    }

    .child-row {
      display: flex; align-items: center; gap: var(--sp-3);
      padding: var(--sp-2) var(--sp-3); border-radius: var(--radius-sm);
      cursor: pointer; transition: background var(--transition);
    }
    .child-row:hover { background: var(--bg-hover); }

    .child-id    { font-family: var(--font-mono); font-size: 11px; color: var(--accent); flex-shrink: 0; }
    .child-title { font-size: 13px; color: var(--text-primary); flex: 1; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

    .status-chip {
      font-size: 10px; font-family: var(--font-mono);
      padding: 1px 6px; border-radius: 3px; flex-shrink: 0;
    }
    .chip-doing   { background: rgba(6,182,212,.12);  color: var(--accent); }
    .chip-review  { background: rgba(245,158,11,.12); color: var(--live); }
    .chip-done, .chip-closed { background: rgba(96,165,250,.1); color: var(--low); }
    .chip-backlog, .chip-grooming, .chip-ready { background: var(--bg-raised); color: var(--text-muted); }

    .empty { color: var(--text-muted); font-family: var(--font-mono); font-size: 12px; padding: var(--sp-2) 0; }
  `

  @state() private _epics: Epic[] = []
  @state() private _cards: Card[] = []
  @state() private _expanded = new Set<string>()
  @state() private _loading = true
  @state() private _error: string | null = null
  @state() private _cardTokens = new Map<string, { totalInput: number; totalOutput: number }>()
  @state() private _epicTokens = new Map<string, EpicTokenReport>()
  @state() private _loadingEpicTokens = new Set<string>()
  // card detail removed (Round 3): Epics view is rebuilt in Round 5

  connectedCallback(): void {
    super.connectedCallback()
    this._load()
  }

  private async _load(): Promise<void> {
    this._loading = true; this._error = null
    try {
      const [epics, cards] = await Promise.all([EpicAPI.listEpics(), KanbanAPI.listCards({})])
      this._epics = epics
      this._cards = cards
      const active = epics.find(e => e.Status === 'active')
      if (active) {
        this._expanded.add(active.ID)
        void this._ensureEpicTokensLoaded(active.ID)
      }
    } catch (e) {
      this._error = e instanceof Error ? e.message : String(e)
    } finally {
      this._loading = false
    }
    void this._loadCardTokens()
  }

  /** Bulk, one fetch for every card with any recorded usage — see CD-WEB-TOKENS-PER-ELEMENT. */
  private async _loadCardTokens(): Promise<void> {
    try {
      const cards = await TokenAPI.getCardReport()
      this._cardTokens = new Map(cards.map(c => [c.cardId, { totalInput: c.totalInput, totalOutput: c.totalOutput }]))
    } catch {
      /* honest empty state — no token badges rendered */
    }
  }

  private async _ensureEpicTokensLoaded(epicId: string): Promise<void> {
    if (this._epicTokens.has(epicId) || this._loadingEpicTokens.has(epicId)) return
    this._loadingEpicTokens.add(epicId)
    try {
      this._epicTokens.set(epicId, await TokenAPI.getEpicReport(epicId))
    } catch {
      /* honest empty state — epic badge stays hidden */
    } finally {
      this._loadingEpicTokens.delete(epicId)
      this.requestUpdate()
    }
  }

  private _cardsForEpic(epicId: string): Card[] {
    return this._cards.filter(c => c.EpicID === epicId)
  }

  private _progress(epicId: string): number {
    const cards = this._cardsForEpic(epicId)
    if (!cards.length) return 0
    const done = cards.filter(c => c.Status === 'closed' || c.Status === 'done').length
    return Math.round((done / cards.length) * 100)
  }

  private _toggle(id: string): void {
    const next = new Set(this._expanded)
    if (next.has(id)) {
      next.delete(id)
    } else {
      next.add(id)
      void this._ensureEpicTokensLoaded(id)
    }
    this._expanded = next
  }

  private _ringDash(pct: number): string {
    const r = 13; const circ = 2 * Math.PI * r
    return `${(pct / 100) * circ} ${circ}`
  }

  render(): TemplateResult {
    if (this._loading) return html`<div class="loading">Loading epics…</div>`
    return html`
      ${this._error ? html`<div class="error-banner">${this._error}</div>` : ''}
      ${this._epics.length === 0 ? html`<div class="empty">No epics found</div>` : ''}
      ${this._epics.map(epic => {
        const isOpen = this._expanded.has(epic.ID)
        const pct = this._progress(epic.ID)
        const cards = this._cardsForEpic(epic.ID)
        const color = EPIC_COLOR[epic.Status] ?? 'var(--text-muted)'
        return html`
          <div class="epic-row">
            <div class="epic-header" @click=${() => this._toggle(epic.ID)}>
              <div class="progress-ring">
                <svg width="32" height="32" viewBox="0 0 32 32">
                  <circle class="ring-bg" cx="16" cy="16" r="13"/>
                  <circle class="ring-fill" cx="16" cy="16" r="13"
                    stroke="${color}"
                    stroke-dasharray="${this._ringDash(pct)}"
                    stroke-dashoffset="0"/>
                </svg>
                <div class="ring-label">${pct}%</div>
              </div>
              <div class="epic-info">
                <div class="epic-id">${epic.ID}</div>
                <div class="epic-title">${epic.Title}</div>
              </div>
              <span class="status-badge" style="background:${color}1a;color:${color}">${epic.Status}</span>
              ${this._epicTokens.get(epic.ID)?.recordCount ? html`
                <span class="token-badge">${formatCompact(
                  this._epicTokens.get(epic.ID)!.totalInput + this._epicTokens.get(epic.ID)!.totalOutput,
                )} tok</span>
              ` : ''}
              <span class="card-count">${cards.length} cards</span>
              <span class="chevron ${isOpen ? 'open' : ''}">›</span>
            </div>
            ${isOpen ? html`
              <div class="epic-children">
                ${cards.length ? cards.map(c => html`
                  <div class="child-row">
                    <span class="child-id">${c.ID}</span>
                    <span class="child-title">${c.Title}</span>
                    ${this._cardTokens.has(c.ID) ? html`
                      <span class="token-badge">${formatCompact(
                        this._cardTokens.get(c.ID)!.totalInput + this._cardTokens.get(c.ID)!.totalOutput,
                      )} tok</span>
                    ` : ''}
                    <span class="status-chip chip-${c.Status}">${c.Status}</span>
                  </div>
                `) : html`<div class="empty">No cards in this epic</div>`}
              </div>
            ` : ''}
          </div>
        `
      })}
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-epic-tree': KbEpicTree }
}
